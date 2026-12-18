package app

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/historyapi"
)

// storedCommands is what the plane wrote to the store for commands, in the
// order it wrote them, with every settled frame also handed to a channel.
type storedCommands struct {
	requested chan event.CommandRequested
	settled   chan event.CommandSettled
}

// storeCommands puts a store under the plane that records command frames.
func storeCommands(t *testing.T, plane *devices) *storedCommands {
	t.Helper()

	stored := &storedCommands{
		requested: make(chan event.CommandRequested, 16),
		settled:   make(chan event.CommandSettled, 16),
	}

	plane.durable = func(_ context.Context, fact historyapi.Fact) {
		switch fact.Type {
		case event.TypeDeviceCommandRequested:
			var frame event.CommandRequested
			if json.Unmarshal(fact.Payload, &frame) == nil {
				stored.requested <- frame
			}
		case event.TypeDeviceCommandSettled:
			var frame event.CommandSettled
			if json.Unmarshal(fact.Payload, &frame) == nil {
				stored.settled <- frame
			}
		}
	}

	return stored
}

// awaitSettled is the next settled frame the store took.
func (s *storedCommands) awaitSettled(t *testing.T) event.CommandSettled {
	t.Helper()

	select {
	case frame := <-s.settled:
		return frame
	case <-time.After(5 * time.Second):
		t.Fatal("no start command was settled")

		return event.CommandSettled{}
	}
}

// gatedStart is a printer whose transfer waits for the case, and a print from
// a storage started on it by a caller that is answered at once.
func gatedStart(t *testing.T, serial string) (
	*devices, *gatedSession, *storedCommands, httpapi.DevicePrintResult, func(transfer string) error,
) {
	t.Helper()

	session := &gatedSession{
		identity:  connectorapi.Identity{Vendor: "Prusa", Model: "MK4", Serial: serial},
		patches:   make(chan connectorapi.StatePatch),
		started:   make(chan struct{}, 1),
		release:   make(chan struct{}, 1),
		sent:      make(chan error, 1),
		commanded: make(chan error, 1),
	}

	plane, id, who := gatedPlane(t, session)
	stored := storeCommands(t, plane)

	answer, err := plane.StartPrint(t.Context(), who, id, httpapi.DevicePrint{
		Storage: "bench", Source: "part.gcode", Path: "usb/part.gcode",
	}, 0)
	require.NoError(t, err)
	require.NotNil(t, answer.Transfer)

	<-session.started

	stop := func(transfer string) error { return plane.StopTransfer(t.Context(), who, id, transfer) }

	return plane, session, stored, answer, stop
}

// A print from a storage is answered while its file moves, and the answer
// already names the start command. Its record is in the store before the file
// has arrived, so a process that stops in between leaves an open start the
// next run closes, and the command that is sent later closes the same record.
func TestAPrintFromAStorageRecordsItsStartBeforeTheFileArrives(t *testing.T) {
	t.Parallel()

	_, session, stored, answer, _ := gatedStart(t, "SIM-START-RESERVED")

	commandID := answer.Command.CommandID
	require.NotEmpty(t, commandID, "the caller was not told which command will start its print")

	select {
	case requested := <-stored.requested:
		require.Equal(t, commandID, requested.CommandID)
		require.Equal(t, httpapi.StartPrintVerb, requested.Verb)
		require.Equal(t, "usb/part.gcode", requested.Args[httpapi.StartPrintPathArgument])
	default:
		t.Fatal("the start was not recorded before the caller was answered")
	}

	session.release <- struct{}{}

	require.NoError(t, <-session.commanded, "the start command was not sent")

	settled := stored.awaitSettled(t)
	require.Equal(t, commandID, settled.CommandID, "the start was sent under another id")
	require.Equal(t, event.CommandSucceeded, settled.Status)

	require.Empty(t, stored.requested, "the start command was requested a second time")
}

// A file that never arrives closes the start's record as failed, with the
// transfer's own code, so a caller following the command learns the print
// will not begin.
func TestAStartWhoseFileNeverArrivedIsRecordedFailed(t *testing.T) {
	t.Parallel()

	_, session, stored, answer, stop := gatedStart(t, "SIM-START-NOFILE")

	require.NoError(t, stop(answer.Transfer.TransferID))

	settled := stored.awaitSettled(t)
	require.Equal(t, answer.Command.CommandID, settled.CommandID)
	require.Equal(t, event.CommandFailed, settled.Status)
	require.False(t, settled.OutcomeUnknown, "a start that was never sent reads as maybe sent")
	require.Equal(t, connectorapi.TransferFailed.Code().String(), settled.FaultCode)

	require.Empty(t, session.commanded, "a print whose file never arrived was started")
}

// A shutdown while the file is still on its way records the start as dropped
// before the process goes, and the start is never sent, not even when the file
// then arrives.
func TestAShutdownRecordsAStartItCameBeforeAsDropped(t *testing.T) {
	t.Parallel()

	plane, session, stored, answer, _ := gatedStart(t, "SIM-START-SHUTDOWN")

	plane.dropStarts()

	settled := stored.awaitSettled(t)
	require.Equal(t, answer.Command.CommandID, settled.CommandID)
	require.Equal(t, event.CommandFailed, settled.Status)
	require.False(t, settled.OutcomeUnknown)
	require.Equal(t, fault.PrinterSessionEnded.Code().String(), settled.FaultCode)

	session.release <- struct{}{}

	require.NoError(t, <-session.sent)
	require.Eventually(t, func() bool {
		plane.transfers.mu.Lock()
		defer plane.transfers.mu.Unlock()

		return plane.transfers.detached == 0
	}, 5*time.Second, time.Millisecond, "the print never ended")

	require.Empty(t, session.commanded, "a start recorded as dropped was sent after all")
	require.Empty(t, stored.settled, "the dropped start was settled twice")
}

// A shutdown waits for a start whose file has arrived, so a print seconds from
// beginning still begins, and holds nothing back for a file still on its way.
func TestAShutdownWaitsOnlyForStartsWhoseFileArrived(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		starts := newReservedStarts()

		near := starts.reserve("01NEAR", "pone", "usb/near.gcode")
		starts.relaying(near, "01TRANSFERNEAR")
		starts.arrived("01TRANSFERNEAR")

		far := starts.reserve("01FAR", "ptwo", "usb/far.gcode")
		starts.relaying(far, "01TRANSFERFAR")

		began := time.Now()
		drained := make(chan []*reservedStart, 1)

		go func() { drained <- starts.drain() }()

		synctest.Wait()
		require.Empty(t, drained, "the shutdown did not wait for a start whose file had arrived")

		require.True(t, starts.dispatch(near), "a start whose file arrived was refused during the wait")
		require.True(t, starts.settle("01NEAR"))

		dropped := <-drained
		require.Zero(t, time.Since(began), "the shutdown waited for something after the start was answered")
		require.Len(t, dropped, 1)
		require.Equal(t, "01FAR", dropped[0].commandID)

		require.False(t, starts.dispatch(far), "a dropped start could still be sent")
		require.Nil(t, starts.reserve("01LATE", "pone", "usb/late.gcode"))
	})
}

// The wait is bounded: a start that is still not sent when the budget runs out
// is recorded as dropped and is not sent afterwards.
func TestAShutdownWaitsForAStartNoLongerThanItsBudget(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		starts := newReservedStarts()

		stuck := starts.reserve("01STUCK", "pone", "usb/stuck.gcode")
		starts.relaying(stuck, "01TRANSFERSTUCK")
		starts.arrived("01TRANSFERSTUCK")

		began := time.Now()
		dropped := starts.drain()

		require.Equal(t, startDrainBudget, time.Since(began))
		require.Len(t, dropped, 1)
		require.False(t, starts.dispatch(stuck))
	})
}
