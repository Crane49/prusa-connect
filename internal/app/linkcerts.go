package app

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/internal/kernel/atomicfile"
)

// The files of the link authority, in a folder beside the overlay. The first-run
// wizard writes none of them, because every server that joined trusts this
// authority.
const (
	linkCertsDir  = "link"
	linkCertFile  = "link.crt"
	linkKeyFile   = "link.key"
	linkParentPre = "parent-"
	linkParentExt = ".crt"
)

// maxPEMFile is the largest certificate or key file this server reads.
const maxPEMFile = 1 << 20

// errLinkAuthority reports a file of the link authority this server cannot
// read. It makes no new authority then, because the servers that joined trust
// the one in the file.
var errLinkAuthority = errors.New("app: the certificate authority for links cannot be read")

// errNotPEMFile reports a path that cannot be a certificate or a key: a
// directory, a device, a pipe or a file that is too large.
var errNotPEMFile = errors.New("app: not a certificate or key file")

// linkAuthority is the certificate authority this server signs its own link
// certificate with, and the authority of the server above beside it.
type linkAuthority struct {
	folder string
	now    func() time.Time
}

// newLinkAuthority is the authority of the server with this overlay.
func newLinkAuthority(overlay string, now func() time.Time) linkAuthority {
	return linkAuthority{folder: linkCertsPath(overlay), now: now}
}

// linkCertsPath is the folder of the link authority. It is beside the overlay,
// which a server writes while it runs. The folder of the configuration file can
// be read-only.
func linkCertsPath(overlay string) string {
	return filepath.Join(filepath.Dir(overlay), certsDir, linkCertsDir)
}

// linkCertificate is the files a link serves TLS with and trusts.
type linkCertificate struct {
	Certificate string
	Key         string
	Authorities []string
}

// files is where certify writes, as the settings of the module name them. It
// writes nothing, so a dry run can name them too.
func (a linkAuthority) files() (linkCertificate, error) {
	folder, err := filepath.Abs(a.folder)
	if err != nil {
		return linkCertificate{}, fmt.Errorf("resolve %s: %w", a.folder, err)
	}

	return linkCertificate{
		Certificate: filepath.Join(folder, linkCertFile),
		Key:         filepath.Join(folder, linkKeyFile),
		Authorities: []string{filepath.Join(folder, caCertFile)},
	}, nil
}

// signs reports whether certificate is the file this authority writes its own
// certificate to.
func (a linkAuthority) signs(certificate string) bool {
	own, err := a.files()

	return err == nil && certificate == own.Certificate
}

// parentFile is where trust writes the authority of a server above. Its name
// carries the fingerprint, so a join that fails leaves the file the join
// before it trusts.
func (a linkAuthority) parentFile(parent *x509.Certificate) (string, error) {
	folder, err := filepath.Abs(a.folder)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", a.folder, err)
	}

	digest := sha256.Sum256(parent.Raw)

	return filepath.Join(folder, linkParentPre+hex.EncodeToString(digest[:])+linkParentExt), nil
}

// keepsParent reports whether trust wrote this file.
func (a linkAuthority) keepsParent(path string) bool {
	folder, err := filepath.Abs(a.folder)
	name := filepath.Base(path)

	return err == nil && filepath.Dir(path) == folder &&
		strings.HasPrefix(name, linkParentPre) && strings.HasSuffix(name, linkParentExt)
}

// check makes the checks of certify and trust that write nothing: the
// folder takes a file, and the authority in it can be read.
func (a linkAuthority) check() error {
	if err := writableFolder(a.folder); err != nil {
		return err
	}

	_, _, _, err := a.held(a.folder)

	return err
}

// writableFolder reports why a file cannot be made in folder, or in the
// nearest folder above it that exists. It leaves nothing behind.
func writableFolder(folder string) error {
	folder, err := filepath.Abs(folder)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", folder, err)
	}

	for {
		_, err = os.Stat(folder)
		if err == nil {
			break
		}

		if above := filepath.Dir(folder); errors.Is(err, fs.ErrNotExist) && above != folder {
			folder = above

			continue
		}

		return fmt.Errorf("read the folder: %w", err)
	}

	probe, err := os.CreateTemp(folder, ".writable.*")
	if err != nil {
		return fmt.Errorf("write in the folder: %w", err)
	}

	if err = errors.Join(probe.Close(), os.Remove(probe.Name())); err != nil {
		return fmt.Errorf("write in the folder: %w", err)
	}

	return nil
}

// certify makes sure this server has a certificate for hosts, signed by its
// authority, in the files the files method names. It makes the authority the
// first time and signs a new certificate only when the one it has does not
// cover a host.
func (a linkAuthority) certify(hosts []string) (linkCertificate, error) {
	made, err := a.files()
	if err != nil {
		return linkCertificate{}, err
	}

	folder := filepath.Dir(made.Certificate)
	if err = os.MkdirAll(folder, certsDirMode); err != nil {
		return linkCertificate{}, fmt.Errorf("create %s: %w", folder, err)
	}

	caCert, caKey, err := a.authority(folder)
	if err != nil {
		return linkCertificate{}, err
	}

	if a.covers(made, caCert, hosts) {
		return made, nil
	}

	// Nothing renews this certificate, so it is valid as long as the
	// authority. Only a server trusts it, and no server limits the time as a
	// browser does.
	certPEM, keyBytes, err := newLeaf(caCert, caKey, hosts, a.now(), caCert.NotAfter)
	if err != nil {
		return linkCertificate{}, err
	}

	// The authority follows the certificate in the file, so this server
	// presents it and a server below can read its fingerprint before it
	// trusts it.
	certPEM = append(certPEM, pemOf("CERTIFICATE", caCert.Raw)...)

	if err = atomicfile.Write(made.Key, keyBytes, keyFileMode); err != nil {
		return linkCertificate{}, err
	}

	if err = atomicfile.Write(made.Certificate, certPEM, certFileMode); err != nil {
		return linkCertificate{}, err
	}

	return made, nil
}

// held reads the authority from folder, and answers false when folder has none.
func (a linkAuthority) held(folder string) (*x509.Certificate, *ecdsa.PrivateKey, bool, error) {
	certPath, keyPath := filepath.Join(folder, caCertFile), filepath.Join(folder, caKeyFile)

	cert, certErr := readCertificate(certPath)
	key, keyErr := readECKey(keyPath)

	switch {
	case certErr == nil && keyErr == nil:
		if !key.PublicKey.Equal(cert.PublicKey) {
			return nil, nil, false, fmt.Errorf("%w: %s is not the key of %s", errLinkAuthority, keyPath, certPath)
		}

		return cert, key, true, nil
	case !errors.Is(certErr, fs.ErrNotExist):
		return nil, nil, false, fmt.Errorf("%w: %w", errLinkAuthority, errors.Join(certErr, keyErr))
	}

	return nil, nil, false, nil
}

// authority reads the authority from folder, and makes one when folder has
// none.
func (a linkAuthority) authority(folder string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	if cert, key, found, err := a.held(folder); found || err != nil {
		return cert, key, err
	}

	certPath, keyPath := filepath.Join(folder, caCertFile), filepath.Join(folder, caKeyFile)

	// With no certificate nobody trusts this authority yet, so a key alone is
	// left of a write that did not finish.
	key, cert, der, err := newAuthority(a.now())
	if err != nil {
		return nil, nil, err
	}

	keyBytes, err := keyPEM(key)
	if err != nil {
		return nil, nil, err
	}

	if err = atomicfile.Write(keyPath, keyBytes, keyFileMode); err != nil {
		return nil, nil, err
	}

	if err = atomicfile.Write(certPath, pemOf("CERTIFICATE", der), certFileMode); err != nil {
		return nil, nil, err
	}

	return cert, key, nil
}

// covers reports whether the certificate on disk is signed by the authority
// and valid for every host.
func (a linkAuthority) covers(made linkCertificate, caCert *x509.Certificate, hosts []string) bool {
	cert, err := readCertificate(made.Certificate)
	if err != nil {
		return false
	}

	if key, keyErr := readECKey(made.Key); keyErr != nil || !key.PublicKey.Equal(cert.PublicKey) {
		return false
	}

	roots := x509.NewCertPool()
	roots.AddCert(caCert)

	for _, host := range hosts {
		if _, err = cert.Verify(x509.VerifyOptions{
			Roots: roots, DNSName: host, CurrentTime: a.now(),
		}); err != nil {
			return false
		}
	}

	return true
}

// trust keeps the authority of the server above and answers its file.
func (a linkAuthority) trust(parent *x509.Certificate) (string, error) {
	path, err := a.parentFile(parent)
	if err != nil {
		return "", err
	}

	if err = os.MkdirAll(filepath.Dir(path), certsDirMode); err != nil {
		return "", fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}

	return path, atomicfile.Write(path, pemOf("CERTIFICATE", parent.Raw), certFileMode)
}

// fingerprint is the fingerprint of this server's own authority, and empty
// while it has none.
func (a linkAuthority) fingerprint() string {
	cert, err := readCertificate(filepath.Join(a.folder, caCertFile))
	if err != nil {
		return ""
	}

	return certificateFingerprint(cert)
}

// certificateFingerprint is the SHA-256 of a certificate as openssl prints it.
func certificateFingerprint(cert *x509.Certificate) string {
	digest := sha256.Sum256(cert.Raw)
	pairs := make([]string, 0, len(digest))

	for _, one := range digest {
		pairs = append(pairs, strings.ToUpper(hex.EncodeToString([]byte{one})))
	}

	return strings.Join(pairs, ":")
}

// sameFingerprint compares two fingerprints as a person may write them: in
// either case, and with or without the separators.
func sameFingerprint(a, b string) bool {
	plain := func(text string) string {
		return strings.ToUpper(strings.NewReplacer(":", "", " ", "").Replace(text))
	}

	return a != "" && plain(a) == plain(b)
}

// readPEMFile reads a regular file of at most maxPEMFile bytes. The path can be
// an operator's own, and a read of a pipe or a device would never end.
func readPEMFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a regular file", errNotPEMFile, path)
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer func() { _ = file.Close() }()

	raw, err := io.ReadAll(io.LimitReader(file, maxPEMFile+1))
	if err != nil {
		return nil, err
	}

	if len(raw) > maxPEMFile {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", errNotPEMFile, path, maxPEMFile)
	}

	return raw, nil
}

// readCertificate reads the first certificate of a PEM file.
func readCertificate(path string) (*x509.Certificate, error) {
	raw, err := readPEMFile(path)
	if err != nil {
		return nil, fmt.Errorf("read a certificate: %w", err)
	}

	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, fmt.Errorf("%s holds no PEM certificate", path)
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("read the certificate in %s: %w", path, err)
	}

	return cert, nil
}

// readECKey reads the private key keyPEM wrote.
func readECKey(path string) (*ecdsa.PrivateKey, error) {
	raw, err := readPEMFile(path)
	if err != nil {
		return nil, fmt.Errorf("read a key: %w", err)
	}

	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, fmt.Errorf("%s holds no PEM key", path)
	}

	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("read the key in %s: %w", path, err)
	}

	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s: %w", path, errNotECDSA)
	}

	return key, nil
}
