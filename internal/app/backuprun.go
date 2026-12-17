package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/prusa3d/prusa-connect/internal/upgrade"
)

// backupTimeout is how long a backup asked for over the API may take. A
// Raspberry Pi 4 backs up 881 MiB of databases in about eight minutes, so this
// is far over what a large print history needs, and it ends a backup that
// hangs.
const backupTimeout = 2 * time.Hour

// backupRun is one backup asked for over the API, and its outcome. The
// requests that ask for a backup while it runs wait for the same one.
type backupRun struct {
	// toVersion is the update the backup precedes, empty when it names none.
	// A request that names another update does not wait for this run.
	toVersion string
	create    func(context.Context) (upgrade.BackupManifest, error)
	done      chan struct{}
	manifest  upgrade.BackupManifest
	err       error
	// waiting counts the requests that wait for the outcome.
	waiting int
}

// backUp starts the backup create makes, or joins the one that runs, and waits
// for its outcome. The backup belongs to the server: a request that ends first
// leaves it running, and the backup appears in the list when it is done.
func (m *maintenance) backUp(
	ctx context.Context,
	toVersion string,
	create func(context.Context) (upgrade.BackupManifest, error),
) (upgrade.BackupManifest, error) {
	m.backupMu.Lock()
	run := m.backingUp
	switch {
	case run == nil && m.backupsStopped:
		m.backupMu.Unlock()

		return upgrade.BackupManifest{}, errBackupServerStopping
	case run == nil:
		run = &backupRun{toVersion: toVersion, create: create, done: make(chan struct{})}
		m.backingUp = run
		m.backupRuns <- run
	case run.toVersion != toVersion:
		m.backupMu.Unlock()

		return upgrade.BackupManifest{}, fmt.Errorf("%w: a backup before version %q is being created",
			upgrade.ErrUpgradeBusy, run.toVersion)
	}
	run.waiting++
	m.backupMu.Unlock()

	select {
	case <-run.done:
		return run.manifest, run.err
	case <-ctx.Done():
		m.backupMu.Lock()
		run.waiting--
		m.backupMu.Unlock()

		return upgrade.BackupManifest{}, fmt.Errorf("the backup goes on without this request: %w", ctx.Err())
	}
}

// errBackupServerStopping is the answer to a backup the stop of the server
// leaves unfinished or never started.
var errBackupServerStopping = errors.New("the server stopped before the backup was finished")

// runBackups runs each backup a request asks for, for up to limit each, until
// the server stops. A backup stopped by either leaves nothing behind: the
// backup manager removes what it had copied.
func (m *maintenance) runBackups(ctx context.Context, limit time.Duration) {
	defer m.stopBackups()

	for {
		select {
		case <-ctx.Done():
			return
		case run := <-m.backupRuns:
			limited, cancel := context.WithTimeout(ctx, limit)
			run.manifest, run.err = run.create(limited)
			// Read before cancel, which ends limited whatever happened.
			overran := errors.Is(limited.Err(), context.DeadlineExceeded)
			cancel()
			switch {
			case run.err == nil:
			case ctx.Err() != nil:
				run.err = fmt.Errorf("%w: %w", errBackupServerStopping, run.err)
			case overran:
				run.err = fmt.Errorf("the backup did not finish in %s and was stopped: %w", limit, run.err)
			}

			m.backupMu.Lock()
			m.backingUp = nil
			unheard := run.waiting == 0
			m.backupMu.Unlock()

			// A request that waits reports the failure itself. With none left,
			// this line is where an operator learns of it.
			if unheard && run.err != nil && ctx.Err() == nil {
				m.logger.ErrorContext(ctx, "the backup failed with no request waiting for it",
					"error", run.err.Error())
			}
			close(run.done)
		}
	}
}

// stopBackups ends the hand-over when runBackups returns. A run handed over and
// not taken would keep its requests waiting until each one's own context
// ended, so it ends here, and no later run is accepted.
func (m *maintenance) stopBackups() {
	m.backupMu.Lock()
	defer m.backupMu.Unlock()

	m.backupsStopped = true
	select {
	case run := <-m.backupRuns:
		run.err = errBackupServerStopping
		m.backingUp = nil
		close(run.done)
	default:
	}
}
