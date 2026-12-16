package xbuddy

import (
	"context"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// The host waits for the end of a G-code command through
// connectorapi.AwaitsCommandEnd.
var _ connectorapi.AwaitsCommandEnd = (*Session)(nil)

// Do sends one command and answers when the printer accepts it. See do.
func (s *Session) Do(ctx context.Context, cmd connectorapi.Command) (connectorapi.Result, error) {
	return s.do(ctx, cmd, nil)
}

// DoUntilEnd is Do, answered when the printer reports that a G-code command
// ended rather than when it accepted it (connectorapi.AwaitsCommandEnd).
//
// The firmware answers a G frame with ACCEPTED and sends FINISHED or FAILED
// when every line of it has run. Do answers at ACCEPTED, and this waits for
// the event after it, for at most wait. Every other verb is answered by the
// event that ends it already, so this answers it as Do does.
//
// The wait is also bounded by the command deadline, because the pump stops
// holding the queue for a command at that deadline and nothing then watches
// for its end. A wait that runs out either way is an accepted Result with
// Running set.
func (s *Session) DoUntilEnd(
	ctx context.Context, cmd connectorapi.Command, wait time.Duration,
) (connectorapi.Result, error) {
	return s.do(ctx, cmd, &wait)
}

// awaitEnd waits for the end of a G-code command the printer accepted, and
// answers the outcome the event that ended it carries. A nil wait is Do's
// caller, who is answered at acceptance.
//
// A command that has no hold was answered by its end already: a JSON command,
// a refusal, or a G-code command whose caller had its answer from an event
// other than ACCEPTED. A wait that runs out before the end, or a hold the pump
// gave up on, answers the acceptance with Running set, because the printer may
// still be carrying the command out and sending it again would run it twice.
func (s *Session) awaitEnd(
	ctx context.Context, pending *call, accepted outcome, wait *time.Duration,
) outcome {
	held := pending.run
	if wait == nil || held == nil || accepted.err != nil || !accepted.result.OK {
		return accepted
	}

	limit := time.NewTimer(max(*wait, 0))
	defer limit.Stop()

	select {
	case <-held.over:
		return held.end
	case <-held.released:
	case <-limit.C:
	case <-ctx.Done():
	case <-s.done:
	}

	// An end and a release can both be ready, and select picks at random. The
	// end is the answer whenever it arrived.
	select {
	case <-held.over:
		return held.end
	default:
	}

	still := accepted
	still.result.Running = true

	return still
}
