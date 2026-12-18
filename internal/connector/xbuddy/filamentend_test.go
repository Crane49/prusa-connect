package xbuddy

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/internal/kernel/lane"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// The ways a filament load ends other than FINISHED. Each one answers its
// caller and frees the queue, and only the ACCEPTED before it closes the
// host's started mark.

// loading sends a load to an idle printer, waits for its frame and answers it
// ACCEPTED, and checks that only the ACCEPTED closed the host's started mark.
// It hands back the frame id and the channel the outcome arrives on.
func loading(ctx context.Context, t *testing.T, printer *hostile, frames chan []byte) (
	id uint32, answered chan outcome,
) {
	t.Helper()

	return sendingFilament(ctx, t, printer, frames, VerbLoadFilament, stateIdle)
}

// sendingFilament is loading for any verb marked settlesOnFinish, sent to a
// printer that reports the state from.
func sendingFilament(
	ctx context.Context, t *testing.T, printer *hostile, frames chan []byte, verb connectorapi.Capability, from string,
) (id uint32, answered chan outcome) {
	t.Helper()

	// The first state a session hears costs a SEND_STATE_INFO, which is
	// answered before the load goes, so the next frame is the load's.
	printer.text(t, fmt.Sprintf(`{"state":%q,"temp_nozzle":215}`, from))
	printer.text(t, fmt.Sprintf(`{"event":"STATE_CHANGED","command_id":%d,"state":%q}`, takeID(t, frames), from))

	started := lane.NewStarted()
	answered = make(chan outcome, 1)

	go func() {
		result, err := printer.session.Do(lane.WithStarted(ctx, started), connectorapi.Command{
			Verb: verb, Args: map[string]string{"filament": "PETG"},
		})
		answered <- outcome{result: result, err: err}
	}()

	id = takeID(t, frames)

	select {
	case <-started.Done():
		t.Fatal("the started mark closed before the printer took the load")
	default:
	}

	printer.event(t, "ACCEPTED", id)

	select {
	case <-started.Done():
	case <-time.After(hostileBudget):
		t.Fatal("the printer took the load and the started mark stayed open")
	}

	select {
	case got := <-answered:
		t.Fatalf("the load was answered on ACCEPTED with %+v and %v", got.result, got.err)
	case <-time.After(quietWindow):
	}

	return id, answered
}

func TestALoadThePrinterFailsAfterTakingItAnswersTheFailure(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	ctx, cancel := context.WithTimeout(t.Context(), hostileBudget)
	defer cancel()

	id, answered := loading(ctx, t, printer, frames)
	printer.event(t, "FAILED", id)

	if _, err := printer.await(t, answered); err == nil {
		t.Fatal("a load the printer reported FAILED was answered as carried out")
	}

	next := printer.start(t)
	printer.event(t, "FINISHED", takeID(t, frames))

	if _, err := printer.await(t, next); err != nil {
		t.Fatalf("the command after a failed load: %v", err)
	}
}

func TestALoadThePrinterRejectsAfterTakingItIsARefusal(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	ctx, cancel := context.WithTimeout(t.Context(), hostileBudget)
	defer cancel()

	id, answered := loading(ctx, t, printer, frames)
	printer.rejectFrame(t, id)

	result, err := printer.await(t, answered)
	if err != nil || result.OK {
		t.Fatalf("a load the printer rejected answered ok=%v err=%v, want a refusal", result.OK, err)
	}
}

// A caller that gives up on a running load is answered at once. The printer
// goes on loading and refuses everything meanwhile, so the queue stays held: a
// person's command is refused, and a background read waits for the FINISHED.
func TestACallerThatGivesUpOnALoadStillLeavesTheQueueHeld(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	ctx, cancel := context.WithCancel(t.Context())
	id, answered := loading(ctx, t, printer, frames)

	cancel()

	if _, err := printer.await(t, answered); !errors.Is(err, context.Canceled) {
		t.Fatalf("the load whose caller left returned %v, want context.Canceled", err)
	}

	refused, err := printer.await(t, printer.start(t))
	if want := connectorapi.CommandRefusedWithoutReason.Code().String(); err != nil || refused.FaultCode != want {
		t.Fatalf("a command behind the load answered %+v and %v, want the refusal %s", refused, err, want)
	}

	next := make(chan outcome, 1)

	go func() {
		reading, stop := context.WithTimeout(
			lane.WithBackground(context.WithoutCancel(t.Context()), lane.NewBackground()), hostileBudget)
		defer stop()

		result, failure := printer.session.Do(reading, connectorapi.Command{Verb: VerbBeep})
		next <- outcome{result: result, err: failure}
	}()

	expectNoFrame(t, frames, "while the printer was still loading")

	printer.event(t, "FINISHED", id)
	printer.event(t, "FINISHED", takeID(t, frames))

	if _, err = printer.await(t, next); err != nil {
		t.Fatalf("the command after the load: %v", err)
	}
}

// The stop for a transfer nobody holds is the driver's own command, and the
// printer must still hear it. So it waits behind a load, as it did before a
// person's command was refused there, and it is sent when the load ends.
func TestAStrayStopBehindALoadIsSentWhenTheLoadEnds(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	ctx, cancel := context.WithTimeout(t.Context(), hostileBudget)
	defer cancel()

	id, answered := loading(ctx, t, printer, frames)

	printer.text(t, strayBlockRequest)
	expectNoFrame(t, frames, "while the printer was still loading")

	printer.event(t, "FINISHED", id)

	if _, err := printer.await(t, answered); err != nil {
		t.Fatalf("load: %v", err)
	}

	select {
	case frame := <-frames:
		if !strings.Contains(string(frame), "STOP_TRANSFER") {
			t.Fatalf("the session sent %q after the load, want STOP_TRANSFER", frame)
		}
	case <-time.After(hostileBudget):
		t.Fatal("the stop for a stray transfer was not sent after the load")
	}
}

// expectUnanswered fails unless a filament command settled as unanswered,
// which a host records as a timeout whose outcome nobody knows.
func expectUnanswered(t *testing.T, printer *hostile, frames chan []byte, answered chan outcome, when string) {
	t.Helper()

	select {
	case got := <-answered:
		if !fault.HasCode(got.err, connectorapi.CommandUnanswered.Code()) || !errors.Is(got.err, ErrCommandDeadline) {
			t.Fatalf("the command %s returned %+v and %v, want %s", when, got.result, got.err,
				connectorapi.CommandUnanswered.Code())
		}
	case <-time.After(hostileBudget):
		t.Fatalf("the command was still waiting %s", when)
	}

	// The queue is free: a person's command is sent and not refused. The
	// printer answers whatever else the session sends meanwhile.
	next := printer.start(t)

	for {
		select {
		case got := <-next:
			if got.err != nil || !got.result.OK {
				t.Fatalf("a person's command %s answered %+v and %v", when, got.result, got.err)
			}

			return
		case frame := <-frames:
			id, err := strconv.ParseUint(string(frame[1:hostileHeader]), 16, 32)
			if err != nil {
				t.Fatalf("the driver wrote a header whose id is not eight hex digits: %q", frame[:hostileHeader])
			}

			printer.event(t, "FINISHED", uint32(id))
		case <-time.After(hostileBudget):
			t.Fatalf("a person's command %s never settled", when)
		}
	}
}

// A printer that was idle when it took a load, unload or change is printing
// only when a print was started at it, and the filament command is over then.
// The wait ends at once and does not hold the queue for the print.
func TestAPrintStartedDuringAFilamentCommandEndsItsWait(t *testing.T) {
	t.Parallel()

	for _, verb := range []connectorapi.Capability{VerbLoadFilament, VerbUnloadFilament, VerbChangeFilament} {
		t.Run(verb.String(), func(t *testing.T) {
			t.Parallel()

			printer := standHostile(t)
			frames := readFrames(t, printer.client)

			ctx, cancel := context.WithTimeout(t.Context(), hostileBudget)
			defer cancel()

			_, answered := sendingFilament(ctx, t, printer, frames, verb, stateIdle)

			printer.text(t, `{"state":"BUSY"}`)
			expectStillWaiting(t, answered, "while the printer reported BUSY")

			printer.text(t, `{"state":"PRINTING"}`)
			expectUnanswered(t, printer, frames, answered, "after the printer started to print")
		})
	}
}

// A load sent while the screen of a print is open is different: a printer
// with its MMU on reports PRINTING while it loads. That is a paused print, and
// a print that ended, which the printer may report as READY. So that report
// keeps the wait. Once the printer has reported its earlier state again the
// load is over, and a PRINTING after that is a print going on, which ends the
// wait. A PRINTING after a question of the load, with no earlier state between
// them, is still the load.
func TestALoadOverThePrintScreenWaitsUntilAPrintGoesOn(t *testing.T) {
	t.Parallel()

	for _, from := range []string{statePaused, stateFinished, stateStopped, stateReady} {
		t.Run(from, func(t *testing.T) {
			t.Parallel()

			printer := standHostile(t)
			frames := readFrames(t, printer.client)

			ctx, cancel := context.WithTimeout(t.Context(), hostileBudget)
			defer cancel()

			_, answered := sendingFilament(ctx, t, printer, frames, VerbLoadFilament, from)

			printer.text(t, `{"state":"PRINTING"}`)
			expectStillWaiting(t, answered, "while the printer loaded")

			printer.text(t, `{"state":"ATTENTION"}`)
			printer.text(t, `{"state":"PRINTING"}`)
			expectStillWaiting(t, answered, "after the load asked a question")

			printer.text(t, fmt.Sprintf(`{"state":%q}`, from))
			expectStillWaiting(t, answered, "when the printer was "+from+" again")

			printer.text(t, `{"state":"PRINTING"}`)
			expectUnanswered(t, printer, frames, answered, "after a print went on")
		})
	}
}

// The end of the load and the print after it may reach the driver in one burst,
// after a stall on the network. The driver reads every state the printer
// reported and not only the newest, so the wait still ends.
func TestAPrintReportedRightAfterTheLoadsEndStillEndsTheWait(t *testing.T) {
	t.Parallel()

	for round := range 5 {
		t.Run(strconv.Itoa(round), func(t *testing.T) {
			t.Parallel()

			printer := standHostile(t)
			frames := readFrames(t, printer.client)

			ctx, cancel := context.WithTimeout(t.Context(), hostileBudget)
			defer cancel()

			_, answered := sendingFilament(ctx, t, printer, frames, VerbLoadFilament, stateFinished)

			printer.text(t, `{"state":"ATTENTION"}`)
			expectStillWaiting(t, answered, "while the printer loaded")

			printer.text(t, `{"state":"FINISHED"}`)
			printer.text(t, `{"state":"PRINTING"}`)
			expectUnanswered(t, printer, frames, answered, "after a print followed the load at once")
		})
	}
}

// expectStillWaiting fails if a filament command settled.
func expectStillWaiting(t *testing.T, answered chan outcome, when string) {
	t.Helper()

	select {
	case got := <-answered:
		t.Fatalf("the command settled %s with %+v and %v", when, got.result, got.err)
	case <-time.After(quietWindow):
	}
}

// A connection that ends during a load cannot carry its FINISHED, and the
// printer may have loaded or not, so the load is unanswered and not waited for
// until the filament deadline.
func TestALoadWhoseConnectionEndsIsUnanswered(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	ctx, cancel := context.WithTimeout(t.Context(), hostileBudget)
	defer cancel()

	_, answered := loading(ctx, t, printer, frames)

	if err := printer.client.Close(); err != nil {
		t.Fatalf("drop the connection: %v", err)
	}

	if _, err := printer.await(t, answered); !fault.HasCode(err, connectorapi.CommandUnanswered.Code()) {
		t.Fatalf("a load whose connection ended returned %v, want %s", err, connectorapi.CommandUnanswered.Code())
	}
}

// A change is answered by the event that ends it, as a load is: FINISHED is
// carried out, and FAILED and REJECTED after ACCEPTED are not.
func TestAChangeIsAnsweredByTheEventThatEndsIt(t *testing.T) {
	t.Parallel()

	for _, end := range []string{"FINISHED", "FAILED", "REJECTED"} {
		t.Run(end, func(t *testing.T) {
			t.Parallel()

			printer := standHostile(t)
			frames := readFrames(t, printer.client)

			ctx, cancel := context.WithTimeout(t.Context(), hostileBudget)
			defer cancel()

			id, answered := sendingFilament(ctx, t, printer, frames, VerbChangeFilament, stateIdle)

			if end == "REJECTED" {
				printer.rejectFrame(t, id)
			} else {
				printer.event(t, end, id)
			}

			result, err := printer.await(t, answered)
			if carried := err == nil && result.OK; carried != (end == "FINISHED") {
				t.Errorf("a change the printer ended with %s answered ok=%v err=%v", end, result.OK, err)
			}
		})
	}
}
