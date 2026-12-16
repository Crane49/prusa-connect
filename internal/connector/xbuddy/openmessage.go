package xbuddy

import (
	"context"
	"log/slog"
	"time"
)

// awaitOpenMessage settles a command whose deadline ran out. A printer that is
// still sending a message has not gone silent, and on Buddy firmware that message
// is the answer to a data or query command, so such a command is kept until the
// message has been dispatched. The wait happens once and the deadline is not
// restarted: when the message ends and did not answer the command, the command
// ends as unanswered. A connection or session that ends first settles it as
// that.
//
// Only a command that ends with its result (ending is pending.settled) is kept.
// For one that ends on the printer's first word (a G-code command or a verb
// marked answersLate) a caller that gives up does not release the pump, so a
// printer that trickles one message would hold the queue for as long as it
// likes. Those commands settle at the deadline. A query is bounded by its
// caller, whose giving up ends the wait.
func (s *Session) awaitOpenMessage(pending *call, current *link, ending <-chan struct{}, started time.Time) {
	open, ended := current.openMessage()
	if !open || ending != pending.settled {
		pending.settle(outcome{err: s.unansweredInTime(pending.verb)})

		return
	}

	select {
	case <-ending:
		select {
		case <-pending.heard:
			s.logInfo(context.Background(), "the printer answered a command after its deadline, "+
				"while the answer was still arriving",
				slog.String("verb", pending.verb.String()),
				slog.Duration("took", time.Since(started)))
		default:
			s.logDebug(context.Background(), "the caller stopped waiting for a command while its answer "+
				"was still arriving",
				slog.String("verb", pending.verb.String()),
				slog.Duration("took", time.Since(started)))
		}
	case <-ended:
		select {
		case <-current.gone:
			pending.settle(s.connectionEnded(pending))
		default:
			pending.settle(outcome{err: s.unansweredInTime(pending.verb)})
		}
	case <-current.gone:
		pending.settle(s.connectionEnded(pending))
	case <-s.done:
		pending.settle(s.connectionEnded(pending))
	}
}
