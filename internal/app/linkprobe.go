package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// The ports of a Fractal server, as procedure.ports and a fault name them.
const (
	linkPortJoin     = "join"
	linkPortMessages = "messages"
	linkPortFiles    = "files"
)

// linkProbeTimeout bounds one look at the server above, from the name lookup
// to the certificate. A person waits for the answer.
const linkProbeTimeout = 8 * time.Second

// maxGreeting bounds the first line the other end sends.
const maxGreeting = 64 << 10

// greetingPrefix starts the first line of a NATS server, which the Fractal
// module runs. The server sends it in the clear before TLS starts, so one
// probe reads both whether it encrypts and what it is.
const greetingPrefix = "INFO "

// linkGreeting is the part of that line that tells the join port of a Fractal
// server from its other port and from any other NATS server.
type linkGreeting struct {
	TLSRequired bool `json:"tls_required"`
	// Nonce is what a client signs with its key. A Fractal server always asks
	// for a signature.
	Nonce string `json:"nonce"`
	// Domain is the place of the server in the tree. A NATS server set up for
	// something else has one only when its operator wrote it.
	Domain string `json:"domain"`
	// InfoOnConnect is true on the port the servers below keep their
	// connection open to, which takes no join request.
	InfoOnConnect bool `json:"info_on_connect"`
}

// linkProbe looks at the address of a server above before this server joins
// it. It sends the start of TLS and, on the files port, one request without a
// proof, so it leaves nothing behind there.
type linkProbe struct {
	dial    func(ctx context.Context, network, address string) (net.Conn, error)
	timeout time.Duration
	now     func() time.Time
}

func newLinkProbe(now func() time.Time) linkProbe {
	return linkProbe{dial: (&net.Dialer{}).DialContext, timeout: linkProbeTimeout, now: now}
}

// authority connects to address and answers the certificate authority the
// server there presents, after it checked that the certificate it signed is
// valid for the address. trusted is the authorities to check against, and nil
// takes the one the server presents, which the caller then compares by its
// fingerprint.
func (p linkProbe) authority(
	ctx context.Context, address string, trusted []*x509.Certificate,
) (*x509.Certificate, error) {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	conn, err := p.greet(ctx, address, true, false)
	if err != nil {
		return nil, err
	}

	defer func() { _ = conn.Close() }()

	_, authority, err := p.secure(ctx, conn, address, trusted)

	return authority, err
}

// secure starts TLS on conn and answers the authority of the other end, once
// verify checked the chain it presents.
func (p linkProbe) secure(
	ctx context.Context, conn net.Conn, address string, trusted []*x509.Certificate,
) (*tls.Conn, *x509.Certificate, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, nil, httpfault.LinkAddressUnknown(address).Wrap(err)
	}

	secured := tls.Client(conn, &tls.Config{
		MinVersion:         tls.VersionTLS13,
		ServerName:         host,
		InsecureSkipVerify: true, //nolint:gosec // G402: verify checks the chain before anything is sent.
	})

	if err = secured.HandshakeContext(ctx); err != nil {
		return nil, nil, httpfault.LinkNotFractal(address).Wrap(err)
	}

	authority, err := p.verify(address, host, secured.ConnectionState().PeerCertificates, trusted)

	return secured, authority, err
}

// cleartext connects to address and checks that a Fractal server answers there
// without encryption.
func (p linkProbe) cleartext(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	conn, err := p.greet(ctx, address, false, false)
	if err != nil {
		return err
	}

	_ = conn.Close()

	return nil
}

// messages checks that the server above keeps the connections of the servers
// below it open at address.
func (p linkProbe) messages(ctx context.Context, address string, encrypted bool) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	conn, err := p.greet(ctx, address, encrypted, true)
	if err != nil {
		return portFault(linkPortMessages, address, err)
	}

	_ = conn.Close()

	return nil
}

// files checks that the server above serves files at address. challenge is what
// it answers a request without a proof with. trusted is the authorities to
// check its certificate against, and nil is a server that does not encrypt.
func (p linkProbe) files(ctx context.Context, address, challenge string, trusted []*x509.Certificate) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	conn, err := p.dial(ctx, "tcp", address)
	if err != nil {
		return portFault(linkPortFiles, address, err)
	}

	defer func() { _ = conn.Close() }()

	if deadline, bounded := ctx.Deadline(); bounded {
		_ = conn.SetDeadline(deadline)
	}

	if trusted != nil {
		secured, _, tlsErr := p.secure(ctx, conn, address, trusted)
		if tlsErr != nil {
			return portFault(linkPortFiles, address, tlsErr)
		}

		conn = secured
	}

	if err = asksFor(ctx, conn, address, challenge); err != nil {
		return portFault(linkPortFiles, address, err)
	}

	return nil
}

// asksFor sends one request without a proof and checks what the answer asks
// for.
func asksFor(ctx context.Context, conn net.Conn, address, challenge string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, "http://"+address+"/", http.NoBody)
	if err != nil {
		return httpfault.LinkNotFractal(address).Wrap(err)
	}

	request.Close = true

	if err = request.Write(conn); err != nil {
		return fmt.Errorf("ask the files port: %w", err)
	}

	response, err := http.ReadResponse(bufio.NewReader(io.LimitReader(conn, maxGreeting)), request)
	if err != nil {
		return fmt.Errorf("read the answer of the files port: %w", err)
	}

	_ = response.Body.Close()

	if response.Header.Get("WWW-Authenticate") != challenge {
		return httpfault.LinkNotFractal(address)
	}

	return nil
}

// portFault says which port of the server above failed and how. A container
// runtime accepts on a port it publishes and closes the connection when nothing
// listens inside, so a connection that ends at once counts as refused.
func portFault(port, address string, err error) error {
	problem := "something else answers there"

	closed := []error{
		syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EPIPE, io.EOF, io.ErrUnexpectedEOF,
	}

	switch {
	case fault.HasCode(err, httpfault.CodeLinkPortRefused()),
		slices.ContainsFunc(closed, func(one error) bool { return errors.Is(err, one) }):
		problem = "it refuses the connection"
	case fault.HasCode(err, httpfault.CodeLinkNoAnswer()), isTimeout(err):
		problem = "it does not answer"
	}

	return httpfault.LinkPortUnreachable(port, address, problem).Wrap(err)
}

// greet opens the connection and reads the first line of the other end. leaf
// says which of the two NATS ports has to answer: the one the servers below
// keep their connection open to, or the join port.
func (p linkProbe) greet(ctx context.Context, address string, encrypted, leaf bool) (net.Conn, error) {
	conn, err := p.dial(ctx, "tcp", address)
	if err != nil {
		return nil, dialFault(address, err)
	}

	if deadline, bounded := ctx.Deadline(); bounded {
		_ = conn.SetDeadline(deadline)
	}

	greeting, err := readGreeting(conn, address, leaf)
	if err == nil && greeting.TLSRequired != encrypted {
		err = httpfault.LinkEncryptionDiffers(address, greeting.TLSRequired)
	}

	if err != nil {
		_ = conn.Close()

		return nil, err
	}

	return conn, nil
}

// dialFault says why no connection opened.
func dialFault(address string, err error) error {
	if _, lookup := errors.AsType[*net.DNSError](err); lookup {
		return httpfault.LinkAddressUnknown(address).Wrap(err)
	}

	if errors.Is(err, syscall.ECONNREFUSED) {
		return httpfault.LinkPortRefused(address).Wrap(err)
	}

	return httpfault.LinkNoAnswer(address).Wrap(err)
}

// readGreeting reads the first line one byte at a time, because every byte
// after it belongs to TLS.
func readGreeting(conn net.Conn, address string, leaf bool) (linkGreeting, error) {
	line, err := bufio.NewReaderSize(io.LimitReader(oneByteReader{conn}, maxGreeting), 1).ReadBytes('\n')
	if len(line) == 0 && err != nil && !isTimeout(err) {
		// A container runtime accepts on a port it publishes and closes the
		// connection when nothing listens inside.
		return linkGreeting{}, httpfault.LinkPortRefused(address).Wrap(err)
	}

	body, isNATS := bytes.CutPrefix(line, []byte(greetingPrefix))
	if err != nil || !isNATS {
		return linkGreeting{}, httpfault.LinkNotFractal(address).Wrap(err)
	}

	var greeting linkGreeting
	if err = json.Unmarshal(body, &greeting); err != nil {
		return linkGreeting{}, httpfault.LinkNotFractal(address).Wrap(err)
	}

	if greeting.Nonce == "" || greeting.Domain == "" || greeting.InfoOnConnect != leaf {
		return linkGreeting{}, httpfault.LinkNotFractal(address)
	}

	return greeting, nil
}

// oneByteReader hands out one byte for each read, so a buffer above it never
// takes more from the connection than the line.
type oneByteReader struct {
	from io.Reader
}

func (r oneByteReader) Read(into []byte) (int, error) {
	if len(into) > 1 {
		into = into[:1]
	}

	return r.from.Read(into) //nolint:wrapcheck // a reader hands on the error of the reader below.
}

func isTimeout(err error) bool {
	timeout, isNet := errors.AsType[net.Error](err)

	return isNet && timeout.Timeout()
}

// verify checks the chain the server presents and answers its authority.
func (p linkProbe) verify(
	address, host string, chain, trusted []*x509.Certificate,
) (*x509.Certificate, error) {
	var authority *x509.Certificate

	for _, cert := range slices.Backward(chain) {
		if cert.IsCA {
			authority = cert

			break
		}
	}

	if len(chain) == 0 || (authority == nil && len(trusted) == 0) {
		return nil, httpfault.LinkAuthorityNotPresented(address)
	}

	roots, between := x509.NewCertPool(), x509.NewCertPool()

	for _, cert := range chain[1:] {
		between.AddCert(cert)
	}

	for _, cert := range trusted {
		roots.AddCert(cert)
	}

	if len(trusted) == 0 {
		roots.AddCert(authority)
	}

	_, err := chain[0].Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: between, DNSName: host, CurrentTime: p.now(),
	})

	if _, unknown := errors.AsType[x509.UnknownAuthorityError](err); unknown {
		found := ""
		if authority != nil {
			found = certificateFingerprint(authority)
		}

		return nil, httpfault.LinkAuthorityNotTrusted(address, found).Wrap(err)
	}

	if err != nil {
		return nil, httpfault.LinkCertificateMismatch(address, certificateNamesOf(chain[0]), err)
	}

	return authority, nil
}

// certificateNamesOf lists what a certificate is valid for. An address is written both as
// an address and as a name, and is listed once.
func certificateNamesOf(cert *x509.Certificate) string {
	names := slices.Clone(cert.DNSNames)

	for _, ip := range cert.IPAddresses {
		if text := ip.String(); !slices.Contains(names, text) {
			names = append(names, text)
		}
	}

	return strings.Join(names, ", ")
}

// linkAddress is a host and a port as a person writes them for the server
// above: with or without a scheme, and with or without the port.
func linkAddress(written string, port int) (host, address string, ok bool) {
	text := strings.TrimSpace(written)

	for _, scheme := range []string{"tls://", "nats://", "https://", "http://"} {
		if rest, cut := strings.CutPrefix(strings.ToLower(text), scheme); cut {
			text = rest

			break
		}
	}

	text = strings.TrimSuffix(strings.ToLower(text), "/")

	host, given, err := net.SplitHostPort(text)
	if err != nil {
		host, given = strings.Trim(text, "[]"), strconv.Itoa(port)
	}

	number, err := strconv.ParseUint(given, 10, 16)
	if err != nil || number == 0 || (net.ParseIP(host) == nil && !validHostName(host)) {
		return "", "", false
	}

	return host, net.JoinHostPort(host, given), true
}
