package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/prusa3d/prusa-connect/internal/upgrade"
)

// candidateReasonLimit is how many bytes of what a failed candidate wrote are
// kept. The line that says why it stopped is the last one it writes.
const candidateReasonLimit = 2048

// rehearseCandidate runs the migration rehearsal of a staged candidate: the
// candidate's own `upgrade check`, so the migrations it rehearses are the ones
// it ships.
func rehearseCandidate(ctx context.Context, candidate, configPath string) (upgrade.RehearsalReport, error) {
	// Signature verification fixes candidate before this execution.
	command := exec.CommandContext( //nolint:gosec // verified private candidate path
		ctx, candidate, upgradeCommandArgs(configPath)...,
	)
	output, err := command.Output()
	if err != nil {
		return upgrade.RehearsalReport{}, withCandidateReason(err)
	}

	return decodeRehearsal(output)
}

// withCandidateReason adds what the candidate wrote before it failed. The exit
// status alone says that the rehearsal failed and never why.
func withCandidateReason(err error) error {
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return err
	}

	reason := strings.TrimSpace(string(exit.Stderr))
	if reason == "" {
		return err
	}
	if len(reason) > candidateReasonLimit {
		reason = "..." + strings.ToValidUTF8(reason[len(reason)-candidateReasonLimit:], "")
	}

	return fmt.Errorf("%w: %s", err, reason)
}
