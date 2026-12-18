package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/transferapi"
)

// keepBothUpload is a keep_both send of the stored part onto the name the stick
// holds.
func keepBothUpload() httpapi.DeviceUpload {
	return httpapi.DeviceUpload{Storage: "bench", Source: "part.gcode", Path: "usb/part.gcode", KeepBoth: true}
}

// holdsAs makes the stick hold these names and list them as absent, so the
// name check calls them free and the printer refuses them when sent.
func (s *stickSession) holdsAs(hidden ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.hidden == nil {
		s.hidden = map[string]bool{}
	}

	for _, at := range hidden {
		s.hidden[at] = true

		if _, held := s.files[at]; !held {
			s.files[at] = connectorapi.File{Path: at, Size: heldLength, Modified: 100}
		}
	}
}

// configure runs a change of the stick's knobs under its lock.
func (s *stickSession) configure(change func(*stickSession)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	change(s)
}

// transferTimeline is what the bus carried about transfers, in order.
type transferTimeline struct {
	started []event.TransferStarted
	settled []event.TransferSettled
	order   []string
}

// timeline waits until the bus has carried a settled frame and returns
// the transfer frames it carried by then.
func (r *busReader) timeline(t *testing.T) transferTimeline {
	t.Helper()

	var seen transferTimeline

	require.Eventually(t, func() bool {
		seen = transferTimeline{}

		for _, envelope := range r.transferFrames() {
			switch envelope.Type {
			case event.TypeDeviceTransferStarted:
				var frame event.TransferStarted

				require.NoError(t, json.Unmarshal(envelope.Data, &frame))
				seen.started = append(seen.started, frame)
				seen.order = append(seen.order, "started")
			case event.TypeDeviceTransferSettled:
				var frame event.TransferSettled

				require.NoError(t, json.Unmarshal(envelope.Data, &frame))
				seen.settled = append(seen.settled, frame)
				seen.order = append(seen.order, "settled")
			}
		}

		return len(seen.settled) >= 1
	}, 5*time.Second, 10*time.Millisecond, "the bus carried too few settled transfer frames")

	return seen
}

// awaitRegistered waits for the one transfer of the stick in the register,
// announced or not, and returns its id.
func awaitRegistered(t *testing.T, rig stickRig) string {
	t.Helper()

	var id string

	require.Eventually(t, func() bool {
		rig.plane.transfers.mu.Lock()
		defer rig.plane.transfers.mu.Unlock()

		for key := range rig.plane.transfers.live {
			id = key

			return true
		}

		return false
	}, 5*time.Second, 5*time.Millisecond, "no transfer was filed")

	return id
}

// A printer that refuses a name its question did not show, because it did not
// answer or because its listing leaves the file out, is offered the file again
// under the next number. The transfer keeps one record and one id, and its one
// started frame names the final path.
func TestAKeepBothSendMovesOnWhenThePrinterRefusesTheName(t *testing.T) {
	t.Parallel()

	for name, arrange := range map[string]func(*stickSession){
		"the printer does not answer the name check": func(s *stickSession) { s.mute = true },
		"the printer's listing leaves the file out":  func(s *stickSession) { s.hidden = map[string]bool{"usb/part.gcode": true} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rig := newStickRig(t)
			bus := readBus(t, rig.plane.hub)

			rig.session.configure(arrange)

			transfer, err := rig.plane.Send(t.Context(), rig.owner, rig.id, keepBothUpload())
			require.NoError(t, err)
			require.Equal(t, "usb/part[1].gcode", transfer.Path)
			require.Equal(t, []string{"usb/part[1].gcode"}, rig.session.sends())
			require.Empty(t, rig.session.deletes())

			seen := bus.timeline(t)
			require.Equal(t, []string{"started", "settled"}, seen.order)
			require.Len(t, seen.started, 1)
			require.Equal(t, "usb/part[1].gcode", seen.started[0].Destination)
			require.Equal(t, event.TransferDone, seen.settled[0].State)
			require.Equal(t, transfer.TransferID, seen.started[0].TransferID)
			require.Equal(t, transfer.TransferID, seen.settled[0].TransferID)
		})
	}
}

// A number the printer refused is not offered again.
func TestAKeepBothSendSkipsANumberThePrinterRefused(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	rig.session.holdsAs("usb/part.gcode", "usb/part[1].gcode")

	transfer, err := rig.plane.Send(t.Context(), rig.owner, rig.id, keepBothUpload())
	require.NoError(t, err)
	require.Equal(t, "usb/part[2].gcode", transfer.Path)
	require.Equal(t, []string{"usb/part[2].gcode"}, rig.session.sends())
}

// The print starts the file the printer took, and never the older one that
// holds the name asked for.
func TestAKeepBothPrintStartsTheNameThePrinterTook(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	rig.session.holdsAs("usb/part.gcode")

	request := partPrint()
	request.KeepBoth = true

	result, err := rig.plane.Print(t.Context(), rig.owner, rig.id, request)
	require.NoError(t, err)
	require.Equal(t, "usb/part[1].gcode", result.Path)

	commands := rig.session.given()
	require.Len(t, commands, 1)
	require.Equal(t, "usb/part[1].gcode", commands[0].Args[httpapi.StartPrintPathArgument])
}

// A printer that refuses the first name and ten more is given up on, the
// record settles failed once, and the printer is free for the next file.
func TestAKeepBothSendGivesUpAfterTenRenames(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	bus := readBus(t, rig.plane.hub)

	names := []string{"usb/part.gcode"}
	for n := 1; n <= 10; n++ {
		names = append(names, fmt.Sprintf("usb/part[%d].gcode", n))
	}

	rig.session.holdsAs(names...)

	_, err := rig.plane.Send(t.Context(), rig.owner, rig.id, keepBothUpload())
	require.Truef(t, isNameTaken(err), "the send answered %v, want FILE_NAME_TAKEN", err)
	require.Equal(t, 11, rig.session.offers(), "the file was offered more or fewer than once per name")

	seen := bus.timeline(t)
	require.Len(t, seen.settled, 1)
	require.Equal(t, event.TransferFailed, seen.settled[0].State)

	free := keepBothUpload()
	free.Path = "usb/other.gcode"

	_, err = rig.plane.Send(t.Context(), rig.owner, rig.id, free)
	require.NoError(t, err, "the printer was left busy")
}

// A transfer the printer has not accepted is in no listing and does not show
// as a running transfer, and the printer still takes no second one. Once the
// printer reports, it is listed under the name it took.
func TestAKeepBothTransferIsListedOnceThePrinterTookIt(t *testing.T) {
	t.Parallel()

	for _, reports := range []bool{false, true} {
		t.Run(map[bool]string{false: "no report yet", true: "after the first report"}[reports], func(t *testing.T) {
			t.Parallel()

			rig := newStickRig(t)
			hold := make(chan struct{})

			rig.session.configure(func(s *stickSession) { s.hold, s.reports = hold, reports })

			done := make(chan error, 1)

			go func() {
				_, err := rig.plane.Send(t.Context(), rig.owner, rig.id, keepBothUpload())
				done <- err
			}()

			awaitRegistered(t, rig)

			if reports {
				require.Eventually(t, func() bool {
					running, err := rig.plane.Transfers(t.Context(), rig.owner, rig.id)

					return err == nil && len(running) == 1 && running[0].Path == "usb/part[1].gcode"
				}, 5*time.Second, 5*time.Millisecond, "the accepted transfer was not listed")
			} else {
				running, err := rig.plane.Transfers(t.Context(), rig.owner, rig.id)
				require.NoError(t, err)
				require.Empty(t, running, "a transfer nobody was told about was listed")
			}

			_, err := rig.plane.Send(t.Context(), rig.owner, rig.id,
				httpapi.DeviceUpload{Storage: "bench", Source: "part.gcode", Path: "usb/other.gcode"})
			require.Truef(t, fault.HasCode(err, connectorapi.TransferBusy.Code()),
				"a second send to the printer answered %v, want TRANSFER_BUSY", err)

			close(hold)
			require.NoError(t, <-done)

			_, err = rig.plane.Send(t.Context(), rig.owner, rig.id,
				httpapi.DeviceUpload{Storage: "bench", Source: "part.gcode", Path: "usb/other.gcode"})
			require.NoError(t, err, "the printer was left busy after the first send settled")
		})
	}
}

// A printer that has not answered in acceptWait has its transfer announced
// under the name it has, and the name is final from then on.
func TestAKeepBothTransferIsListedAtTheBound(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	rig.plane.acceptWait = 50 * time.Millisecond

	hold := make(chan struct{})

	rig.session.holdsAs("usb/part.gcode")
	rig.session.configure(func(s *stickSession) { s.hold = hold })

	done := make(chan error, 1)

	go func() {
		_, err := rig.plane.Send(t.Context(), rig.owner, rig.id, keepBothUpload())
		done <- err
	}()

	require.Eventually(t, func() bool {
		running, err := rig.plane.Transfers(t.Context(), rig.owner, rig.id)

		return err == nil && len(running) == 1 && running[0].Path == "usb/part.gcode"
	}, 5*time.Second, 5*time.Millisecond, "the transfer was not listed at the bound")

	close(hold)

	err := <-done
	require.Truef(t, isNameTaken(err), "a refusal after the bound answered %v, want FILE_NAME_TAKEN", err)
	require.Equal(t, 1, rig.session.offers(), "the file was offered again after the name was final")
}

// A stop before the printer took the file ends the transfer. The file is not
// offered under another name and no print starts, even for a driver that only
// notices the stop once the printer has refused.
func TestAStopBeforeThePrinterTookTheFileOffersNothingMore(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	bus := readBus(t, rig.plane.hub)
	hold := make(chan struct{})

	rig.session.holdsAs("usb/part.gcode")
	rig.session.configure(func(s *stickSession) { s.hold, s.deaf, s.refuseFirst = hold, true, true })

	request := partPrint()
	request.KeepBoth = true

	done := make(chan error, 1)

	go func() {
		_, err := rig.plane.Print(t.Context(), rig.owner, rig.id, request)
		done <- err
	}()

	transfer := awaitRegistered(t, rig)
	require.NoError(t, rig.plane.StopTransfer(t.Context(), rig.owner, rig.id, transfer))

	close(hold)
	require.Error(t, <-done)

	require.Equal(t, 1, rig.session.offers(), "a stopped transfer was offered again")
	require.Empty(t, rig.session.given(), "a stopped transfer started a print")

	seen := bus.timeline(t)
	require.Equal(t, []string{"started", "settled"}, seen.order)
	require.Equal(t, event.TransferCancelled, seen.settled[0].State)
}

// A module answered at the open keeps the name it was told, so the printer's
// refusal of it is the end of that transfer.
func TestAModuleAnsweredAtTheOpenKeepsItsName(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	bus := readBus(t, rig.plane.hub)

	rig.session.configure(func(s *stickSession) { s.mute = true })

	request := partPrint()
	request.KeepBoth = true

	result, err := rig.plane.StartPrint(t.Context(), rig.owner, rig.id, request, 0)
	require.NoError(t, err)
	require.Equal(t, "usb/part.gcode", result.Path)

	seen := bus.timeline(t)
	require.Equal(t, event.TransferFailed, seen.settled[0].State)
	require.Empty(t, rig.session.sends(), "a file landed under a number the module was never told")
	require.Equal(t, 1, rig.session.offers())
}

// A request body is read once, so it is moved to another name only while the
// driver has not opened it.
func TestABodyIsRenamedOnlyBeforeItIsOpened(t *testing.T) {
	t.Parallel()

	landing := httpapi.DeviceFileBody{Path: "usb/part.gcode", KeepBoth: true, Size: heldLength}

	t.Run("refused before the body is opened", func(t *testing.T) {
		t.Parallel()

		rig := newStickRigWith(t, sequentialKeys)
		rig.session.holdsAs("usb/part.gcode")
		rig.session.configure(func(s *stickSession) { s.refuseFirst = true })

		transfer, err := rig.plane.SendBody(t.Context(), rig.owner, rig.id, landing,
			strings.NewReader(string(heldGCode())))
		require.NoError(t, err)
		require.Equal(t, "usb/part[1].gcode", transfer.Path)
	})

	t.Run("refused after the body is read", func(t *testing.T) {
		t.Parallel()

		rig := newStickRigWith(t, sequentialKeys)
		rig.session.holdsAs("usb/part.gcode")

		_, err := rig.plane.SendBody(t.Context(), rig.owner, rig.id, landing,
			strings.NewReader(string(heldGCode())))
		require.Truef(t, isNameTaken(err), "the body send answered %v, want FILE_NAME_TAKEN", err)
		require.Equal(t, 1, rig.session.offers(), "a body that was read was offered again")
	})
}

// The refusal of a driver that runs in a module reaches the host as a fault
// that wraps nothing, and is read by its code and the printer's reason.
func TestARefusalFromADriverInAModuleIsReadByItsCode(t *testing.T) {
	t.Parallel()

	refusal := func(reason string) error {
		return connectorapi.TransferRefused.New("the printer would not take the file").
			With(fault.StringParam("machine_reason", reason))
	}

	require.True(t, refusedAsHeld(refusal(machineFileExists)))
	require.False(t, refusedAsHeld(refusal("NO_SPACE")))
}

// A driver that panics before the printer took the file leaves a closed
// record: its started frame comes before its settled one, and the printer is
// free.
func TestADriverPanicBeforeTheAcceptanceClosesTheRecord(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	bus := readBus(t, rig.plane.hub)

	rig.session.configure(func(s *stickSession) { s.panics = true })

	_, err := rig.plane.Send(t.Context(), rig.owner, rig.id, keepBothUpload())
	require.Error(t, err)

	seen := bus.timeline(t)
	require.Equal(t, []string{"started", "settled"}, seen.order)
	require.Equal(t, event.TransferFailed, seen.settled[0].State)

	rig.session.configure(func(s *stickSession) { s.panics = false })

	free := keepBothUpload()
	free.Path = "usb/other.gcode"

	_, err = rig.plane.Send(t.Context(), rig.owner, rig.id, free)
	require.NoError(t, err, "the printer was left busy")
}

// A module answered at the open cannot be offered another name afterwards, so
// the name check is not given up on at the budget of a question that could be
// asked again. The check waits for the printer, and the file lands on the free
// name the module is told.
func TestAModuleAnsweredAtTheOpenWaitsForASlowNameCheck(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)
	rig.plane.nameAsk = 50 * time.Millisecond

	rig.session.configure(func(s *stickSession) { s.slowList = 300 * time.Millisecond })

	request := partPrint()
	request.KeepBoth = true

	result, err := rig.plane.StartPrint(t.Context(), rig.owner, rig.id, request, 0)
	require.NoError(t, err)
	require.Equal(t, "usb/part[1].gcode", result.Path)

	require.Eventually(t, func() bool { return len(rig.session.given()) == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, "usb/part[1].gcode", rig.session.given()[0].Args[httpapi.StartPrintPathArgument])
}

// A printer that holds a name and the first four numbers, and lists none of
// them, still gets the file under the next free number.
func TestAKeepBothSendFindsTheFifthCopyOnAPrinterThatListsNone(t *testing.T) {
	t.Parallel()

	rig := newStickRig(t)

	rig.session.holdsAs("usb/part.gcode", "usb/part[1].gcode", "usb/part[2].gcode", "usb/part[3].gcode")

	sent, err := rig.plane.Send(t.Context(), rig.owner, rig.id, keepBothUpload())
	require.NoError(t, err)
	require.Equal(t, "usb/part[4].gcode", sent.Path)
}

// A transfer the printer has not accepted is in no listing, and the pieces
// that ask whether a printer is busy still count it: an upgrade must wait for
// it, and a stop of another row must not tell the printer to abandon it.
func TestMaintenanceAndStopCountAKeepBothTransferNobodyListsYet(t *testing.T) {
	t.Parallel()

	rig := newStickRigWith(t, connectorapi.Set{connectorapi.Capability(verbStopTransfer): {Flag: true}})
	bus := readBus(t, rig.plane.hub)
	hold := make(chan struct{})

	origin, err := deviceOrigin(rig.id)
	require.NoError(t, err)

	const stale = "01TRANSFERONLYTHESTOREHAS"

	rig.plane.past = func() (transferapi.Records, bool) {
		return &keptTransfers{rows: []transferapi.Record{{
			TransferID: stale, Device: origin.String(), Destination: "usb/old.gcode",
			BytesTotal: 4096, BytesSent: 1024, State: transferapi.StateSending,
			StartedMS: time.Now().UnixMilli(),
		}}}, true
	}

	rig.session.configure(func(s *stickSession) { s.hold = hold })

	done := make(chan error, 1)

	go func() {
		_, sendErr := rig.plane.Send(t.Context(), rig.owner, rig.id, keepBothUpload())
		done <- sendErr
	}()

	awaitRegistered(t, rig)

	maintained := &maintenance{fleet: rig.plane}

	require.Equal(t, []string{origin.String()}, maintained.activeTransfers())
	require.Contains(t, maintained.activeDevices(), origin.String())
	require.True(t, rig.plane.transfers.filedOn(origin.String()))
	require.Empty(t, rig.plane.transfers.running(origin.String()), "an unaccepted transfer was listed")
	require.Empty(t, rig.plane.transfers.byDevice(), "an unaccepted transfer was in the fleet view")

	require.NoError(t, rig.plane.StopTransfer(t.Context(), rig.owner, rig.id, stale))

	seen := bus.timeline(t)
	require.Len(t, seen.settled, 1)
	require.Equal(t, stale, seen.settled[0].TransferID)
	require.Equal(t, event.TransferCancelled, seen.settled[0].State)

	for _, command := range rig.session.given() {
		require.NotEqual(t, verbStopTransfer, command.Verb.String(),
			"the printer was told to abandon the transfer it had not yet accepted")
	}

	close(hold)
	require.NoError(t, <-done)
}
