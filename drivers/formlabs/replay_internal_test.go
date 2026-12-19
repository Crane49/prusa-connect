package formlabs

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// recorded is one PreFormServer list read from a Form Studio 1 on 2026-12-18,
// at the time it was read, US Eastern. The print ran from about 13:00 to
// 14:36 and the platform was still in the printer at 14:37.
type recorded struct {
	fixture string
	at      string
}

//nolint:gochecknoglobals // a fixed transcript, read-only.
var oneRealPrint = []recorded{
	{"1-idle.json", "12:37:35"},
	{"2-printing-88min.json", "13:04:13"},
	{"3-printing-61min.json", "13:31:51"},
	{"4-printing-35min.json", "13:58:45"},
	{"5-printing-6min.json", "14:30:12"},
	{"6-done.json", "14:37:07"},
}

const examplePrinter = "FormStudio1-ExampleDevice"

func load(t *testing.T, step recorded) reading {
	t.Helper()

	body, err := os.ReadFile("testdata/" + step.fixture)
	if err != nil {
		t.Fatal(err)
	}

	var list deviceList
	if err = json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}

	device, err := pick(list, examplePrinter)
	if err != nil {
		t.Fatal(err)
	}

	eastern := time.FixedZone("EST", -5*60*60)

	at, err := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-18 "+step.at, eastern)
	if err != nil {
		t.Fatal(err)
	}

	return reading{at: at, local: device}
}

// TestTheRecordedPrintReadsAsOnePrint replays the six readings of one real
// print, local API only, as a driver that was running before it started.
func TestTheRecordedPrintReadsAsOnePrint(t *testing.T) {
	t.Parallel()

	track := tracker{printer: examplePrinter}

	want := []struct {
		state    connectorapi.StateName
		progress int // -1 for none
		outcome  connectorapi.JobOutcome
		left     time.Duration
	}{
		{stateReady, -1, "", 0},
		// The driver saw the print start at 13:04:13, so it has no elapsed
		// time yet and no progress.
		{statePrinting, -1, "", 87*time.Minute + 49*time.Second},
		{statePrinting, 31, "", 60*time.Minute + 50*time.Second},
		{statePrinting, 60, "", 35*time.Minute + 12*time.Second},
		{statePrinting, 93, "", 6*time.Minute + 1*time.Second},
		{stateFinished, 100, connectorapi.JobFinished, 0},
	}

	var id string

	for index, step := range oneRealPrint {
		v := track.step(load(t, step))
		expect := want[index]

		if v.state != expect.state {
			t.Fatalf("%s: the state is %s, want %s", step.at, v.state, expect.state)
		}

		if v.progress != expect.progress {
			t.Errorf("%s: the progress is %d, want %d", step.at, v.progress, expect.progress)
		}

		if v.remaining.Round(time.Second) != expect.left {
			t.Errorf("%s: the time left is %s, want %s", step.at, v.remaining.Round(time.Second), expect.left)
		}

		if v.job == nil {
			if expect.state != stateReady {
				t.Fatalf("%s: no print, in state %s", step.at, v.state)
			}

			continue
		}

		if v.job.outcome != expect.outcome {
			t.Errorf("%s: the outcome is %q, want %q", step.at, v.job.outcome, expect.outcome)
		}

		if id == "" {
			id = v.job.id
		}

		if v.job.id != id {
			t.Fatalf("%s: the print changed id from %s to %s, which a host reads as a second print",
				step.at, id, v.job.id)
		}
	}

	// 13:04:13 plus 87 minutes 49 is 14:32:02 Eastern, 19:32 UTC, which
	// rounds to 19:30.
	if want := examplePrinter + "-20261218T1930Z"; id != want {
		t.Fatalf("the derived id is %s, want %s", id, want)
	}

	// The platform comes out and the printer reports Ready: the print is
	// cleared and the printer is free.
	cleared := load(t, oneRealPrint[0])
	cleared.at = cleared.at.Add(2 * time.Hour)

	if v := track.step(cleared); v.state != stateReady || v.job != nil {
		t.Fatalf("after the platform came out the state is %s with print %v, want READY and none", v.state, v.job)
	}
}

// TestARestartMidPrintKeepsTheDerivedID is the promise connectorapi.JobIDRule
// asks of a derived id, checked against the drift of the real estimate: a
// driver that starts at any of the middle readings derives the id the first
// one did, except at the last, six minutes from the end.
func TestARestartMidPrintKeepsTheDerivedID(t *testing.T) {
	t.Parallel()

	first := tracker{printer: examplePrinter}
	want := first.step(load(t, oneRealPrint[1])).job.id

	for _, step := range oneRealPrint[2:4] {
		restarted := tracker{printer: examplePrinter}

		v := restarted.step(load(t, step))
		if v.job == nil || v.job.id != want {
			t.Errorf("a restart at %s derives %v, want %s", step.at, v.job, want)
		}

		if v.progress != -1 {
			t.Errorf("a restart at %s reports %d%% with no start to measure from", step.at, v.progress)
		}
	}
}

// TestADashboardNamesThePrint replays the print with a Dashboard that knows
// the run: its id, its name and its layers win over the derived ones, and an
// error the firmware reported at the end does not become a failed print.
func TestADashboardNamesThePrint(t *testing.T) {
	t.Parallel()

	layers, layer := 1200, 0
	remaining := 0.0
	run := &dashboardRun{
		GUID: "8a0c7a3e-0000-4000-8000-000000000001", Name: "bracket_v3",
		Status: "PRINTING", LayerCount: &layers, CurrentlyPrintingLayer: &layer,
		EstimatedRemainingMS: &remaining, PrintStartedAt: "2026-12-18T17:58:00Z",
	}

	printer := &dashboardPrinter{Serial: examplePrinter}
	printer.PrinterStatus.Status = "PRINTING"
	printer.PrinterStatus.CurrentPrintRun = run

	track := tracker{printer: examplePrinter, dashboard: true, wait: 2 * time.Minute}

	idle := load(t, oneRealPrint[0])
	if v := track.step(idle); v.state != stateReady {
		t.Fatalf("idle reads as %s", v.state)
	}

	printing := load(t, oneRealPrint[1])
	printing.dash = printer
	layer = 300

	v := track.step(printing)
	if v.job == nil || v.job.id != run.GUID || v.job.name != "bracket_v3" {
		t.Fatalf("the print is %+v, want the Dashboard's id and name", v.job)
	}

	if v.progress != 25 {
		t.Fatalf("the progress is %d, want 25 from layer 300 of 1200", v.progress)
	}

	run.Status = runError
	done := load(t, oneRealPrint[5])
	done.dash = printer

	v = track.step(done)
	if v.state != stateFinished || v.job.outcome != connectorapi.JobUnknown {
		t.Fatalf("a print the firmware called an error reads as %s %q, want FINISHED and unknown",
			v.state, v.job.outcome)
	}
}

// TestAPrintWaitsForTheDashboardThenDerives covers a Dashboard that does not
// answer: the print has no id for the wait, then a derived one.
func TestAPrintWaitsForTheDashboardThenDerives(t *testing.T) {
	t.Parallel()

	track := tracker{printer: examplePrinter, dashboard: true, wait: 2 * time.Minute}
	track.step(load(t, oneRealPrint[0]))

	start := load(t, oneRealPrint[1])
	if v := track.step(start); v.job == nil || v.job.id != "" {
		t.Fatalf("a print with the Dashboard unanswered has id %v, want none yet", v.job)
	}

	later := start
	later.at = start.at.Add(2 * time.Minute)

	if v := track.step(later); v.job.id != examplePrinter+"-20261218T1930Z" {
		t.Fatalf("after the wait the id is %q, want the derived one", v.job.id)
	}
}

// TestClassify pins the three words a Form Studio 1 was seen to report, and
// the fallback for any other.
func TestClassify(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		status    string
		remaining time.Duration
		want      word
	}{
		{"Ready", 0, wordReady},
		{"Printing", time.Hour, wordPrinting},
		{"Not ready", 0, wordNotReady},
		{" not READY ", 0, wordNotReady},
		{"Paused", time.Hour, wordPaused},
		{"Filling", time.Hour, wordPrinting},
		{"Filling", 0, wordOther},
		{"", 0, wordOther},
	} {
		if got := classify(test.status, test.remaining); got != test.want {
			t.Errorf("classify(%q, %s) = %d, want %d", test.status, test.remaining, got, test.want)
		}
	}
}
