package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/upgrade"
)

// backupHolder returns a holder that runs its backups until the test ends, as
// a running server does.
func backupHolder(t *testing.T) *maintenance {
	t.Helper()

	holder := &maintenance{logger: discard(), backupRuns: make(chan *backupRun, 1)}
	serveBackups(t.Context(), t, holder)

	return holder
}

// serveBackups runs the holder's backups until ctx ends, and waits for that at
// the end of the test.
func serveBackups(ctx context.Context, t *testing.T, holder *maintenance) {
	t.Helper()

	ended := make(chan struct{})
	go func() {
		defer close(ended)
		holder.runBackups(ctx, backupTimeout)
	}()
	t.Cleanup(func() { <-ended })
}

// waitersOf reports how many requests wait for the backup that runs, and -1
// when none runs.
func waitersOf(holder *maintenance) int {
	holder.backupMu.Lock()
	defer holder.backupMu.Unlock()

	if holder.backingUp == nil {
		return -1
	}

	return holder.backingUp.waiting
}

// TestABackupOutlivesTheRequestThatStartedIt ends the request while the backup
// copies, as the request budget and the web app's own timeout did after 30
// seconds. The backup goes on, and a second create waits for the same backup.
func TestABackupOutlivesTheRequestThatStartedIt(t *testing.T) {
	t.Parallel()

	holder := backupHolder(t)
	var runs atomic.Int32
	running := make(chan struct{})
	finish := make(chan struct{})
	stoppedWithRequest := make(chan bool, 1)

	request, endRequest := context.WithCancel(t.Context())
	abandoned := make(chan error, 1)
	go func() {
		_, err := holder.backUp(request, "", func(ctx context.Context) (upgrade.BackupManifest, error) {
			runs.Add(1)
			close(running)
			<-finish
			stoppedWithRequest <- ctx.Err() != nil

			return upgrade.BackupManifest{ID: "20261217T120000Z-1.0.0"}, nil
		})
		abandoned <- err
	}()
	<-running
	endRequest()
	require.ErrorIs(t, <-abandoned, context.Canceled)

	type outcome struct {
		manifest upgrade.BackupManifest
		err      error
	}
	joined := make(chan outcome, 1)
	go func() {
		manifest, err := holder.backUp(t.Context(), "", func(context.Context) (upgrade.BackupManifest, error) {
			return upgrade.BackupManifest{}, errors.New("a second backup was started")
		})
		joined <- outcome{manifest, err}
	}()
	// The second create has to be waiting before the backup ends, or it would
	// start a backup of its own and prove nothing about joining.
	require.Eventually(t, func() bool { return waitersOf(holder) == 1 }, 30*time.Second, time.Millisecond)

	close(finish)
	second := <-joined
	require.NoError(t, second.err)
	require.Equal(t, "20261217T120000Z-1.0.0", second.manifest.ID)
	require.False(t, <-stoppedWithRequest, "the backup was stopped with its request")
	require.Equal(t, int32(1), runs.Load())
}

// TestABackupFailureReachesTheRequestThatWaits fails the copy of a database.
// The request that waits is answered with the reason.
func TestABackupFailureReachesTheRequestThatWaits(t *testing.T) {
	t.Parallel()

	holder := backupHolder(t)
	failure := errors.New("snapshot SQLite database resource-history: disk I/O error")

	_, err := holder.backUp(t.Context(), "", func(context.Context) (upgrade.BackupManifest, error) {
		return upgrade.BackupManifest{}, failure
	})
	require.ErrorIs(t, err, failure)
	require.NotContains(t, err.Error(), "did not finish", "a failure is no backup that ran out of time")

	// The failed run is over, so the next create starts a new one.
	made, err := holder.backUp(t.Context(), "", func(context.Context) (upgrade.BackupManifest, error) {
		return upgrade.BackupManifest{ID: "next"}, nil
	})
	require.NoError(t, err)
	require.Equal(t, "next", made.ID)
}

// TestABackupForAnotherUpdateIsRefusedWhileOneRuns asks for a backup before
// another update while one runs. Its manifest would name the wrong update, so
// the request is refused as busy rather than joined.
func TestABackupForAnotherUpdateIsRefusedWhileOneRuns(t *testing.T) {
	t.Parallel()

	holder := backupHolder(t)
	running := make(chan struct{})
	finish := make(chan struct{})
	first := make(chan error, 1)
	go func() {
		_, err := holder.backUp(t.Context(), "1.3.0", func(context.Context) (upgrade.BackupManifest, error) {
			close(running)
			<-finish

			return upgrade.BackupManifest{}, nil
		})
		first <- err
	}()
	<-running

	_, err := holder.backUp(t.Context(), "", func(context.Context) (upgrade.BackupManifest, error) {
		return upgrade.BackupManifest{}, nil
	})
	require.ErrorIs(t, err, upgrade.ErrUpgradeBusy)

	close(finish)
	require.NoError(t, <-first)
}

// TestABackupNobodyWaitsForLogsItsFailure ends the request, then fails the
// backup. No request is left to report the failure, so it is logged.
func TestABackupNobodyWaitsForLogsItsFailure(t *testing.T) {
	t.Parallel()

	var logged strings.Builder
	holder := &maintenance{
		logger: slog.New(slog.NewTextHandler(&logged, nil)), backupRuns: make(chan *backupRun, 1),
	}
	serving, stopServer := context.WithCancel(t.Context())
	defer stopServer()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		holder.runBackups(serving, backupTimeout)
	}()

	running := make(chan struct{})
	finish := make(chan struct{})
	request, endRequest := context.WithCancel(t.Context())
	abandoned := make(chan error, 1)
	go func() {
		_, err := holder.backUp(request, "", func(context.Context) (upgrade.BackupManifest, error) {
			close(running)
			<-finish

			return upgrade.BackupManifest{}, errors.New("the disk is full")
		})
		abandoned <- err
	}()
	<-running
	endRequest()
	require.ErrorIs(t, <-abandoned, context.Canceled)

	close(finish)
	require.Eventually(t, func() bool { return waitersOf(holder) == -1 }, 30*time.Second, time.Millisecond)
	stopServer()
	<-ended

	require.Contains(t, logged.String(), "level=ERROR")
	require.Contains(t, logged.String(), "the disk is full")
}

// TestABackupEndsWhenTheServerStops stops the server while a backup copies.
// The backup is stopped, the request that waits is told why, and a create after
// the stop is refused at once.
func TestABackupEndsWhenTheServerStops(t *testing.T) {
	t.Parallel()

	holder := &maintenance{logger: discard(), backupRuns: make(chan *backupRun, 1)}
	serving, stopServer := context.WithCancel(t.Context())
	serveBackups(serving, t, holder)

	running := make(chan struct{})
	waited := make(chan error, 1)
	go func() {
		_, err := holder.backUp(t.Context(), "", func(ctx context.Context) (upgrade.BackupManifest, error) {
			close(running)
			<-ctx.Done()

			return upgrade.BackupManifest{}, ctx.Err()
		})
		waited <- err
	}()
	<-running
	stopServer()

	err := <-waited
	require.ErrorIs(t, err, errBackupServerStopping)
	require.ErrorIs(t, err, context.Canceled)

	require.Eventually(t, func() bool {
		holder.backupMu.Lock()
		defer holder.backupMu.Unlock()

		return holder.backupsStopped
	}, 30*time.Second, time.Millisecond)
	_, err = holder.backUp(t.Context(), "", func(context.Context) (upgrade.BackupManifest, error) {
		return upgrade.BackupManifest{}, nil
	})
	require.ErrorIs(t, err, errBackupServerStopping)
}

// TestABackupOverItsLimitIsStoppedWithAReason gives a backup less time than it
// takes. It is stopped, and the request that waits is told why.
func TestABackupOverItsLimitIsStoppedWithAReason(t *testing.T) {
	t.Parallel()

	holder := &maintenance{logger: discard(), backupRuns: make(chan *backupRun, 1)}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		holder.runBackups(t.Context(), 10*time.Millisecond)
	}()
	t.Cleanup(func() { <-ended })

	_, err := holder.backUp(t.Context(), "", func(ctx context.Context) (upgrade.BackupManifest, error) {
		<-ctx.Done()

		return upgrade.BackupManifest{}, ctx.Err()
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Contains(t, err.Error(), "the backup did not finish in 10ms and was stopped")
}
