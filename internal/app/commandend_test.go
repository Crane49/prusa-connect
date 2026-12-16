package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/config"
	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/internal/printer/profile"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// endingSession is a talking session that can also answer a command at its
// end. It records the wait each call was given and answers what the case set.
type endingSession struct {
	talkingSession

	mu     sync.Mutex
	waits  []time.Duration
	viaDo  int
	ending connectorapi.Result
}

func (s *endingSession) Do(ctx context.Context, cmd connectorapi.Command) (connectorapi.Result, error) {
	s.mu.Lock()
	s.viaDo++
	s.mu.Unlock()

	return s.talkingSession.Do(ctx, cmd)
}

func (s *endingSession) DoUntilEnd(
	_ context.Context, _ connectorapi.Command, wait time.Duration,
) (connectorapi.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.waits = append(s.waits, wait)

	return s.ending, nil
}

func (s *endingSession) seen() ([]time.Duration, int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]time.Duration(nil), s.waits...), s.viaDo
}

// arriveEnding puts one printer whose driver can answer a command at its end
// in the plane.
func arriveEnding(t *testing.T, plane *devices, serial string, ending connectorapi.Result) (string, *endingSession) {
	t.Helper()

	host := plane.Arrivals("test", talkingBaseline(),
		capability.NewResolver(profile.Registry{}, discard()), "")

	session := &endingSession{
		identity: connectorapi.Identity{Vendor: "Prusa", Model: "MK4", Serial: serial},
		patches:  make(chan connectorapi.StatePatch),
		answer:   connectorapi.Result{OK: true},
		ending:   ending,
	}

	_, err := host.Admit(context.WithoutCancel(t.Context()), session.identity)
	require.NoError(t, err)
	require.NoError(t, host.Arrived(context.WithoutCancel(t.Context()), session))

	t.Cleanup(func() { close(session.patches) })

	return plane.idOf(session.identity), session
}

// A caller who asks for the end is sent through DoUntilEnd, the answer that
// the command is still running reaches it, and a caller who does not ask is
// sent through Do as before.
func TestACommandAskedToWaitForItsEndReachesTheDriversWait(t *testing.T) {
	t.Parallel()

	plane := newPlane(t)
	id, session := arriveEnding(t, plane, "SIM-ENDING", connectorapi.Result{OK: true, Running: true})
	principal := "user:" + config.DefaultPrincipal

	result, err := plane.Command(t.Context(), principal, id,
		httpapi.PrinterCommand{Verb: nozzleVerb, AwaitEndMS: 5000})
	require.NoError(t, err)
	require.True(t, result.OK)
	require.True(t, result.Running, "the driver's answer that the command still runs was lost")

	_, err = plane.Command(t.Context(), principal, id, httpapi.PrinterCommand{Verb: nozzleVerb})
	require.NoError(t, err)

	waits, viaDo := session.seen()
	require.Equal(t, []time.Duration{5 * time.Second}, waits)
	require.Equal(t, 1, viaDo, "a command that did not ask for its end was not sent through Do")
}

// The wait is cut to what the caller's deadline leaves, so the answer that the
// command still runs reaches the caller before its deadline does.
func TestTheWaitForACommandsEndLeavesRoomInTheCallersDeadline(t *testing.T) {
	t.Parallel()

	plane := newPlane(t)
	id, session := arriveEnding(t, plane, "SIM-ENDING-DEADLINE", connectorapi.Result{OK: true, Running: true})

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	_, err := plane.Command(ctx, "user:"+config.DefaultPrincipal, id,
		httpapi.PrinterCommand{Verb: nozzleVerb, AwaitEndMS: 60_000})
	require.NoError(t, err)

	waits, _ := session.seen()
	require.Len(t, waits, 1)
	require.LessOrEqual(t, waits[0], 3*time.Second-awaitEndMargin)
	require.Positive(t, waits[0])
}

// A driver that cannot say when a command ends is refused with its own code,
// and nothing reaches it.
func TestACommandAskedToWaitForItsEndIsRefusedADriverThatCannotSay(t *testing.T) {
	t.Parallel()

	plane := newPlane(t)
	id := arriveTalking(t, plane, "SIM-SILENT", connectorapi.Result{OK: true})

	_, err := plane.Command(t.Context(), "user:"+config.DefaultPrincipal, id,
		httpapi.PrinterCommand{Verb: nozzleVerb, AwaitEndMS: 5000})
	require.True(t, fault.HasCode(err, connectorapi.CommandEndNotReported.Code()), "got %v", err)
}

// A module's command until its end is held to the same ceiling as any other
// command, carries its wait to the driver and brings Running back.
func TestAModulesCommandUntilItsEndCarriesTheWait(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	id, session := arriveEnding(t, plane, "SIM-MODULE-ENDING", connectorapi.Result{OK: true, Running: true})

	require.NoError(t, graph.Write(t.Context(), tuple(t, authz.TypeDevice, id, authz.RelOperator, ceilingPrincipal)))

	params := deviceapi.CommandUntilEndParams{
		ID: id, Verb: nozzleVerb,
		WaitMS: 2500,
	}

	fleet, _ := moduleUnder(t, graph, plane, authz.ActionObserve, authz.ActionOperate)

	result, err := fleet.CommandUntilEnd(t.Context(), params)
	require.NoError(t, err)
	require.True(t, result.OK)
	require.True(t, result.Running)

	waits, _ := session.seen()
	require.Equal(t, []time.Duration{2500 * time.Millisecond}, waits)

	observing, _ := moduleUnder(t, graph, plane, authz.ActionObserve)

	_, err = observing.CommandUntilEnd(t.Context(), params)
	require.ErrorIs(t, err, deviceapi.ErrDenied)
}

// A driver that cannot say when a command ends reaches a module as
// ErrEndNotReported, and a failure the printer reported as ErrCommandFailed.
func TestTheCommandEndRefusalsReachAModuleAsTheirSentinels(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, moduleRefusal(connectorapi.CommandEndNotReported.New("no")), deviceapi.ErrEndNotReported)
	require.ErrorIs(t, moduleRefusal(connectorapi.CommandFailed.New("no")), deviceapi.ErrCommandFailed)
	require.ErrorIs(t, moduleRefusal(connectorapi.CommandFailedWithoutReason.New("no")), deviceapi.ErrCommandFailed)
}
