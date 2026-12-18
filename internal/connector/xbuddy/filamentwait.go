package xbuddy

import (
	"context"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// How long a verb marked settlesOnFinish waits: a filament load, unload or
// change.
//
// The printer answers ACCEPTED at once and FINISHED when the filament has
// moved. In between it heats the nozzle and then waits for a person at the
// printer, who picks the filament, confirms a spool's tag, pulls the old
// filament out and pushes the new one in. Nothing on the firmware side bounds
// that wait. A CORE One was measured holding a change for 81 minutes and then
// finishing it.
//
// The printer reports a working state for the whole of it, which is BUSY. A
// load, unload or change sent while the screen of a print is open is the
// exception: on a paused print, or after a print that ended. The firmware source
// (get_state in src/state/printer_state.cpp) reports it as PRINTING with the
// MMU on, and also while the printer asks for the filament type. Without the
// MMU it is ATTENTION otherwise, and some questions of the MMU are ATTENTION
// too. None of it was measured on a printer.
//
// So the wait has no fixed length. It ends when the printer answers, and it is
// cut short in four cases:
//
//   - the printer does not start within filamentStartDeadline
//   - the printer leaves its working state and still has not answered a
//     command deadline later
//   - the printer is still working after filamentCeiling
//   - the printer goes on to print, as printWatch reads it

// filamentStartDeadline bounds how long a filament command waits for the
// printer to start on it: to answer ACCEPTED and report a working state. A
// printer that is slow to answer is covered by the command deadline, and ten
// minutes also covers one that reports its state late.
const filamentStartDeadline = 10 * time.Minute

// filamentCeiling bounds a filament command the printer goes on working on.
// It is twelve hours so that a change sent in the evening and finished at the
// printer the next morning still settles as carried out. It is not longer,
// because a printer stuck in a working state holds its queue, the command's
// record and its idempotency key until the wait ends.
const filamentCeiling = 12 * time.Hour

// markStarted notes the ACCEPTED of a verb marked settlesOnFinish, which says
// the printer took it, and closes the host's started mark. A person's command
// that already waits in the queue is answered as refusedForFilament. Any other
// verb's ACCEPTED either answers it or is the SDK printer's preamble, and
// starts nothing.
func (s *Session) markStarted(pending *call) {
	if !wireTable[pending.verb].settlesOnFinish {
		return
	}

	pending.started.Start()
	pending.taken.Store(true)
	s.nudgeFilament()

	for _, waiting := range s.queue.waitingPersons() {
		if !waiting.own {
			refuseForFilament(waiting)
		}
	}
}

// nudgeFilament wakes awaitFilament to read the printer's state again. It
// never blocks: one waiting nudge is enough, because the reader takes the
// newest state and not the one that caused the nudge. A state it must not
// miss is given to the printWatch before the nudge.
func (s *Session) nudgeFilament() {
	select {
	case s.filamentMoved <- struct{}{}:
	default:
	}
}

// working reports whether the printer is carrying pending out: it took the
// command and reports a state the verb is not sent in. ERROR is not one, since
// a printer in ERROR finishes nothing.
func (s *Session) working(pending *call) bool {
	state := s.heardState()

	return pending.taken.Load() && state != stateUnknown && state != stateError &&
		!acceptedIn(pending.verb, state)
}

// runsFilament reports whether the printer has taken a filament command and
// not answered it. The pump holds the queue for all of that time.
func (s *Session) runsFilament() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, pending := range s.inflight {
		if pending.taken.Load() {
			return true
		}
	}

	return false
}

// refusedForFilament answers a person's command sent while the printer runs a
// filament command. The firmware refuses every command until the G-code ends
// and gives no reason, and the queue is held for as long, which may be hours.
// So the driver gives the firmware's answer at once and sends nothing. A
// background read is not answered here. Nobody waits for it, and it is sent
// when the filament command ends. Neither is a command marked asOwn.
func refusedForFilament() connectorapi.Result {
	return connectorapi.Result{FaultCode: connectorapi.CommandRefusedWithoutReason.Code().String()}
}

// filamentReason is what a listing, a transfer or a file change says when it
// was answered refusedForFilament. Their faults carry the printer's sentence
// to the person, and here the printer was not asked and sent none.
const filamentReason = "The printer is loading, unloading or changing filament. Try again when it has finished"

// whyRefused is humanReason for a refusal, and filamentReason for
// refusedForFilament, which carries no reply of the printer's.
func whyRefused(result connectorapi.Result) string {
	if refusedUnasked(result) {
		return filamentReason
	}

	return humanReason(result.Raw)
}

// refusedUnasked reports whether result is refusedForFilament, which the
// driver gives without asking the printer.
func refusedUnasked(result connectorapi.Result) bool {
	return result.Raw == nil && result.FaultCode == connectorapi.CommandRefusedWithoutReason.Code().String()
}

// refuseForFilament settles a waiting call as refusedForFilament. A call the
// pump has written is left to the printer's answer. The call stays in the
// queue, and the pump drops it when it takes it.
func refuseForFilament(waiting *call) {
	if waiting.wire.CompareAndSwap(callQueued, callAbandoned) {
		waiting.settle(outcome{result: refusedForFilament()})
	}
}

// refuseQueuedBehindFilament refuses a person's command do has just queued
// when the printer took a filament command after do checked runsFilament.
// markStarted then swept a queue that did not hold it yet. It stores taken
// before it sweeps, so one of the two sees the other.
func (s *Session) refuseQueuedBehindFilament(pending *call) {
	if !pending.background && !pending.own && s.runsFilament() {
		refuseForFilament(pending)
	}
}

type ownKey struct{}

// asOwn marks ctx as carrying a command the driver sends for itself and the
// printer must still hear, such as the stop of a transfer nobody holds. No
// person waits for it, so it waits out a filament command in the queue. It
// keeps a person's place there, which a command marked lane.Background does
// not.
func asOwn(ctx context.Context) context.Context {
	return context.WithValue(ctx, ownKey{}, true)
}

// promote makes a waiting background read a person's command, because a
// person started to wait for it. While the printer runs a filament command the
// read is answered as refusedForFilament instead, where it waits, so it takes
// no person's place for the rest of the filament command. It checks again
// once promoted: markStarted stores taken before it sweeps, so a load the
// printer takes meanwhile is seen by one of the two.
func (s *Session) promote(pending *call) {
	if s.runsFilament() {
		refuseForFilament(pending)

		return
	}

	s.queue.promote(pending)

	if s.runsFilament() {
		refuseForFilament(pending)
	}
}

// printWatch reads the states a printer reports during a filament command and
// says when one of them is a print that goes on. The command is over then,
// whatever became of its answer, and a wait that went on would hold the queue
// and refuse a person's pause or stop for as long as the print runs.
//
// PRINTING is not always that. The firmware reports a filament dialog as
// PRINTING, with the MMU on or while it asks for the filament type, for as
// long as the screen of a print is open under it. That screen stays open on a
// paused print and after a print ended, which the printer reports as PAUSED,
// FINISHED, STOPPED or, once it was set ready, READY. Only a printer that
// reported IDLE has none.
//
// So a printer that took the command in IDLE prints only when a print was
// started at it. For any other printer a PRINTING counts only after it has
// left the states the verb is sent in and reported one of them again, which
// says the dialog is closed. It is read from the firmware source and was not
// measured. A dialog that covers the load for a moment and shows the state
// under it would be read as the load's end. A print that goes on with no
// report of such a state between the dialog and it is not seen.
//
// The watch is on the session from before the command is written until
// deliver returns, and noteMachineState gives it every state in the order the
// printer reported them. The wait reads only the newest state, so on its own
// it would miss a state that another followed at once.
type printWatch struct {
	verb connectorapi.Capability
	// idle is whether the printer reported IDLE when the command was written.
	idle bool

	mu sync.Mutex
	// left and back follow a printer that leaves the states the verb is sent
	// in and reports one of them again.
	left, back bool
	// prints is set once a print went on, and stays.
	prints bool
}

// watchForPrint puts a printWatch on the session for a verb marked
// settlesOnFinish that is about to be written.
func (s *Session) watchForPrint(verb connectorapi.Capability) {
	if wireTable[verb].settlesOnFinish {
		s.printWatch.Store(&printWatch{verb: verb, idle: s.heardState() == stateIdle})
	}
}

// note takes the next state the printer reported.
func (w *printWatch) note(state connectorapi.StateName) {
	w.mu.Lock()
	defer w.mu.Unlock()

	switch {
	case state == statePrinting && (w.idle || w.back):
		w.prints = true
	case acceptedIn(w.verb, state):
		w.back = w.left
	default:
		w.left = true
	}
}

// printsOn reports whether the printer went on to print.
func (w *printWatch) printsOn() bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.prints
}

// awaitFilament is awaitAnswer for a verb marked settlesOnFinish. It waits for
// the printer's answer for as long as the printer works on the command, up to
// filamentCeiling. See the top of this file for when it stops earlier.
func (s *Session) awaitFilament(pending *call, current *link) {
	written := time.Now()
	start := s.deadlineFor(pending)
	watch := s.printWatch.Load()

	// overdue runs only while the printer is not working.
	overdue := time.NewTimer(start)
	defer overdue.Stop()

	ceiling := time.NewTimer(max(filamentCeiling, start))
	defer ceiling.Stop()

	working := false

	for {
		select {
		case <-pending.heard:
			return
		case <-s.filamentMoved:
			if watch.printsOn() {
				pending.settle(outcome{err: s.unansweredFilament(pending.verb, "when it reported PRINTING")})

				return
			}

			now := s.working(pending)

			switch {
			case now && !working:
				overdue.Stop()
			case working && !now:
				// The answer follows the state within moments. The start
				// deadline still holds for a printer that worked only briefly.
				overdue.Reset(max(start-time.Since(written), s.commandDeadline))
			}

			working = now
		case <-overdue.C:
			pending.settle(outcome{err: s.unansweredInTime(pending.verb)})

			return
		case <-ceiling.C:
			pending.settle(outcome{err: s.unansweredFilament(pending.verb, "after "+filamentCeiling.String())})

			return
		case <-current.gone:
			pending.settle(s.connectionEnded(pending))

			return
		case <-s.done:
			pending.settle(s.connectionEnded(pending))

			return
		}
	}
}

// unansweredFilament is what a filament command settles with when its wait is
// cut short while the printer may still carry it out: at filamentCeiling, or
// when the printer goes on to print. It carries the code and the cause of
// unansweredInTime, so a host records it as a timeout whose outcome is not
// known.
func (s *Session) unansweredFilament(verb connectorapi.Capability, when string) error {
	return connectorapi.CommandUnanswered.
		New("the printer had not answered " + verb.String() + " " + when).
		Wrap(ErrCommandDeadline).
		With(fault.StringParam("verb", verb.String()))
}
