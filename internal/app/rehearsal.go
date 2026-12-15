package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/prusa3d/prusa-connect/internal/app/config"
	"github.com/prusa3d/prusa-connect/internal/upgrade"
)

const (
	// rehearsalDirPrefix starts the name of the directory a rehearsal keeps its
	// copy of the host database in, beside the configuration overlay.
	rehearsalDirPrefix = ".upgrade-rehearsal-"
	// rehearsalStopDelay is how long a candidate asked to stop has to remove
	// its copy before it is killed.
	rehearsalStopDelay = 10 * time.Second
	// candidateReasonLimit is how many bytes of what a failed candidate wrote
	// are kept. The line that says why it stopped is the last one it writes.
	candidateReasonLimit = 2048
)

// rehearsalDir is where a rehearsal makes its copy of the host database:
// beside the configuration overlay.
func rehearsalDir(core config.Core) string {
	return filepath.Dir(core.Overlay)
}

// candidateCheck runs the migration rehearsal of a staged candidate: the
// candidate's own `upgrade check`, so the migrations it rehearses are the ones
// it ships.
type candidateCheck struct {
	configPath string
	// snapshots is the directory the candidate makes its rehearsal copy in.
	snapshots string
	stopDelay time.Duration
	logger    *slog.Logger
}

func (c candidateCheck) run(ctx context.Context, candidate string) (upgrade.RehearsalReport, error) {
	// Signature verification fixes candidate before this execution.
	command := exec.CommandContext( //nolint:gosec // verified private candidate path
		ctx, candidate, upgradeCommandArgs(c.configPath)...,
	)
	// A killed candidate never removes its copy of the database, so it is
	// asked to stop first. Windows has no such request, and kills.
	command.Cancel = func() error {
		err := command.Process.Signal(syscall.SIGTERM)
		if err == nil || errors.Is(err, os.ErrProcessDone) {
			return err
		}

		return command.Process.Kill()
	}
	command.WaitDelay = c.stopDelay

	output, err := command.Output()
	// One rehearsal runs at a time, so a copy still here is one this candidate
	// left: it was killed, or it is a version that does not clean up.
	sweepLeftRehearsals(ctx, c.snapshots, c.logger)
	if ctx.Err() != nil {
		return upgrade.RehearsalReport{}, ctx.Err()
	}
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

// sweepStaleRehearsals removes the copies earlier rehearsals left, at start.
// A candidate killed during a rehearsal leaves its copy of the host database,
// and no rehearsal runs yet, so every copy found is stale.
func sweepStaleRehearsals(ctx context.Context, core config.Core, logger *slog.Logger) {
	sweepLeftRehearsals(ctx, rehearsalDir(core), logger)
}

// sweepLeftRehearsals removes the rehearsal copies in dir and logs the ones it
// cannot remove. A copy left on disk takes room and says nothing about the
// candidate, so it never fails the rehearsal or the start.
func sweepLeftRehearsals(ctx context.Context, dir string, logger *slog.Logger) {
	if err := sweepRehearsals(dir); err != nil {
		logger.WarnContext(ctx, "a rehearsal copy of an upgrade is left on disk and has to be removed by hand",
			"dir", dir, "error", err.Error())
	}
}

// sweepRehearsals removes the rehearsal copies left in dir. It removes a
// directory whose name starts with rehearsalDirPrefix and nothing else: a file
// or a link of that name is not something a rehearsal makes.
func sweepRehearsals(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list rehearsal copies: %w", err)
	}

	var failures []error
	for _, entry := range entries {
		if !entry.Type().IsDir() || !strings.HasPrefix(entry.Name(), rehearsalDirPrefix) {
			continue
		}
		if err = os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			failures = append(failures, fmt.Errorf("remove rehearsal copy: %w", err))
		}
	}

	return errors.Join(failures...)
}
