package formlabs

import (
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// TestEveryRunStepReadsAsOneState walks the run states the Web API reference
// lists, for a printer that PreFormServer says is printing.
func TestEveryRunStepReadsAsOneState(t *testing.T) {
	t.Parallel()

	for status, want := range map[string]connectorapi.StateName{
		"PREPRINT":               statePrinting,
		"PREHEAT":                statePrinting,
		"PRECOAT":                statePrinting,
		"PRINTING":               statePrinting,
		"POSTCOAT":               statePrinting,
		"ABORTING":               statePrinting,
		"PAUSING":                statePaused,
		"PAUSED":                 statePaused,
		"WAITING_FOR_RESOLUTION": stateAttention,
	} {
		r := withRun(load(t, oneRealPrint[1]), status)
		track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}

		v := track.step(r)
		if v.state != want {
			t.Errorf("%s reads as %s, want %s", status, v.state, want)
		}

		if !v.job.on() {
			t.Errorf("%s closes the print", status)
		}
	}
}

// TestAPrintGoesFromPrintingToCollectedToIdle is the whole way round: parts on
// the platform wait to be collected, and a cleared printer is idle.
func TestAPrintGoesFromPrintingToCollectedToIdle(t *testing.T) {
	t.Parallel()

	for status, want := range map[string]connectorapi.StateName{
		runFinished: stateFinished,
		runAborted:  stateStopped,
	} {
		track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}
		track.step(withRun(load(t, oneRealPrint[1]), "PRINTING"))

		if v := track.step(withRun(load(t, oneRealPrint[5]), status)); v.state != want {
			t.Errorf("%s with the platform in reads as %s, want %s", status, v.state, want)
		}

		if v := track.step(load(t, oneRealPrint[0])); v.state != stateIdle || v.job != nil {
			t.Errorf("a cleared printer reads as %s with print %v, want IDLE and none", v.state, v.job)
		}
	}
}

// TestAPrintWaitingForAnAnswerStaysOpen is a print stopped on a question,
// which PreFormServer may call Not ready. It goes on when it is answered.
func TestAPrintWaitingForAnAnswerStaysOpen(t *testing.T) {
	t.Parallel()

	track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}
	track.step(withRun(load(t, oneRealPrint[1]), "PRINTING"))

	v := track.step(withRun(load(t, oneRealPrint[5]), runResolution))
	if v.state != stateAttention || !v.job.on() {
		t.Fatalf("a waiting print reads as %s, open %t, want ATTENTION and open", v.state, v.job.on())
	}

	if v = track.step(withRun(load(t, oneRealPrint[2]), "PRINTING")); v.state != statePrinting || v.job.id != "g-1" {
		t.Fatalf("the answered print reads as %s with id %q", v.state, v.job.id)
	}
}

// TestAnUnknownWordOnAReadyPrinterIsIdle is a status text this driver has not
// seen, beside the flag that says a print would start now.
func TestAnUnknownWordOnAReadyPrinterIsIdle(t *testing.T) {
	t.Parallel()

	for ready, want := range map[bool]connectorapi.StateName{true: stateIdle, false: stateAttention} {
		r := load(t, oneRealPrint[0])
		r.local.Status, r.local.ReadyToPrintNow = "Standing by", &ready

		track := tracker{printer: examplePrinter}
		if v := track.step(r); v.state != want {
			t.Errorf("ready_to_print_now %t reads as %s, want %s", ready, v.state, want)
		}
	}
}

// withRun is a reading whose Dashboard answer carries one run in status.
func withRun(r reading, status string) reading {
	printer := dashboardPrinter{}
	printer.PrinterStatus.CurrentPrintRun = &dashboardRun{GUID: "g-1", Name: "bracket", Status: status}
	r.dash = &printer

	return r
}
