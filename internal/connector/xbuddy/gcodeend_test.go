package xbuddy

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// A caller who asks for the end of a G-code command is answered by the event
// that ends it, and not by ACCEPTED.
func TestACallerWhoWaitsForTheEndIsAnsweredByFinished(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	home := printer.offerUntilEnd(t, connectorapi.Command{Verb: VerbHome}, hostileBudget)
	homeID := takeID(t, frames)
	printer.event(t, "ACCEPTED", homeID)
	printer.event(t, "FINISHED", homeID)

	result, err := printer.await(t, home)
	if err != nil || !result.OK || result.Running {
		t.Fatalf("home settled with %+v and %v, want the printer's FINISHED", result, err)
	}

	if !strings.Contains(string(result.Raw), "FINISHED") {
		t.Errorf("the answer carries %s, and it is the event that ended the command", result.Raw)
	}
}

// A FAILED after ACCEPTED reaches the caller who waits for the end as the
// failure Do gives, which an answer at ACCEPTED would have hidden.
func TestACallerWhoWaitsForTheEndHearsAFailure(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	home := printer.offerUntilEnd(t, connectorapi.Command{Verb: VerbHome}, hostileBudget)
	homeID := takeID(t, frames)
	printer.event(t, "ACCEPTED", homeID)
	printer.text(t, fmt.Sprintf(`{"event":"FAILED","command_id":%d,"reason":"homing failed"}`, homeID))

	_, err := printer.await(t, home)
	if !fault.HasCode(err, connectorapi.CommandFailed.Code()) {
		t.Fatalf("home settled with %v, want %s", err, connectorapi.CommandFailed.Code())
	}

	if !strings.Contains(err.Error(), "could not carry it out") {
		t.Errorf("the failure reads %q", err.Error())
	}
}

// A wait that runs out before the printer reports the end answers the
// acceptance with Running, and the command is not sent again.
func TestAWaitThatRunsOutAnswersRunning(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	home := printer.offerUntilEnd(t, connectorapi.Command{Verb: VerbHome}, time.Millisecond)
	homeID := takeID(t, frames)
	printer.event(t, "ACCEPTED", homeID)

	result, err := printer.await(t, home)
	if err != nil || !result.OK || !result.Running {
		t.Fatalf("home settled with %+v and %v, want an accepted answer that is still running", result, err)
	}

	// The queue is still held for the command the printer is running.
	beep := printer.start(t)
	expectNoFrame(t, frames, "while the printer was still homing")

	printer.event(t, "FINISHED", homeID)
	printer.event(t, "FINISHED", takeID(t, frames))

	if _, err = printer.await(t, beep); err != nil {
		t.Fatalf("the beep after home failed: %v", err)
	}
}

// A connection that ends while the command runs ends the hold, and the caller
// is told the command may still be running rather than that it failed.
func TestAConnectionThatEndsWhileTheCommandRunsAnswersRunning(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	home := printer.offerUntilEnd(t, connectorapi.Command{Verb: VerbHome}, hostileBudget)
	homeID := takeID(t, frames)
	printer.event(t, "ACCEPTED", homeID)

	if err := printer.client.Close(); err != nil {
		t.Fatalf("close the printer's end: %v", err)
	}

	result, err := printer.await(t, home)
	if err != nil || !result.OK || !result.Running {
		t.Fatalf("home settled with %+v and %v, want an accepted answer that is still running", result, err)
	}
}

// A refusal is answered as Do answers it: nothing ran, so there is no end to
// wait for.
func TestACallerWhoWaitsForTheEndHearsARefusal(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	home := printer.offerUntilEnd(t, connectorapi.Command{Verb: VerbHome}, hostileBudget)
	printer.event(t, "REJECTED", takeID(t, frames))

	result, err := printer.await(t, home)
	if err != nil || result.OK || result.Running {
		t.Fatalf("home settled with %+v and %v, want a refusal", result, err)
	}
}

// A JSON command is answered by the event that ends it, so waiting for its end
// is the answer Do gives.
func TestAJSONCommandIsAnsweredAtItsEndEitherWay(t *testing.T) {
	t.Parallel()

	printer := standHostile(t)
	frames := readFrames(t, printer.client)

	pause := printer.offerUntilEnd(t, connectorapi.Command{Verb: VerbPausePrint}, hostileBudget)
	pauseID := takeID(t, frames)
	printer.event(t, "ACCEPTED", pauseID)
	printer.event(t, "FINISHED", pauseID)

	result, err := printer.await(t, pause)
	if err != nil || !result.OK || result.Running {
		t.Fatalf("pause settled with %+v and %v, want the printer's FINISHED", result, err)
	}
}

// offerUntilEnd sends one command through DoUntilEnd and hands back the
// channel its outcome arrives on.
func (h *hostile) offerUntilEnd(t *testing.T, cmd connectorapi.Command, wait time.Duration) chan outcome {
	t.Helper()

	answered := make(chan outcome, 1)

	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), hostileBudget)
		defer cancel()

		result, err := h.session.DoUntilEnd(ctx, cmd, wait)
		answered <- outcome{result: result, err: err}
	}()

	return answered
}
