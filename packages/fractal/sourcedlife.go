package main

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/driverwire"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
)

// change handles one event of the shadow.
func (s *source) change(ctx context.Context, live *sourceLive, event shadow.Event) {
	key := string(event.Key.Node)

	if session := s.session(key); session != nil {
		session.changed(event.Key)
	}

	switch {
	case event.Removed && event.Key.Interface == deviceIface:
		s.withdraw(ctx, key, live.here(), driverwire.WithdrawGone)
	case event.Status == shadow.StatusOK && live.announces(event.Key.Node):
		s.announce(ctx, key, live.here())
	}
}

// post queues one job for run. It drops the job while run does not run, as
// nothing is announced then.
func (s *source) post(job func(context.Context)) {
	s.mu.Lock()
	if s.live == nil {
		s.mu.Unlock()

		return
	}

	s.jobs = append(s.jobs, job)
	s.mu.Unlock()

	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// takeJobs returns the queued jobs and empties the queue.
func (s *source) takeJobs() []func(context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	jobs := s.jobs
	s.jobs = nil

	return jobs
}

// openSessions returns every open session.
func (s *source) openSessions() []*sourced {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Collect(maps.Values(s.sessions))
}

// rescan announces every printer of the shadow that is not announced, and
// withdraws as gone every announced printer the shadow no longer has.
func (s *source) rescan(ctx context.Context, live *sourceLive) {
	present := make(map[string]struct{})
	store, here := live.store, live.here()

	for path := range store.Nodes() {
		if !live.announces(path) {
			continue
		}

		present[string(path)] = struct{}{}

		if status, _, ok := store.Status(shadow.Key{Node: path, Interface: deviceIface, Instance: firstInstance}); ok &&
			status == shadow.StatusOK {
			s.announce(ctx, string(path), here)
		}

		if session := s.session(string(path)); session != nil {
			session.refresh()
		}
	}

	for _, key := range s.held() {
		if _, still := present[key]; !still {
			s.withdraw(ctx, key, here, driverwire.WithdrawGone)
		}
	}
}

// held returns every key the host keeps a device of: announced, or withdrawn
// as lost.
func (s *source) held() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := slices.Collect(maps.Keys(s.announced))

	return slices.AppendSeq(out, maps.Keys(s.departed))
}

// childLost withdraws every printer under one child of this server as lost:
// the link to it is down, and the printers come back when it returns. The
// transport calls it, and run makes the calls on the host.
func (s *source) childLost(here fractal.NodePath, id fractal.NodeID) {
	s.post(func(ctx context.Context) { s.withdrawUnder(ctx, here, id, driverwire.WithdrawLost) })
}

// childRevoked withdraws every printer under one child of this server as
// gone: an operator revoked the child. A printer withdrawn as lost before is
// withdrawn as gone too.
func (s *source) childRevoked(here fractal.NodePath, id fractal.NodeID) {
	s.post(func(ctx context.Context) { s.withdrawUnder(ctx, here, id, driverwire.WithdrawGone) })
}

// withdrawUnder withdraws every printer the host keeps under one child.
func (s *source) withdrawUnder(
	ctx context.Context,
	here fractal.NodePath,
	id fractal.NodeID,
	reason driverwire.WithdrawReason,
) {
	child, err := here.Child(id)
	if err != nil {
		return
	}

	for _, key := range s.held() {
		if child.Covers(fractal.NodePath(key)) {
			s.withdraw(ctx, key, here, reason)
		}
	}
}

// announce tells the host about one printer, once. A printer the host
// refused waits announceRetry before the next try.
func (s *source) announce(ctx context.Context, key string, here fractal.NodePath) {
	if !deepEnough(here, fractal.NodePath(key)) {
		return
	}

	s.mu.Lock()
	_, done := s.announced[key]
	full := len(s.announced) >= driverwire.MaxAnnounced
	until, refused := s.refused[key]
	waits := refused && time.Now().Before(until)
	_, departed := s.departed[key]

	if !done && !full && !waits {
		s.announced[key] = struct{}{}
		delete(s.departed, key)
	}
	s.mu.Unlock()

	switch {
	case done, waits:
		return
	case full:
		s.log.WarnContext(ctx, "a printer below is not shown on this server, because it shows the most "+
			"printers below it may", "key", key, "limit", driverwire.MaxAnnounced)

		return
	}

	called, cancel := context.WithTimeout(ctx, announceBudget)
	defer cancel()

	_, err := s.host.Call(called, driverwire.MethodAnnounce, driverwire.AnnounceParams{Key: key, Here: string(here)})

	s.mu.Lock()
	if err != nil {
		// The first event of the printer after announceRetry tries again. A
		// printer the host keeps as departed stays so.
		delete(s.announced, key)
		s.refused[key] = time.Now().Add(announceRetry)

		if departed {
			s.departed[key] = struct{}{}
		}
	} else {
		delete(s.refused, key)
	}
	s.mu.Unlock()

	if err != nil {
		s.log.WarnContext(ctx, "the host did not take a printer below", "key", key, "error", err.Error(),
			"retry_in", announceRetry.String())
	}
}

// withdraw tells the host that one printer it keeps is lost or gone. A
// printer withdrawn as lost stays held, so a later gone reaches the host too.
func (s *source) withdraw(ctx context.Context, key string, here fractal.NodePath, reason driverwire.WithdrawReason) {
	s.mu.Lock()
	_, announced := s.announced[key]
	_, departed := s.departed[key]
	delete(s.announced, key)
	delete(s.departed, key)
	delete(s.refused, key)

	if reason == driverwire.WithdrawLost && (announced || departed) {
		s.departed[key] = struct{}{}
	}
	s.mu.Unlock()

	if !announced && (!departed || reason == driverwire.WithdrawLost) {
		return
	}

	called, cancel := context.WithTimeout(ctx, announceBudget)
	defer cancel()

	_, err := s.host.Call(called, driverwire.MethodWithdraw, withdrawParams(key, here, reason))
	if err != nil {
		s.log.WarnContext(ctx, "the host did not take the withdrawal of a printer below",
			"key", key, "reason", string(reason), "error", err.Error())
	}
}

// withdrawParams are the params of the withdrawal of one key. They carry here,
// so the host matches the key exactly.
func withdrawParams(key string, here fractal.NodePath, reason driverwire.WithdrawReason) driverwire.WithdrawParams {
	return driverwire.WithdrawParams{Key: key, Reason: reason, Here: string(here)}
}
