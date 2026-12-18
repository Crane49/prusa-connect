package upgrade

import (
	"context"
	"errors"
	"fmt"
)

// ErrRehearsalStopped reports a migration rehearsal that a cancel or the end
// of the server stopped. The candidate failed nothing, and the transaction is
// where the rehearsal found it.
var ErrRehearsalStopped = errors.New("upgrade: the migration rehearsal was stopped")

// runningRehearsal is how a cancel stops a rehearsal and waits for it to end.
type runningRehearsal struct {
	stop context.CancelFunc
	done chan struct{}
}

// Rehearse runs the migration rehearsal of the preflighted transaction. A
// candidate may take minutes, so the lock is held to start and to record the
// outcome and released between the two.
func (s *Service) Rehearse(ctx context.Context) (Journal, error) {
	runCtx, running, journal, err := s.startRehearsal(ctx)
	if err != nil {
		return Journal{}, err
	}
	defer running.stop()

	started := s.options.Now()
	report, err := s.options.Rehearse(runCtx, journal.StagedBinary)

	s.mu.Lock()
	defer s.mu.Unlock()
	defer close(running.done)

	s.rehearsal = nil

	if err != nil {
		return s.failBeforeSwap(runCtx, journal, fmt.Errorf("upgrade: migration rehearsal: %w", err))
	}
	if report.CheckedAt.IsZero() {
		report.CheckedAt = s.options.Now().UTC()
	}
	if report.DurationMS == 0 {
		report.DurationMS = max(1, s.options.Now().Sub(started).Milliseconds())
	}

	return s.store.Transition(journal, StateRehearsed, s.options.Now(), func(next *Journal) {
		next.Rehearsal = &report
	})
}

// startRehearsal marks the preflighted transaction as being rehearsed, so a
// second rehearsal is refused and a cancel knows what to stop.
func (s *Service) startRehearsal(ctx context.Context) (context.Context, *runningRehearsal, Journal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	journal, err := s.store.Load()
	if err != nil {
		return nil, nil, Journal{}, err
	}
	if journal.State != StatePreflighted {
		return nil, nil, Journal{}, fmt.Errorf("%w: rehearsal needs preflighted, found %s", ErrJournal, journal.State)
	}
	if s.options.Rehearse == nil {
		return nil, nil, Journal{}, errors.New("upgrade: no migration rehearsal is configured")
	}
	if s.rehearsal != nil {
		return nil, nil, Journal{}, fmt.Errorf("%w: transaction %s is being rehearsed", ErrUpgradeBusy, journal.ID)
	}

	runCtx, stop := context.WithCancel(ctx)
	s.rehearsal = &runningRehearsal{stop: stop, done: make(chan struct{})}

	return runCtx, s.rehearsal, journal, nil
}
