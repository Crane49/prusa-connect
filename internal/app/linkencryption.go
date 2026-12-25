package app

import (
	"crypto/tls"
	"crypto/x509"
	"path/filepath"
	"strings"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
)

// The schemes the module reads in an address of the network.
const (
	linkSchemeEncrypted = "tls://"
	linkSchemeCleartext = "nats://"
)

// checkFiles refuses certificate files the module could not serve with. host is
// the name the servers below check, and empty when nobody connects here. listen
// is what ownListen answers.
func (s *linkSetup) checkFiles(files linkEncryption, host, listen string) error {
	authorities, err := files.trusted()
	if err != nil {
		return err
	}

	certificate, err := readOwnPEM("certificate", files.Certificate)
	if err != nil {
		return err
	}

	key, err := readOwnPEM("key", files.Key)
	if err != nil {
		return err
	}

	pair, err := tls.X509KeyPair(certificate, key)
	if err != nil {
		return tlsFileRefused("certificate", err)
	}

	roots, between := x509.NewCertPool(), x509.NewCertPool()
	for _, authority := range authorities {
		roots.AddCert(authority)
	}

	for _, raw := range pair.Certificate[1:] {
		if cert, parseErr := x509.ParseCertificate(raw); parseErr == nil {
			between.AddCert(cert)
		}
	}

	if _, err = pair.Leaf.Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: between, DNSName: host, CurrentTime: s.now(),
	}); err != nil {
		return tlsFileRefused("certificate", err)
	}

	if err = pair.Leaf.VerifyHostname(listen); err != nil {
		return httpfault.RequestInvalid("body.tls_files.certificate",
			"expected a certificate that covers the address "+listen+" too",
			"the link connects to itself at "+listen+" and checks the certificate there").Wrap(err)
	}

	return nil
}

// tlsFileRefused names the member and never what the file holds.
func tlsFileRefused(member string, cause error) error {
	refused := httpfault.RequestInvalid("body.tls_files."+member,
		"expected the absolute path of a PEM file this server can read, a certificate that belongs to its key, "+
			"covers the address and is signed by the authority",
		"the "+member+" cannot be used")
	if cause == nil {
		return refused
	}

	return refused.Wrap(cause)
}

// checkEncryption refuses a tls member the rest of the request contradicts.
func checkEncryption(encryption httpapi.LinkEncryption) error {
	switch {
	case encryption.TLS == httpapi.LinkTLSOff && !encryption.AcceptCleartext:
		return httpfault.RequestInvalid("body.accept_cleartext", "expected true when tls is off",
			"without encryption anybody on the network can read and change what the servers send")
	case (encryption.TLS == httpapi.LinkTLSFiles) != (encryption.TLSFiles != nil):
		return httpfault.RequestInvalid("body.tls_files", "expected when tls is files, and only then",
			"tls and tls_files do not go together")
	}

	return nil
}

// linkEncryption is how an operation encrypts the connections. The files are
// set for httpapi.LinkTLSFiles alone.
type linkEncryption struct {
	linkCertificate

	mode string
}

func (e linkEncryption) encrypts() bool { return e.mode != httpapi.LinkTLSOff }

func (e linkEncryption) scheme() string {
	if e.encrypts() {
		return linkSchemeEncrypted
	}

	return linkSchemeCleartext
}

// trusted reads the authority files. A connection checked against none would
// trust everybody, so an empty list is refused.
func (e linkEncryption) trusted() ([]*x509.Certificate, error) {
	if len(e.Authorities) == 0 {
		return nil, tlsFileRefused("authority", nil)
	}

	out := make([]*x509.Certificate, 0, len(e.Authorities))

	for _, path := range e.Authorities {
		if !filepath.IsAbs(path) {
			return nil, tlsFileRefused("authority", nil)
		}

		authority, err := readCertificate(path)
		if err != nil {
			return nil, tlsFileRefused("authority", err)
		}

		out = append(out, authority)
	}

	return out, nil
}

// readOwnPEM reads one file the operator keeps on this server.
func readOwnPEM(member, path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, tlsFileRefused(member, nil)
	}

	raw, err := readPEMFile(path)
	if err != nil {
		return nil, tlsFileRefused(member, err)
	}

	return raw, nil
}

// encryptionOf is the encryption the request asks for, and the one the link
// has when the request leaves it out. A link that neither accepts nor joins
// starts with a certificate of this server's own authority.
func (s *linkSetup) encryptionOf(state linkState, request httpapi.LinkEncryption) (linkEncryption, error) {
	if err := checkEncryption(request); err != nil {
		return linkEncryption{}, err
	}

	switch request.TLS {
	case "":
	case httpapi.LinkTLSFiles:
		return linkEncryption{
			mode: request.TLS, Certificate: request.TLSFiles.Certificate, Key: request.TLSFiles.Key,
			Authorities: []string{request.TLSFiles.Authority},
		}, nil
	default:
		return linkEncryption{mode: request.TLS}, nil
	}

	held := linkEncryption{mode: s.encryptionIn(state.settings)}

	switch held.mode {
	case "":
		held.mode = httpapi.LinkTLSAuto
	case httpapi.LinkTLSFiles:
		held.Certificate = linkSetting[string](state.settings, linkSettingCertificate)
		held.Key = linkSetting[string](state.settings, linkSettingKey)

		for _, one := range s.withoutParents(linkSetting[[]any](state.settings, linkSettingAuthorities)) {
			path, _ := one.(string)
			held.Authorities = append(held.Authorities, path)
		}
	}

	return held, nil
}

// filesBroken reports whether the link serves with certificate files that this
// server cannot use, which stops the module at its start.
func (s *linkSetup) filesBroken(state linkState) bool {
	held, err := s.encryptionOf(state, httpapi.LinkEncryption{})
	if err != nil || held.mode != httpapi.LinkTLSFiles {
		return false
	}

	host, _, _ := linkAddress(linkSetting[string](state.settings, linkSettingAdvertise), s.recipe.LeafPort)

	return s.checkFiles(held, host, ownListen(state.settings, false)) != nil
}

// encryptionIn is how a link with these settings encrypts its connections, and
// empty for one that neither accepts nor joins.
func (s *linkSetup) encryptionIn(settings map[string]any) string {
	certificate := linkSetting[string](settings, linkSettingCertificate)
	advertised := linkSetting[string](settings, linkSettingAdvertise)

	// The module serves TLS to the servers below when it has a certificate.
	encrypts := certificate != "" || strings.HasPrefix(advertised, linkSchemeEncrypted)

	if advertised == "" {
		if linkSetting[string](settings, linkSettingJoinAddress) == "" {
			return ""
		}

		encrypts = joinEncrypts(settings)
	}

	switch {
	case !encrypts:
		return httpapi.LinkTLSOff
	case certificate == "" || s.authority.signs(certificate):
		return httpapi.LinkTLSAuto
	}

	return httpapi.LinkTLSFiles
}

// joinEncrypts reports whether the module encrypts its connection to the
// server above. A tls block is enough for that, whatever the scheme says.
func joinEncrypts(settings map[string]any) bool {
	return linkSetting[map[string]any](settings, linkSettingTLS) != nil ||
		strings.HasPrefix(linkSetting[string](settings, linkSettingJoinAddress), linkSchemeEncrypted)
}

// trustIn is what a server below checks the certificate of this one against:
// the file of its authority, and nothing without encryption.
func (s *linkSetup) trustIn(settings map[string]any) string {
	if strings.HasPrefix(linkSetting[string](settings, linkSettingAdvertise), linkSchemeCleartext) &&
		linkSetting[string](settings, linkSettingCertificate) == "" {
		return ""
	}

	own := s.withoutParents(linkSetting[[]any](settings, linkSettingAuthorities))
	if len(own) == 0 {
		return ""
	}

	path, _ := own[0].(string)

	return path
}
