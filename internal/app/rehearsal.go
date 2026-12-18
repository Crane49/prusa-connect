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
	// rehearsalTimeout is how long a candidate may take to rehearse. It is far
	// over what a host database on a slow disk needs, and it ends a candidate
	// that hangs.
	rehearsalTimeout = 30 * time.Minute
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
	timeout   time.Duration
	stopDelay time.Duration
	logger    *slog.Logger
}

func (c candidateCheck) run(ctx context.Context, candidate string) (upgrade.RehearsalReport, error) {
	limited, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	// Signature verification fixes candidate before this execution.
	command := exec.CommandContext( //nolint:gosec // verified private candidate path
		limited, candidate, upgradeCommandArgs(c.configPath)...,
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
	// The limit is this function's own, so reaching it is a failure of the
	// rehearsal and not a stop the caller asked for.
	if limited.Err() != nil {
		return upgrade.RehearsalReport{}, fmt.Errorf("the candidate did not finish in %s and was stopped", c.timeout)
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

// rehearsalRun is one migration rehearsal and its outcome. The requests that
// ask for it while it runs wait for the same run.
type rehearsalRun struct {
	done    chan struct{}
	journal upgrade.Journal
	err     error
	// waiting counts the requests that wait for the outcome.
	waiting int
}

// rehearse starts the migration rehearsal, or joins the one that runs, and
// waits for its outcome. The rehearsal belongs to the server: a request that
// ends first leaves it running, and the journal records how it ended.
func (m *maintenance) rehearse(ctx context.Context) (upgrade.Journal, error) {
	m.rehearseMu.Lock()
	run := m.rehearsing
	if run == nil {
		// Nothing takes a run from a server that stops, so none is handed over.
		if m.rehearsalsStopped {
			m.rehearseMu.Unlock()

			return upgrade.Journal{}, errServerStopping()
		}
		run = &rehearsalRun{done: make(chan struct{})}
		m.rehearsing = run
		m.rehearsals <- run
	}
	run.waiting++
	m.rehearseMu.Unlock()

	select {
	case <-run.done:
		return run.journal, run.err
	case <-ctx.Done():
		m.rehearseMu.Lock()
		run.waiting--
		m.rehearseMu.Unlock()

		return upgrade.Journal{}, fmt.Errorf("the migration rehearsal goes on without this request: %w", ctx.Err())
	}
}

// errServerStopping is what a prepare is told when the server stops before
// its rehearsal starts. The journal stays preflighted for the next prepare.
func errServerStopping() error {
	return fmt.Errorf("%w: the server is stopping", upgrade.ErrRehearsalStopped)
}

// runRehearsals runs each rehearsal a prepare asks for, until the server
// stops. A rehearsal stopped by that keeps its journal, and the next prepare
// runs it again.
func (m *maintenance) runRehearsals(ctx context.Context) {
	defer m.stopRehearsals()

	for {
		select {
		case <-ctx.Done():
			return
		case run := <-m.rehearsals:
			run.journal, run.err = m.service.Rehearse(ctx)
			// A cancel or the end of the server stopped it, and the candidate
			// failed nothing. The requests that wait are told so by name.
			if errors.Is(run.err, context.Canceled) {
				run.err = fmt.Errorf("%w: %w", upgrade.ErrRehearsalStopped, run.err)
			}
			m.publish(run.journal)

			m.rehearseMu.Lock()
			m.rehearsing = nil
			unheard := run.waiting == 0
			m.rehearseMu.Unlock()

			// A request that waits reports the failure itself. With none left,
			// this line is where an operator learns of it. A stop is no failure.
			if unheard && run.err != nil && !errors.Is(run.err, upgrade.ErrRehearsalStopped) {
				m.logger.ErrorContext(ctx, "the migration rehearsal failed with no request waiting for it",
					"error", run.err.Error())
			}
			close(run.done)
		}
	}
}

// stopRehearsals ends the hand-over when runRehearsals returns. A run handed
// over and not taken would keep its requests waiting until each one's own
// context ended, so it ends here, and no later run is accepted.
func (m *maintenance) stopRehearsals() {
	m.rehearseMu.Lock()
	defer m.rehearseMu.Unlock()

	m.rehearsalsStopped = true
	select {
	case run := <-m.rehearsals:
		run.err = errServerStopping()
		m.rehearsing = nil
		close(run.done)
	default:
	}
}
