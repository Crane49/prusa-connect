package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// waitingModule is a module that may print and send on the stick printer.
func waitingModule(t *testing.T, rig stickRig) moduleFleet {
	t.Helper()

	require.NoError(t, rig.plane.graph.Write(t.Context(),
		tuple(t, authz.TypeDevice, rig.id, authz.RelOperator, printingModule)))
	require.NoError(t, rig.plane.graph.Write(t.Context(),
		tuple(t, authz.TypeResourceKind, "storage", authz.RelViewer, printingModule)))

	return modulePrinting(t, rig.plane.graph, rig.plane,
		authz.ActionObserve, authz.ActionOperate, authz.ActionReadStorage)
}

// waiting is a print of the stored part onto a free name that waits for the
// printer for the given time.
func waiting(rig stickRig, within time.Duration) deviceapi.PrintParams {
	return deviceapi.PrintParams{
		ID: rig.id, Storage: "bench", Source: "part.gcode", Path: "usb/new.gcode",
		AcceptWithinMS: within.Milliseconds(),
	}
}

// moduleAnswer is what one call to the module wire came back with.
type moduleAnswer struct {
	started deviceapi.Started
	err     error
}

// asks makes the call on a goroutine and returns the channel its answer comes on.
func asks(call func() (deviceapi.Started, error)) <-chan moduleAnswer {
	out := make(chan moduleAnswer, 1)

	go func() {
		started, err := call()
		out <- moduleAnswer{started: started, err: err}
	}()

	return out
}

// awaitsNothing fails when the call answered before the test let it.
func awaitsNothing(t *testing.T, answered <-chan moduleAnswer, limit time.Duration) {
	t.Helper()

	select {
	case got := <-answered:
		t.Fatalf("the call answered %+v and %v before the printer took the file", got.started, got.err)
	case <-time.After(limit):
	}
}

// settledOnce waits for the one transfer of a test to settle.
func settledOnce(t *testing.T, bus *busReader) event.TransferSettled {
	t.Helper()

	seen := bus.timeline(t)
	require.Len(t, seen.settled, 1)

	return seen.settled[0]
}

// A module that waits is answered when the printer reports that it took the
// transfer, with the id and the path, while the file is still moving and
// before any print starts.
func TestAWaitingModuleIsAnsweredWhenThePrinterTakesTheFile(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	fleet := waitingModule(t, rig)
	hold := make(chan struct{})

	rig.session.configure(func(s *stickSession) { s.hold, s.reports = hold, true })

	answered := asks(func() (deviceapi.Started, error) {
		return fleet.Print(t.Context(), waiting(rig, 20*time.Second))
	})

	select {
	case got := <-answered:
		require.NoError(t, got.err)
		require.NotEmpty(t, got.started.TransferID)
		require.Equal(t, "usb/new.gcode", got.started.Path)
	case <-time.After(5 * time.Second):
		t.Fatal("the module was not answered when the printer took the file")
	}

	require.Empty(t, rig.session.given(), "a print started before the file arrived")

	close(hold)
	require.Eventually(t, func() bool { return len(rig.session.given()) == 1 }, 5*time.Second, 10*time.Millisecond,
		"the print never started")
}

// A module that waits is told the number the printer took, which is the file
// that prints.
func TestAWaitingModuleGetsTheNumberThePrinterTook(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	fleet := waitingModule(t, rig)

	rig.session.configure(func(s *stickSession) { s.mute = true })

	params := waiting(rig, 20*time.Second)
	params.Path, params.KeepBoth = "usb/part.gcode", true

	started, err := fleet.Print(t.Context(), params)
	require.NoError(t, err)
	require.Equal(t, "usb/part[1].gcode", started.Path)

	require.Eventually(t, func() bool { return len(rig.session.given()) == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, "usb/part[1].gcode", rig.session.given()[0].Args[httpapi.StartPrintPathArgument])
}

// The printer's refusal of the file reaches a module that waits as a refusal
// of the print, and a name it holds is a taken name.
func TestAWaitingModuleIsToldTheRefusal(t *testing.T) {
	rig := newStickRig(t)
	fleet := waitingModule(t, rig)

	t.Run("no room", func(t *testing.T) {
		rig.session.configure(func(s *stickSession) { s.room = 10 })

		_, err := fleet.Print(t.Context(), waiting(rig, 20*time.Second))
		require.ErrorIs(t, err, deviceapi.ErrPrintRefused)

		rig.session.configure(func(s *stickSession) { s.room = 0 })
	})

	t.Run("a held name", func(t *testing.T) {
		params := waiting(rig, 20*time.Second)
		params.Path = "usb/part.gcode"

		_, err := fleet.Print(t.Context(), params)
		require.ErrorIs(t, err, deviceapi.ErrNameTaken)
	})
}

// A printer that has not answered by the bound is not given the file: the
// module is told it is busy, the record settles cancelled and no print starts
// when the printer wakes up. A driver that ignores its cancelled context does
// not hold the module past the bound.
func TestAWaitingModuleIsBusyAtTheBound(t *testing.T) {
	t.Parallel()

	for _, send := range []bool{false, true} {
		for _, deaf := range []bool{false, true} {
			name := map[bool]string{false: "print", true: "send"}[send] + map[bool]string{
				false: " by a driver that watches its context", true: " by a driver that does not",
			}[deaf]

			t.Run(name, func(t *testing.T) {
				t.Parallel()

				rig := newStickRig(t)
				bus := readBus(t, rig.plane.hub)
				fleet := waitingModule(t, rig)
				hold := make(chan struct{})

				rig.session.configure(func(s *stickSession) { s.hold, s.deaf = hold, deaf })

				params := waiting(rig, 50*time.Millisecond)
				begun := time.Now()

				var err error
				if send {
					_, err = fleet.Send(t.Context(), deviceapi.SendParams(params))
				} else {
					_, err = fleet.Print(t.Context(), params)
				}

				require.ErrorIs(t, err, deviceapi.ErrBusy)
				require.Less(t, time.Since(begun), time.Second, "the call outlived its bound")

				close(hold)

				require.Equal(t, event.TransferCancelled, settledOnce(t, bus).State)
				require.Empty(t, rig.session.given(), "a print started after the bound")
				require.Empty(t, rig.session.sends(), "a file landed after the bound")

				_, err = rig.plane.Send(t.Context(), rig.owner, rig.id,
					httpapi.DeviceUpload{Storage: "bench", Source: "part.gcode", Path: "usb/next.gcode"})
				require.NoError(t, err, "the printer was left busy")
			})
		}
	}
}

// A printer whose connection went away before it answered has been told to
// stop the transfer, so a module that waits is told it is busy at once and
// nothing prints.
func TestAnUnansweredOfferIsBusyForAWaitingModule(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	bus := readBus(t, rig.plane.hub)
	fleet := waitingModule(t, rig)

	rig.session.configure(func(s *stickSession) { s.lost = true })

	_, err := fleet.Print(t.Context(), waiting(rig, 20*time.Second))
	require.ErrorIs(t, err, deviceapi.ErrBusy)

	require.Equal(t, event.TransferCancelled, settledOnce(t, bus).State)
	require.Empty(t, rig.session.given())
}

// A module whose connection ends before the printer accepted the file leaves
// nothing behind: the transfer is stopped the way the bound stops it. The wire
// carries no cancellation of one call, so this is what the core does when the
// connection's context ends.
func TestAWaitingModuleThatIsGoneBeforeTheAcceptanceStopsTheTransfer(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	bus := readBus(t, rig.plane.hub)
	fleet := waitingModule(t, rig)
	hold := make(chan struct{})

	rig.session.configure(func(s *stickSession) { s.hold = hold })

	connection, drop := context.WithCancel(t.Context())
	answered := asks(func() (deviceapi.Started, error) {
		return fleet.Print(connection, waiting(rig, 20*time.Second))
	})

	awaitRegistered(t, rig)
	drop()

	select {
	case got := <-answered:
		require.Error(t, got.err)
	case <-time.After(5 * time.Second):
		t.Fatal("the call outlived its connection")
	}

	close(hold)

	require.Equal(t, event.TransferCancelled, settledOnce(t, bus).State)
	require.Empty(t, rig.session.given(), "a print started for a module that was gone")
}

// The acceptance and the bound arrive at the same moment in every round. Each
// round is decided one way: the caller is told the transfer started and the
// transfer goes on, or the caller is told nothing answered and the transfer
// is cancelled. Never both.
func TestAnAcceptanceAndTheBoundNeverBothWin(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	owner := rig.owner

	for round := range 200 {
		var accepted, unanswered atomic.Bool

		bound := 3 * time.Millisecond
		after := time.Millisecond + time.Duration(round%7)*500*time.Microsecond

		rig.session.configure(func(s *stickSession) { s.reports, s.reportAfter = true, after })

		upload := httpapi.DeviceUpload{
			Storage: "bench", Source: "part.gcode", Path: "usb/round" + string(rune('a'+round%26)) +
				string(rune('a'+round/26)) + ".gcode",
		}

		transfer, err := rig.plane.send(t.Context(), owner, rig.id, upload, offer{
			within:     bound,
			from:       time.Now(),
			accepted:   func(httpapi.DeviceTransfer) { accepted.Store(true) },
			unanswered: func() { unanswered.Store(true) },
		}, false)

		switch {
		case accepted.Load():
			require.Falsef(t, unanswered.Load(), "round %d: the acceptance and the bound both won", round)
			require.NoErrorf(t, err, "round %d", round)
			require.Equalf(t, event.TransferDone, transfer.State, "round %d: an accepted transfer was cancelled", round)
		case unanswered.Load():
			require.Truef(t, err != nil || transfer.State == event.TransferCancelled,
				"round %d: a transfer the bound stopped was recorded %q", round, transfer.State)
		default:
			// A bound that passed before the record opened refuses the open.
			require.Truef(t, fault.HasCode(err, connectorapi.TransferBusy.Code()),
				"round %d: neither the acceptance nor the bound won and the send answered %v", round, err)
		}
	}
}

// A driver that never reports Progress is heard from when its send returns.
func TestAWaitingModuleHearsOfADriverThatReportsNothing(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	fleet := waitingModule(t, rig)
	hold := make(chan struct{})

	rig.session.configure(func(s *stickSession) { s.hold = hold })

	answered := asks(func() (deviceapi.Started, error) {
		return fleet.Print(t.Context(), waiting(rig, 20*time.Second))
	})

	awaitsNothing(t, answered, 150*time.Millisecond)

	close(hold)

	select {
	case got := <-answered:
		require.NoError(t, got.err)
		require.NotEmpty(t, got.started.TransferID)
	case <-time.After(5 * time.Second):
		t.Fatal("the module was not answered when the send returned")
	}
}

// A driver that panics is an error for a module that waits, and the place for a
// print nobody waits for and the printer are free afterwards.
func TestAWaitingModuleHearsOfAPanic(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	fleet := waitingModule(t, rig)

	rig.session.configure(func(s *stickSession) { s.panics = true })

	_, err := fleet.Print(t.Context(), waiting(rig, 20*time.Second))
	require.Error(t, err)
	require.NotErrorIs(t, err, deviceapi.ErrBusy)

	require.Eventually(t, func() bool {
		rig.plane.transfers.mu.Lock()
		defer rig.plane.transfers.mu.Unlock()

		return rig.plane.transfers.detached == 0 && len(rig.plane.transfers.live) == 0
	}, 5*time.Second, 10*time.Millisecond, "the detached place or the printer was left taken")

	rig.session.configure(func(s *stickSession) { s.panics = false })

	_, err = fleet.Print(t.Context(), waiting(rig, 20*time.Second))
	require.NoError(t, err)
}

// A module that passes no time is answered when the record opens, whatever the
// printer does after.
func TestAModuleThatDoesNotWaitIsAnsweredAtTheOpen(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	fleet := waitingModule(t, rig)
	hold := make(chan struct{})

	t.Cleanup(func() { close(hold) })

	rig.session.configure(func(s *stickSession) { s.hold = hold })

	params := waiting(rig, 0)

	answered := asks(func() (deviceapi.Started, error) { return fleet.Print(t.Context(), params) })

	select {
	case got := <-answered:
		require.NoError(t, got.err)
		require.NotEmpty(t, got.started.TransferID)
	case <-time.After(5 * time.Second):
		t.Fatal("a module that does not wait was kept waiting")
	}
}

// The steps before the open count against the bound: a printer that never
// answers the question about the name cannot hold the call past it, with
// keep_both or without.
func TestTheBoundCoversAnUnansweredNameCheck(t *testing.T) {
	t.Parallel()

	for _, keepBoth := range []bool{false, true} {
		t.Run(map[bool]string{false: "replacing nothing", true: "keep_both"}[keepBoth], func(t *testing.T) {
			t.Parallel()

			rig := newStickRig(t)
			fleet := waitingModule(t, rig)

			rig.session.configure(func(s *stickSession) { s.slowList = 20 * time.Second })

			params := waiting(rig, 300*time.Millisecond)
			params.KeepBoth = keepBoth
			begun := time.Now()

			_, err := fleet.Print(t.Context(), params)

			require.ErrorIs(t, err, deviceapi.ErrBusy)
			require.Less(t, time.Since(begun), 3*time.Second, "the call outlived its bound")
			require.Zero(t, rig.session.offers(), "a file was offered after the bound")
			require.Empty(t, rig.session.given())
		})
	}
}

// A person stops a waiting send before the printer accepted it and the driver
// finishes the file anyway. The caller is answered, with the fault a stopped
// transfer has and not with the bound's.
func TestAStoppedWaitingSendIsAnswered(t *testing.T) {
	t.Parallel()

	session := newLateSession(t, "SIM-STOPPED-WAIT")
	session.finishAnyway = true
	plane, id, who := planeHolding(t, session, session.patches)

	answer := make(chan error, 1)

	go func() {
		_, err := plane.StartSend(t.Context(), who, id, bench, time.Minute)
		answer <- err
	}()

	<-session.started

	require.NoError(t, plane.StopTransfer(t.Context(), who, id, fetchingNow(t, plane, id)))
	session.release <- struct{}{}

	select {
	case err := <-answer:
		require.Truef(t, fault.HasCode(err, connectorapi.TransferFailed.Code()),
			"a stopped send answered %v, want the code of a stopped transfer", err)
		require.False(t, fault.HasCode(err, connectorapi.TransferBusy.Code()), "a stop read as the bound")
	case <-time.After(5 * time.Second):
		t.Fatal("a waiting send that was stopped is never answered")
	}
}

// A transfer the bound stopped is the bound's answer whichever way the driver
// ended first. Here the driver fails the moment the transfer is stopped and the
// callback that would tell the caller is slow, so only the record's own state
// says what happened.
func TestADriverThatFailsOnTheBoundStillGivesTheBoundsAnswer(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)

	rig.session.configure(func(s *stickSession) { s.hold = make(chan struct{}) })

	for range 20 {
		slow := func() { time.Sleep(20 * time.Millisecond) }
		upload := httpapi.DeviceUpload{Storage: "bench", Source: "part.gcode", Path: "usb/bound.gcode"}
		bound := offer{within: 5 * time.Millisecond, from: time.Now(), unanswered: slow}

		_, err := rig.plane.send(t.Context(), rig.owner, rig.id, upload, bound, false)

		require.Truef(t, fault.HasCode(err, connectorapi.TransferBusy.Code()), "the bound's stop was answered %v", err)
	}
}

// A connection that ends after the printer accepted the file changes nothing:
// the transfer finishes and the print starts.
func TestATransferTheModuleWaitedForGoesOnWhenItsConnectionEnds(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	fleet := waitingModule(t, rig)
	hold := make(chan struct{})

	rig.session.configure(func(s *stickSession) { s.hold, s.reports = hold, true })

	connection, drop := context.WithCancel(t.Context())
	answered := asks(func() (deviceapi.Started, error) {
		return fleet.Print(connection, waiting(rig, 20*time.Second))
	})

	got := <-answered
	require.NoError(t, got.err)

	drop()
	close(hold)

	require.Eventually(t, func() bool { return len(rig.session.given()) == 1 }, 5*time.Second, 10*time.Millisecond,
		"the print of an accepted transfer never started")
}

// A file the printer already holds from this server opens no transfer, so
// there is nothing for the printer to accept. The call waits for the start
// command, which cannot be taken back, and answers after it even when that
// outlasts the time given.
func TestAHeldCopyOpensNoTransferAndWaitsForTheStart(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	fleet := waitingModule(t, rig)

	rig.sendOwnCopy(t)

	before := len(rig.session.given())

	rig.session.configure(func(s *stickSession) { s.slowDo = 600 * time.Millisecond })

	params := waiting(rig, 100*time.Millisecond)
	params.Path = "usb/part.gcode"
	begun := time.Now()

	started, err := fleet.Print(t.Context(), params)

	require.NoError(t, err)
	require.Empty(t, started.TransferID, "a held copy opened a transfer")
	require.GreaterOrEqual(t, time.Since(begun), 600*time.Millisecond)
	require.Len(t, rig.session.given(), before+1)
}
