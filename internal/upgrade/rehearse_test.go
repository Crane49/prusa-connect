package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"
)

// preflightedService returns a service whose transaction waits for its
// rehearsal, which runs rehearse.
func preflightedService(
	t *testing.T, rehearse func(context.Context, string) (RehearsalReport, error),
) *Service {
	t.Helper()

	binary := []byte("candidate")
	sum := sha256.Sum256(binary)
	verifier, err := NewVerifier(nil, true)
	if err != nil {
		t.Fatal(err)
	}

	service, err := NewService(ServiceOptions{
		Root: t.TempDir(), CurrentVersion: "1.0.0", Verifier: verifier,
		Metadata: func(context.Context, string) (BinaryMetadata, error) {
			return BinaryMetadata{Version: "1.1.0", GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}, nil
		},
		Rehearse: rehearse,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err = service.Stage(t.Context(), StageRequest{
		Name: "core", Version: "1.1.0", Binary: bytes.NewReader(binary),
		Sums: []byte(hex.EncodeToString(sum[:]) + "  core\n"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Verify(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Preflight(t.Context(), PreflightRequest{}); err != nil {
		t.Fatal(err)
	}

	return service
}

type rehearsed struct {
	journal Journal
	err     error
}

// TestServiceIsReadWhileARehearsalRuns holds a rehearsal open. The Updates
// page reads the transaction meanwhile, and a second rehearsal is refused.
func TestServiceIsReadWhileARehearsalRuns(t *testing.T) {
	t.Parallel()

	running := make(chan struct{})
	finish := make(chan struct{})
	service := preflightedService(t, func(context.Context, string) (RehearsalReport, error) {
		close(running)
		<-finish

		return RehearsalReport{}, nil
	})

	done := make(chan rehearsed, 1)
	go func() {
		journal, err := service.Rehearse(t.Context())
		done <- rehearsed{journal, err}
	}()
	<-running

	status, err := service.Status()
	if err != nil || status.State != StatePreflighted {
		t.Fatalf("status during a rehearsal is %s, %v", status.State, err)
	}
	if _, err = service.Rehearse(t.Context()); !errors.Is(err, ErrUpgradeBusy) {
		t.Fatalf("a second rehearsal answered %v, want ErrUpgradeBusy", err)
	}

	close(finish)
	if first := <-done; first.err != nil || first.journal.State != StateRehearsed {
		t.Fatalf("the rehearsal ended %s, %v", first.journal.State, first.err)
	}
}

// TestCancelStopsARunningRehearsal cancels the transaction while its
// rehearsal runs. The rehearsal is stopped and the transaction is gone.
func TestCancelStopsARunningRehearsal(t *testing.T) {
	t.Parallel()

	running := make(chan struct{})
	service := preflightedService(t, func(ctx context.Context, _ string) (RehearsalReport, error) {
		close(running)
		<-ctx.Done()

		return RehearsalReport{}, ctx.Err()
	})

	done := make(chan rehearsed, 1)
	go func() {
		journal, err := service.Rehearse(t.Context())
		done <- rehearsed{journal, err}
	}()
	<-running

	cancelled, err := service.Cancel()
	if !cancelled || err != nil {
		t.Fatalf("cancel during a rehearsal: cancelled %v, error %v", cancelled, err)
	}
	if stopped := <-done; !errors.Is(stopped.err, context.Canceled) {
		t.Fatalf("the cancelled rehearsal ended with %v", stopped.err)
	}
	if _, err = service.Status(); !errors.Is(err, ErrNoJournal) {
		t.Fatalf("status after the cancel is %v, want ErrNoJournal", err)
	}
}

// TestCancelLeavesNoTransactionBesideARetriedRehearsal cancels while a caller
// starts the rehearsal again as soon as it stops. A rehearsal that began after
// the cancel had stopped the first must not write the transaction back.
func TestCancelLeavesNoTransactionBesideARetriedRehearsal(t *testing.T) {
	t.Parallel()

	for range 20 {
		running := make(chan struct{})
		var first sync.Once
		service := preflightedService(t, func(ctx context.Context, _ string) (RehearsalReport, error) {
			stopped := false
			first.Do(func() {
				close(running)
				<-ctx.Done()
				stopped = true
			})
			if stopped {
				return RehearsalReport{}, ctx.Err()
			}
			// A later rehearsal is still running when the cancel takes the lock.
			time.Sleep(time.Millisecond)

			return RehearsalReport{}, ctx.Err()
		})

		var retried sync.WaitGroup
		for range 4 {
			retried.Go(func() {
				for {
					_, err := service.Rehearse(t.Context())
					if !errors.Is(err, context.Canceled) && !errors.Is(err, ErrUpgradeBusy) {
						return
					}
				}
			})
		}
		<-running

		if cancelled, err := service.Cancel(); !cancelled || err != nil {
			t.Fatalf("cancel during a rehearsal: cancelled %v, error %v", cancelled, err)
		}
		retried.Wait()
		if _, err := service.Status(); !errors.Is(err, ErrNoJournal) {
			t.Fatalf("status after the cancel is %v, want ErrNoJournal", err)
		}
	}
}
