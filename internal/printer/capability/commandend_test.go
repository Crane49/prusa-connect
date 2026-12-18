package capability_test

import (
	"context"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// endingDriver is a spy that can also answer a command at its end, and records
// the wait it was given.
type endingDriver struct {
	*spyDriver

	waited []time.Duration
}

func (e *endingDriver) DoUntilEnd(
	_ context.Context, cmd connectorapi.Command, wait time.Duration,
) (connectorapi.Result, error) {
	e.calls = append(e.calls, cmd)
	e.waited = append(e.waited, wait)

	return connectorapi.Result{OK: true}, nil
}

// A driver that cannot say when a command ends is refused before it is
// reached, so a caller who asked for the end learns it with nothing sent.
func TestACallerWhoWaitsForTheEndIsRefusedADriverThatCannotSay(t *testing.T) {
	t.Parallel()

	spy := newSpy()

	_, err := hostSession(spy).DoUntilEnd(t.Context(), connectorapi.Command{Verb: verbPrint}, time.Second)
	if !fault.HasCode(err, connectorapi.CommandEndNotReported.Code()) {
		t.Fatalf("err = %v, want %v", err, connectorapi.CommandEndNotReported.Code())
	}

	if len(spy.calls) != 0 {
		t.Errorf("the driver was called with %+v despite the refusal", spy.calls)
	}
}

// A driver that can say is reached through DoUntilEnd with the caller's wait,
// and only once the command passed the same validation Do holds it to.
func TestACallerWhoWaitsForTheEndReachesADriverThatCanSay(t *testing.T) {
	t.Parallel()

	ending := &endingDriver{spyDriver: newSpy()}
	session := hostSession(ending.spyDriver)

	caps, epoch := session.Capabilities()
	session = wrapAs(ending, caps, epoch)

	if _, err := session.DoUntilEnd(t.Context(), connectorapi.Command{Verb: verbHome}, time.Second); !fault.HasCode(
		err, connectorapi.CapabilityNotSupported.Code()) {
		t.Fatalf("a verb outside the set was not refused: %v", err)
	}

	result, err := session.DoUntilEnd(t.Context(), connectorapi.Command{Verb: verbPrint}, 3*time.Second)
	if err != nil || !result.OK {
		t.Fatalf("the command settled with %+v and %v", result, err)
	}

	if len(ending.waited) != 1 || ending.waited[0] != 3*time.Second {
		t.Errorf("the driver was asked to wait %v, want one wait of 3s", ending.waited)
	}
}

// wrapAs wraps a driver session over a set already resolved.
func wrapAs(inner connectorapi.Session, caps connectorapi.Set, epoch uint64) *capability.Session {
	return capability.Wrap(inner, capability.Resolution{Capabilities: caps, Epoch: epoch, Digest: caps.Digest()})
}
