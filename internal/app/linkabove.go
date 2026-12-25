package app

import (
	"context"
	"crypto/x509"
	"net"
	"strconv"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
)

// lookAbove connects to the server above, and answers the file its authority
// is trusted from when the plan keeps one.
func (s *linkSetup) lookAbove(
	ctx context.Context, plan *linkPlan, address string, encryption linkEncryption, fingerprint string, dryRun bool,
) (string, error) {
	switch encryption.mode {
	case httpapi.LinkTLSOff:
		return "", s.probe.cleartext(ctx, address)
	case httpapi.LinkTLSFiles:
		authorities, err := encryption.trusted()
		if err != nil {
			return "", err
		}

		_, err = s.probe.authority(ctx, address, authorities)

		return "", err
	}

	if fingerprint == "" && !dryRun {
		return "", httpfault.RequestInvalid("body.fingerprint",
			"expected the fingerprint a dry run of this request answers",
			"compare the fingerprint of a dry run with the one the server above shows, and send it")
	}

	presented, err := s.probe.authority(ctx, address, nil)
	if err != nil {
		return "", err
	}

	found := certificateFingerprint(presented)

	if fingerprint != "" && !sameFingerprint(fingerprint, found) {
		return "", httpfault.LinkAuthorityNotTrusted(address, found)
	}

	if sameFingerprint(found, s.authority.fingerprint()) {
		return "", httpfault.RequestInvalid("body.address", "expected the address of another server",
			address+" is this server")
	}

	plan.parent = presented

	parentFile, err := s.authority.parentFile(presented)
	if err != nil {
		return "", httpfault.Unexpected("name the certificate files of the link").Wrap(err)
	}

	return parentFile, nil
}

// lookAtPorts checks the two ports of the server above a join needs beside the
// join port at address. parent is the authority that port presented, and nil
// for a request that names its own or does not encrypt.
func (s *linkSetup) lookAtPorts(
	ctx context.Context, parent *x509.Certificate, address string, encryption linkEncryption, request httpapi.LinkJoin,
) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return httpfault.LinkAddressUnknown(address).Wrap(err)
	}

	at := func(asked, usual int) string {
		if asked == 0 {
			asked = usual
		}

		return net.JoinHostPort(host, strconv.Itoa(asked))
	}

	if err = s.probe.messages(ctx, at(request.MessagesPort, s.recipe.LeafPort), encryption.encrypts()); err != nil {
		return err
	}

	var trusted []*x509.Certificate

	switch {
	case parent != nil:
		trusted = []*x509.Certificate{parent}
	case encryption.encrypts():
		if trusted, err = encryption.trusted(); err != nil {
			return err
		}
	}

	return s.probe.files(ctx, at(request.FilesPort, s.recipe.FilesPortNumber), s.recipe.FilesChallenge, trusted)
}
