package xbuddy_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prusa3d/prusa-connect/internal/connector/xbuddy"
	"github.com/prusa3d/prusa-connect/internal/kernel/lane"
	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/internal/printer/simulator"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// slowFilament is how long the simulated printer takes to load or unload: past
// the 60s every other command waits, as a real load that heats first is.
const slowFilament = 3 * time.Minute

// withFilamentTool is a printer that reports its filament in the tree shape,
// as Buddy firmware 8.0 does, and takes duration to load or unload.
func withFilamentTool(duration time.Duration) rigOption {
	return withPrinter(func(cfg *simulator.Config) {
		cfg.ToolTree, cfg.FilamentDuration = true, duration
	})
}

// The firmware answers M701 and M702 with ACCEPTED at once and with FINISHED
// once the filament has moved, and refuses every other command until then. The
// caller is answered by FINISHED, with the new filament in the tool, and a
// background read sent meanwhile waits for the load instead of being refused.
func TestALoadAndAnUnloadAreAnsweredWhenThePrinterFinishesThem(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(slowFilament))
		defer rig.stop(t)

		started := time.Now()
		loaded := make(chan error, 1)

		go func() {
			result, err := session.Do(rig.ctx, connectorapi.Command{
				Verb: xbuddy.VerbLoadFilament, Args: map[string]string{"filament": "PETG"},
			})
			if err == nil && !result.OK {
				t.Errorf("the printer refused the load: %s", result.Raw)
			}

			if err == nil && !bytes.Contains(result.Raw, []byte(`"FINISHED"`)) {
				t.Errorf("the load was answered by %s, want FINISHED", result.Raw)
			}

			loaded <- err
		}()

		time.Sleep(time.Second)
		synctest.Wait()

		reading := lane.WithBackground(rig.ctx, lane.NewBackground())

		info, err := session.Do(reading, connectorapi.Command{Verb: xbuddy.VerbSendInfo})
		if err != nil || !info.OK {
			t.Fatalf("SEND_INFO during a load: ok=%v err=%v raw=%s", info.OK, err, info.Raw)
		}

		if waited := time.Since(started); waited < slowFilament {
			t.Errorf("SEND_INFO went out %v into a load of %v, while the printer refuses it", waited, slowFilament)
		}

		if err = <-loaded; err != nil {
			t.Fatalf("load: %v", err)
		}

		if spool, _ := rig.printer.Spool("0"); spool.Material != "PETG" {
			t.Errorf("the tool holds %q once the load was answered, want PETG", spool.Material)
		}

		started = time.Now()

		unloaded, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbUnloadFilament})
		if err != nil || !unloaded.OK {
			t.Fatalf("unload: ok=%v err=%v raw=%s", unloaded.OK, err, unloaded.Raw)
		}

		if waited := time.Since(started); waited < slowFilament {
			t.Errorf("the unload was answered after %v, before the printer finished it", waited)
		}

		if spool, _ := rig.printer.Spool("0"); spool.Material != "" {
			t.Errorf("the tool holds %q once the unload was answered, want nothing", spool.Material)
		}
	})
}

// personAtThePrinter is how long the simulated printer holds one half of a
// change for a person, past the start deadline. A CORE One was measured
// holding a change for 81 minutes.
const personAtThePrinter = 45 * time.Minute

// A change waits for a person at the printer, and the printer reports BUSY for
// all of it. The command is answered when the printer finishes, however long
// that took.
func TestAChangeThatWaitsForAPersonIsAnsweredWhenThePrinterFinishesIt(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(personAtThePrinter))
		defer rig.stop(t)

		started := time.Now()

		result, err := session.Do(rig.ctx, connectorapi.Command{
			Verb: xbuddy.VerbChangeFilament, Args: map[string]string{"filament": "PETG"},
		})
		if err != nil || !result.OK {
			t.Fatalf("change: ok=%v err=%v raw=%s", result.OK, err, result.Raw)
		}

		waited := time.Since(started)

		t.Logf("observed: the change was answered after %v by %s", waited, result.Raw)

		// A change unloads and then loads, so it holds the printer twice.
		if want := 2 * personAtThePrinter; waited < want || waited > want+settleAllowance {
			t.Errorf("the change was answered after %v, want about %v", waited, want)
		}

		if waited <= xbuddy.FilamentStartDeadline {
			t.Fatalf("the change took %v, and the case needs one past %v", waited, xbuddy.FilamentStartDeadline)
		}

		if spool, _ := rig.printer.Spool("0"); spool.Material != "PETG" {
			t.Errorf("the tool holds %q once the change was answered, want PETG", spool.Material)
		}
	})
}

// A printer that takes the frame and never starts on it, with no ACCEPTED and
// no BUSY, still ends the load, at the start deadline.
func TestALoadThePrinterNeverStartsEndsAtTheStartDeadline(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(slowFilament))
		defer rig.stop(t)

		rig.printer.SetResponseDelay(24 * time.Hour)

		started := time.Now()

		_, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbLoadFilament})
		if err == nil {
			t.Fatal("a load the printer never started was reported carried out")
		}

		waited := time.Since(started)

		t.Logf("observed: the load ended after %v with %v", waited, err)

		if want := xbuddy.FilamentStartDeadline; waited < want || waited > want+settleAllowance {
			t.Errorf("the load waited %v, want about %v", waited, want)
		}

		assertUnansweredInTime(t, err)
	})
}

// A printer stuck in BUSY does not hold its queue for ever: the load ends at
// the ceiling.
func TestALoadThePrinterNeverFinishesEndsAtTheCeiling(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(2*xbuddy.FilamentCeiling))
		defer rig.stop(t)

		started := time.Now()

		_, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbLoadFilament})
		if err == nil {
			t.Fatal("a load the printer never finished was reported carried out")
		}

		waited := time.Since(started)

		t.Logf("observed: the load ended after %v with %v", waited, err)

		if want := xbuddy.FilamentCeiling; waited < want || waited > want+settleAllowance {
			t.Errorf("the load waited %v, want about %v", waited, want)
		}

		assertUnansweredInTime(t, err)
	})
}

// A printer that leaves BUSY and never says FINISHED is not waited for until
// the ceiling. The load ends one command deadline after the state went back.
func TestALoadThatEndsWithNoAnswerEndsACommandDeadlineLater(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(personAtThePrinter), withCommandDeadline)
		defer rig.stop(t)

		rig.printer.LoseFilamentEnd()

		started := time.Now()

		_, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbLoadFilament})
		if err == nil {
			t.Fatal("a load the printer never answered was reported carried out")
		}

		waited := time.Since(started)

		t.Logf("observed: the load ended after %v with %v", waited, err)

		if want := personAtThePrinter + commandDeadline; waited < want || waited > want+settleAllowance {
			t.Errorf("the load waited %v, want about %v", waited, want)
		}

		assertUnansweredInTime(t, err)
	})
}

// A background command sent while the printer holds a load waits behind it,
// because the firmware refuses it until the load ends. Its caller gives up at
// its own budget, and the command is then not sent when the load ends, however
// much later that is.
func TestACommandGivenUpBehindALoadIsNotSentWhenTheLoadEnds(t *testing.T) {
	t.Parallel()

	const budget = 30 * time.Second

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(personAtThePrinter))
		defer rig.stop(t)

		loaded := loadInBackground(t, rig, session)

		asking, stop := context.WithTimeout(lane.WithBackground(rig.ctx, lane.NewBackground()), budget)
		defer stop()

		started := time.Now()

		_, err := session.Do(asking, connectorapi.Command{Verb: xbuddy.VerbSetPrinterReady})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("a command behind a load answered %v, want the caller's deadline", err)
		}

		if waited := time.Since(started); waited < budget || waited > budget+settleAllowance {
			t.Errorf("the command behind a load waited %v, want the caller's %v", waited, budget)
		}

		if err = <-loaded; err != nil {
			t.Fatalf("load: %v", err)
		}

		time.Sleep(time.Minute)
		synctest.Wait()

		if state := rig.printer.State(); state != "IDLE" {
			t.Errorf("the printer is %s after the load, so the command its caller gave up on was sent", state)
		}
	})
}

// loadInBackground starts a load of PETG and returns a second later, when a
// printer that answers at once has taken it. The channel carries the load's
// error when it ends.
func loadInBackground(t *testing.T, rig *rig, session *capability.Session) <-chan error {
	t.Helper()

	loaded := make(chan error, 1)

	go func() {
		_, err := session.Do(rig.ctx, connectorapi.Command{
			Verb: xbuddy.VerbLoadFilament, Args: map[string]string{"filament": "PETG"},
		})
		loaded <- err
	}()

	time.Sleep(time.Second)
	synctest.Wait()

	return loaded
}

// assertBusyRefusal fails unless a command was answered at once with the
// refusal the firmware gives while it runs another command.
func assertBusyRefusal(t *testing.T, result connectorapi.Result, err error, waited time.Duration) {
	t.Helper()

	if err != nil || result.OK {
		t.Fatalf("a command behind a load answered ok=%v err=%v, want a refusal", result.OK, err)
	}

	if want := connectorapi.CommandRefusedWithoutReason.Code().String(); result.FaultCode != want {
		t.Errorf("the refusal carries %q, want %s", result.FaultCode, want)
	}

	if waited != 0 {
		t.Errorf("the refusal came after %v, want at once", waited)
	}
}

// The firmware refuses every command while it runs a filament command, and a
// load may take hours. A person's command sent meanwhile is answered at once
// with the refusal the firmware would give, and it is not sent later. Once the
// load has ended the printer takes commands again.
func TestAPersonsCommandBehindALoadIsRefusedAtOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(personAtThePrinter))
		defer rig.stop(t)

		loaded := loadInBackground(t, rig, session)
		started := time.Now()

		result, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbSetPrinterReady})
		assertBusyRefusal(t, result, err, time.Since(started))

		if err = <-loaded; err != nil {
			t.Fatalf("load: %v", err)
		}

		time.Sleep(time.Minute)
		synctest.Wait()

		if state := rig.printer.State(); state != "IDLE" {
			t.Errorf("the printer is %s after the load, so the refused command was sent", state)
		}

		result, err = session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbSetPrinterReady})
		if err != nil || !result.OK {
			t.Fatalf("a command after the load: ok=%v err=%v raw=%s", result.OK, err, result.Raw)
		}
	})
}

// A person's command may already wait when the printer takes the load: it was
// sent in the moment before the load's ACCEPTED. It is answered with the same
// refusal on that ACCEPTED, and not when the load ends.
func TestAPersonsCommandQueuedBeforeALoadStartsIsRefusedWhenItStarts(t *testing.T) {
	t.Parallel()

	const slowToAnswer = 5 * time.Second

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(personAtThePrinter))
		defer rig.stop(t)

		rig.printer.SetResponseDelay(slowToAnswer)

		// The helper returns after one second, before the printer answers.
		loaded := loadInBackground(t, rig, session)
		started := time.Now()

		result, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbSetPrinterReady})
		assertBusyRefusal(t, result, err, time.Since(started)-(slowToAnswer-time.Second))

		if err = <-loaded; err != nil {
			t.Fatalf("load: %v", err)
		}
	})
}

// A person's listing behind a load is refused at once too. The printer was not
// asked and gave no reason, so the fault itself says the printer is busy with
// filament.
func TestAListingBehindALoadSaysThePrinterIsBusyWithFilament(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(personAtThePrinter))
		defer rig.stop(t)

		loaded := loadInBackground(t, rig, session)
		started := time.Now()

		_, err := filesOf(t, rig.spy.inner).List(rig.ctx, "usb")
		if !errors.Is(err, connectorapi.ErrListingRefused) || !strings.Contains(err.Error(), "filament") {
			t.Errorf("a listing behind a load answered %v, want a refusal that names the filament", err)
		}

		if waited := time.Since(started); waited != 0 {
			t.Errorf("the refusal came after %v, want at once", waited)
		}

		if err = <-loaded; err != nil {
			t.Fatalf("load: %v", err)
		}
	})
}

// A background read waits behind a load. Once a person starts to wait for it,
// it is a person's command, and it is answered with the same refusal.
func TestABackgroundReadPromotedBehindALoadIsRefusedAtOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(personAtThePrinter))
		defer rig.stop(t)

		loaded := loadInBackground(t, rig, session)
		mark := lane.NewBackground()

		type answer struct {
			result connectorapi.Result
			err    error
			at     time.Time
		}

		read := make(chan answer, 1)

		go func() {
			reading := lane.WithBackground(rig.ctx, mark)

			result, err := session.Do(reading, connectorapi.Command{Verb: xbuddy.VerbSendInfo})
			read <- answer{result: result, err: err, at: time.Now()}
		}()

		time.Sleep(time.Minute)
		synctest.Wait()

		select {
		case got := <-read:
			t.Fatalf("a background read behind a load answered ok=%v err=%v, want it to wait", got.result.OK, got.err)
		default:
		}

		promoted := time.Now()

		mark.Promote()

		got := <-read
		assertBusyRefusal(t, got.result, got.err, got.at.Sub(promoted))

		if err := <-loaded; err != nil {
			t.Fatalf("load: %v", err)
		}
	})
}

// With an MMU on, the firmware loads only the slot P names, and an M701
// without one does nothing. A load with no slot is refused, and the load
// reaches the slot the caller picked.
func TestALoadOnAnMMUReachesTheSlotPicked(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withPrinter(func(cfg *simulator.Config) {
			cfg.ToolTree, cfg.MMU, cfg.FilamentDuration = true, true, slowFilament
		}))
		defer rig.stop(t)

		_, err := session.Do(rig.ctx, connectorapi.Command{
			Verb: xbuddy.VerbLoadFilament, Args: map[string]string{"filament": "PETG"},
		})
		if !fault.HasCode(err, connectorapi.ArgumentMissing.Code()) {
			t.Errorf("a load with no slot on an MMU answered %v, want ARGUMENT_MISSING", err)
		}

		result, err := session.Do(rig.ctx, connectorapi.Command{
			Verb: xbuddy.VerbLoadFilament, Args: map[string]string{"filament": "PETG", "slot": "2"},
		})
		if err != nil || !result.OK {
			t.Fatalf("load slot 2: ok=%v err=%v raw=%s", result.OK, err, result.Raw)
		}

		if spool, _ := rig.printer.Spool("0.2"); spool.Material != "PETG" {
			t.Errorf("slot 2 holds %q after the load, want PETG", spool.Material)
		}
	})
}

// A tool changer loads and unloads the head the caller names, and not the
// active one.
func TestALoadAndAnUnloadOnAToolChangerReachTheHeadPicked(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withPrinter(func(cfg *simulator.Config) {
			cfg.Model, cfg.ToolTree, cfg.FilamentDuration = "XL", true, slowFilament
		}))
		defer rig.stop(t)

		result, err := session.Do(rig.ctx, connectorapi.Command{
			Verb: xbuddy.VerbLoadFilament, Args: map[string]string{"filament": "ASA", "tool": "3"},
		})
		if err != nil || !result.OK {
			t.Fatalf("load head 3: ok=%v err=%v raw=%s", result.OK, err, result.Raw)
		}

		if spool, _ := rig.printer.Spool("3"); spool.Material != "ASA" {
			t.Errorf("head 3 holds %q after the load, want ASA", spool.Material)
		}

		result, err = session.Do(rig.ctx, connectorapi.Command{
			Verb: xbuddy.VerbUnloadFilament, Args: map[string]string{"tool": "3"},
		})
		if err != nil || !result.OK {
			t.Fatalf("unload head 3: ok=%v err=%v raw=%s", result.OK, err, result.Raw)
		}

		if spool, _ := rig.printer.Spool("3"); spool.Material != "" {
			t.Errorf("head 3 holds %q after the unload, want nothing", spool.Material)
		}
	})
}

// The firmware offers the tag of the spool on the holder only to an M701 that
// names no filament. A load with no name takes the tag's spool, and a load that
// names a type takes that type and leaves the tag out.
func TestALoadWithNoNameTakesTheTagOfTheSpoolOnTheHolder(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withFilamentTool(slowFilament))
		defer rig.stop(t)

		tagged := simulator.Spool{Material: "PETG", Tag: &simulator.Tag{
			InstanceUUID: "5e1f3c2a-0000-4000-8000-000000000001", Color: "#ff8000",
			FullWeight: 1000, FullLength: 330000,
		}}
		if err := rig.printer.LoadSpool("0", tagged); err != nil {
			t.Fatalf("put a tagged spool on the holder: %v", err)
		}

		if err := rig.printer.UnloadSpool("0"); err != nil {
			t.Fatalf("unload it: %v", err)
		}

		load := func(args map[string]string) simulator.Spool {
			t.Helper()

			result, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbLoadFilament, Args: args})
			if err != nil || !result.OK {
				t.Fatalf("load %v: ok=%v err=%v raw=%s", args, result.OK, err, result.Raw)
			}

			spool, _ := rig.printer.Spool("0")

			return spool
		}

		if spool := load(nil); spool.Material != "PETG" || spool.Tag == nil ||
			spool.Tag.InstanceUUID != tagged.Tag.InstanceUUID {
			t.Errorf("a load with no name loaded %+v, want the tagged PETG spool", spool)
		}

		if _, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbUnloadFilament}); err != nil {
			t.Fatalf("unload: %v", err)
		}

		if spool := load(map[string]string{"filament": "ASA"}); spool.Material != "ASA" || spool.Tag != nil {
			t.Errorf("a load of ASA loaded %+v, want ASA with no tag", spool)
		}
	})
}

// A change unloads the head and loads the new filament in one M1600, and is
// answered when the printer finishes it, with the new type and colour in the
// head the caller picked. On a single head it is the head in use.
func TestAChangeReplacesTheFilamentOfTheHeadPicked(t *testing.T) {
	t.Parallel()

	for model, args := range map[string]map[string]string{
		"COREONE": {"filament": "PLA", "color": "#FF8000"},
		"XL":      {"filament": "PLA", "color": "#FF8000", "tool": "3"},
	} {
		t.Run(model, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				rig, session := startConnected(t, withPrinter(func(cfg *simulator.Config) {
					cfg.Model, cfg.ToolTree, cfg.FilamentDuration = model, true, slowFilament
				}))
				defer rig.stop(t)

				head := args["tool"]
				if head == "" {
					head = "0"
				}

				if err := rig.printer.LoadSpool(head, simulator.Spool{Material: "PETG"}); err != nil {
					t.Fatalf("load PETG: %v", err)
				}

				started := time.Now()

				result, err := session.Do(rig.ctx, connectorapi.Command{Verb: xbuddy.VerbChangeFilament, Args: args})
				if err != nil || !result.OK {
					t.Fatalf("change: ok=%v err=%v raw=%s", result.OK, err, result.Raw)
				}

				if waited := time.Since(started); waited < slowFilament {
					t.Errorf("the change was answered after %v, before the printer finished it", waited)
				}

				if spool, _ := rig.printer.Spool(head); spool.Material != "PLA" || spool.Color != "#ff8000" {
					t.Errorf("head %s holds %+v after the change, want orange PLA", head, spool)
				}
			})
		})
	}
}

// M1600 has no MMU slot, so a change is refused while the MMU is on, before
// anything reaches the printer.
func TestAChangeIsRefusedOnAnMMU(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rig, session := startConnected(t, withPrinter(func(cfg *simulator.Config) {
			cfg.ToolTree, cfg.MMU = true, true
		}))
		defer rig.stop(t)

		_, err := session.Do(rig.ctx, connectorapi.Command{
			Verb: xbuddy.VerbChangeFilament, Args: map[string]string{"filament": "PLA"},
		})
		if !fault.HasCode(err, connectorapi.CapabilityNotSupported.Code()) {
			t.Errorf("a change on an MMU answered %v, want CAPABILITY_NOT_SUPPORTED", err)
		}
	})
}
