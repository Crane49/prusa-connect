package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// The first lines of a Fractal server, read from packages/fractal: its join
// port and the port the servers below keep their connection open to.
const (
	joinPortGreeting = `INFO {"server_id":"NC","server_name":"hq","auth_required":true,` +
		`"nonce":"KOAvz_xKZiPTQAs","domain":"hq"} ` + "\r\n"
	securedGreeting = `INFO {"server_id":"NC","server_name":"hq","auth_required":true,"tls_required":true,` +
		`"nonce":"KOAvz_xKZiPTQAs","domain":"hq"} ` + "\r\n"
	leafPortGreeting = `INFO {"server_id":"NC","server_name":"hq","auth_required":true,"tls_required":true,` +
		`"nonce":"KOAvz_xKZiPTQAs","domain":"hq","info_on_connect":true} ` + "\r\n"
	plainLeafGreeting = `INFO {"server_id":"NC","server_name":"hq","auth_required":true,` +
		`"nonce":"KOAvz_xKZiPTQAs","domain":"hq","info_on_connect":true} ` + "\r\n"
	plainNATSGreeting = `INFO {"server_id":"NC","server_name":"other","tls_required":true} ` + "\r\n"
)

// parentServer is a listener that greets like a server above and then, with a
// certificate, answers TLS on the same connection. It returns the address.
func parentServer(t *testing.T, greeting string, certificate *tls.Certificate) string {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	done := make(chan struct{})

	go func() {
		defer close(done)

		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			greetOnce(conn, greeting, certificate)
		}
	}()

	t.Cleanup(func() {
		_ = listener.Close()
		<-done
	})

	return listener.Addr().String()
}

func greetOnce(conn net.Conn, greeting string, certificate *tls.Certificate) {
	defer func() { _ = conn.Close() }()

	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	if _, err := conn.Write([]byte(greeting)); err != nil || certificate == nil {
		return
	}

	secured := tls.Server(conn, &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{*certificate},
	})
	if secured.Handshake() != nil {
		return
	}

	// The caller closes first, so its last read sees no reset.
	_, _ = secured.Read(make([]byte, 1))
}

// filesServer is the files port of a server above, over HTTPS with a
// certificate and over HTTP without one. challenge is what it asks for, as
// packages/fractal does for a request without a proof.
func filesServer(t *testing.T, challenge string, certificate *tls.Certificate) string {
	t.Helper()

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", challenge)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	server.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)

	if certificate == nil {
		server.Start()
	} else {
		server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{*certificate}}
		server.StartTLS()
	}

	t.Cleanup(server.Close)

	return server.Listener.Addr().String()
}

// certificateFor is what a server above presents after it accepted servers
// under hosts, and the authority that signed it.
func certificateFor(t *testing.T, hosts ...string) (*tls.Certificate, *x509.Certificate) {
	t.Helper()

	authority := linkAuthority{folder: t.TempDir(), now: time.Now}

	made, err := authority.certify(hosts)
	require.NoError(t, err)

	pair, err := tls.LoadX509KeyPair(made.Certificate, made.Key)
	require.NoError(t, err)

	signer, err := readCertificate(made.Authorities[0])
	require.NoError(t, err)

	return &pair, signer
}

// TestTheProbeReadsTheAuthorityOfTheServerAbove: the module presents the file
// this server writes, so its authority arrives in the chain.
func TestTheProbeReadsTheAuthorityOfTheServerAbove(t *testing.T) {
	t.Parallel()

	pair, signer := certificateFor(t, "127.0.0.1")
	address := parentServer(t, securedGreeting, pair)

	presented, err := newLinkProbe(time.Now).authority(t.Context(), address, nil)
	require.NoError(t, err)
	require.Equal(t, certificateFingerprint(signer), certificateFingerprint(presented))

	// The same authority named by the request is trusted, and another is not.
	_, err = newLinkProbe(time.Now).authority(t.Context(), address, []*x509.Certificate{signer})
	require.NoError(t, err)

	_, stranger := certificateFor(t, "127.0.0.1")
	_, err = newLinkProbe(time.Now).authority(t.Context(), address, []*x509.Certificate{stranger})
	requireCode(t, err, httpfault.CodeLinkAuthorityNotTrusted())
}

// TestTheProbeNamesEachWayAnAddressFails covers every answer an address may
// give that no server can join.
func TestTheProbeNamesEachWayAnAddressFails(t *testing.T) {
	t.Parallel()

	covering, _ := certificateFor(t, "127.0.0.1")
	other, _ := certificateFor(t, "workshop.example")
	alone := *covering
	alone.Certificate = covering.Certificate[:1]

	refused := func(_ context.Context, _, address string) (net.Conn, error) {
		return nil, &net.DNSError{Err: "no such host", Name: address, IsNotFound: true}
	}
	silent := func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()

		return nil, ctx.Err()
	}

	cases := map[string]struct {
		address string
		dial    func(context.Context, string, string) (net.Conn, error)
		code    fault.Code
	}{
		"the name does not resolve": {
			address: "nowhere.example:4222", dial: refused, code: httpfault.CodeLinkAddressUnknown(),
		},
		"nothing listens":   {address: closedPort(t), code: httpfault.CodeLinkPortRefused()},
		"nothing answers":   {address: "192.0.2.1:4222", dial: silent, code: httpfault.CodeLinkNoAnswer()},
		"a closed port map": {address: parentServer(t, "", nil), code: httpfault.CodeLinkPortRefused()},
		"another name": {
			address: parentServer(t, securedGreeting, other), code: httpfault.CodeLinkCertificateMismatch(),
		},
		"no authority": {
			address: parentServer(t, securedGreeting, &alone), code: httpfault.CodeLinkAuthorityNotPresented(),
		},
		"a web server": {
			address: parentServer(t, "HTTP/1.1 400 Bad Request\r\n\r\n", nil), code: httpfault.CodeLinkNotFractal(),
		},
		"another NATS server": {
			address: parentServer(t, plainNATSGreeting, covering), code: httpfault.CodeLinkNotFractal(),
		},
		"the other port": {
			address: parentServer(t, leafPortGreeting, covering), code: httpfault.CodeLinkNotFractal(),
		},
		"no encryption": {
			address: parentServer(t, joinPortGreeting, nil), code: httpfault.CodeLinkEncryptionDiffers(),
		},
	}

	for name, one := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			probe := newLinkProbe(time.Now)
			if one.dial != nil {
				probe.dial, probe.timeout = one.dial, 10*time.Millisecond
			}

			_, err := probe.authority(t.Context(), one.address, nil)
			requireCode(t, err, one.code)
		})
	}

	require.NoError(t, newLinkProbe(time.Now).cleartext(t.Context(), parentServer(t, joinPortGreeting, nil)))
	requireCode(t, newLinkProbe(time.Now).cleartext(t.Context(), parentServer(t, securedGreeting, covering)),
		httpfault.CodeLinkEncryptionDiffers())
}

// TestTheProbeNamesThePortThatFails holds ADR-20261222-34r rule 13 for the two
// ports beside the join port.
func TestTheProbeNamesThePortThatFails(t *testing.T) {
	t.Parallel()

	const proof = "Fractal-Proof"

	pair, signer := certificateFor(t, "127.0.0.1")
	other, _ := certificateFor(t, "127.0.0.1")
	trusted := []*x509.Certificate{signer}

	messages := func(probe linkProbe, address string, trusted []*x509.Certificate) error {
		return probe.messages(t.Context(), address, trusted != nil)
	}
	files := func(probe linkProbe, address string, trusted []*x509.Certificate) error {
		return probe.files(t.Context(), address, proof, trusted)
	}
	silent := func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()

		return nil, ctx.Err()
	}

	for name, one := range map[string]struct {
		look    func(linkProbe, string, []*x509.Certificate) error
		address string
		trusted []*x509.Certificate
		dial    func(context.Context, string, string) (net.Conn, error)
		port    string
		detail  string
	}{
		"messages":                    {look: messages, address: parentServer(t, leafPortGreeting, pair), trusted: trusted},
		"messages without encryption": {look: messages, address: parentServer(t, plainLeafGreeting, nil)},
		"files":                       {look: files, address: filesServer(t, proof, pair), trusted: trusted},
		"files without encryption":    {look: files, address: filesServer(t, proof, nil)},
		"messages closed": {
			look: messages, address: closedPort(t), trusted: trusted, port: "messages", detail: "refuses the connection",
		},
		"messages published and closed inside": {
			look: messages, address: parentServer(t, "", nil), trusted: trusted,
			port: "messages", detail: "refuses the connection",
		},
		"messages blocked": {
			look: messages, address: "192.0.2.1:7422", dial: silent, trusted: trusted,
			port: "messages", detail: "does not answer",
		},
		"the join port as messages": {
			look: messages, address: parentServer(t, securedGreeting, pair), trusted: trusted,
			port: "messages", detail: "something else answers",
		},
		"files closed": {
			look: files, address: closedPort(t), trusted: trusted, port: "files", detail: "refuses the connection",
		},
		"files published and closed inside": {
			look: files, address: parentServer(t, "", nil), trusted: trusted,
			port: "files", detail: "refuses the connection",
		},
		"files closed inside without encryption": {
			look: files, address: parentServer(t, "", nil), port: "files", detail: "refuses the connection",
		},
		"files blocked": {
			look: files, address: "192.0.2.1:8443", dial: silent, trusted: trusted,
			port: "files", detail: "does not answer",
		},
		"files of another authority": {
			look: files, address: filesServer(t, proof, other), trusted: trusted,
			port: "files", detail: "something else answers",
		},
		"a web server as files": {
			look: files, address: filesServer(t, "Basic", pair), trusted: trusted,
			port: "files", detail: "something else answers",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			probe := newLinkProbe(time.Now)
			if one.dial != nil {
				probe.dial, probe.timeout = one.dial, 10*time.Millisecond
			}

			err := one.look(probe, one.address, one.trusted)
			if one.port == "" {
				require.NoError(t, err)

				return
			}

			requirePort(t, err, one.port, one.address)
			require.ErrorContains(t, err, one.detail)
		})
	}
}

// requirePort checks that a refusal names one port of the server above.
func requirePort(t *testing.T, err error, port, address string) {
	t.Helper()

	requireCode(t, err, httpfault.CodeLinkPortUnreachable())

	raised, ok := errors.AsType[*fault.Fault](err)
	require.True(t, ok)
	require.Equal(t, fault.Params{
		fault.StringParam("port", port), fault.StringParam("address", address),
	}, raised.Params())
}

// closedPort is an address of this machine nothing listens on.
func closedPort(t *testing.T) string {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, listener.Close())

	return listener.Addr().String()
}

func TestAnAddressIsReadAsAPersonWritesIt(t *testing.T) {
	t.Parallel()

	for written, want := range map[string]string{
		"workshop.example":            "workshop.example:4222",
		" Workshop.example:5222 ":     "workshop.example:5222",
		"tls://workshop.example/":     "workshop.example:4222",
		"192.168.1.5":                 "192.168.1.5:4222",
		"fd00::5":                     "[fd00::5]:4222",
		"[fd00::5]:5222":              "[fd00::5]:5222",
		"":                            "",
		"workshop example":            "",
		"workshop.example:0":          "",
		"workshop.example:70000":      "",
		"workshop.example/api/v1/ui":  "",
		"user:secret@example.com:422": "",
	} {
		_, address, ok := linkAddress(written, 4222)
		require.Equal(t, want, address, "%q", written)
		require.Equal(t, want != "", ok, "%q", written)
	}
}

// TestTheLinkAuthorityStaysAndTheCertificateFollowsTheNames: every server that
// joined trusts the authority, so only the certificate may change.
func TestTheLinkAuthorityStaysAndTheCertificateFollowsTheNames(t *testing.T) {
	t.Parallel()

	authority := linkAuthority{folder: filepath.Join(t.TempDir(), "certs", "link"), now: time.Now}
	require.Empty(t, authority.fingerprint())

	made, err := authority.certify([]string{"workshop.example", "192.168.1.5"})
	require.NoError(t, err)

	signer, first := authority.fingerprint(), readFile(t, made.Certificate)
	require.NotEmpty(t, signer)

	same, err := authority.certify([]string{"192.168.1.5"})
	require.NoError(t, err)
	require.Equal(t, made, same)
	require.Equal(t, first, readFile(t, made.Certificate), "a covered name made a new certificate")

	_, err = authority.certify([]string{"other.example"})
	require.NoError(t, err)
	require.NotEqual(t, first, readFile(t, made.Certificate))
	require.Equal(t, signer, authority.fingerprint())

	for _, key := range []string{made.Key, filepath.Join(authority.folder, caKeyFile)} {
		info, statErr := os.Stat(key)
		require.NoError(t, statErr)
		require.Zero(t, info.Mode().Perm()&0o077, "%s is mode %s", key, strconv.FormatUint(uint64(info.Mode()), 8))
	}

	// A damaged authority is an error and never replaced.
	require.NoError(t, os.WriteFile(filepath.Join(authority.folder, caCertFile), []byte("damaged"), 0o600))

	_, err = authority.certify([]string{"other.example"})
	require.ErrorIs(t, err, errLinkAuthority)
}
