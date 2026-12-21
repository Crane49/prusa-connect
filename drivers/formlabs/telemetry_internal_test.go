package formlabs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// dashboardAnswer is a printer as the Web API reference shows one, with the
// fields this driver reads beside the print's name and layers.
const dashboardAnswer = `{
  "serial": "FormStudio1-ExampleDevice",
  "printer_status": {
    "status": "PRINTING",
    "current_temperature": 31.26,
    "ready_to_print": "READY_TO_PRINT_READY",
    "build_platform_contents": "BUILD_PLATFORM_CONTENTS_HAS_PARTS",
    "last_pinged_at": "2026-12-20T14:15:22Z",
    "hopper_level": -2147483648,
    "current_print_run": {
      "guid": "g-2", "name": "bracket_v4", "status": "PRINTING",
      "elapsed_duration_ms": 600000, "estimated_time_remaining_ms": 1800000
    }
  },
  "tank_status": {"tank": {
    "serial": "t-1", "material": "FLGPGR05", "layers_printed": 51234,
    "display_name": "Grey tank", "print_time_ms": 7200500, "first_fill_date": "2026-11-02T09:00:00Z"
  }},
  "cartridge_status": [
    {"cartridge_slot": "FRONT", "cartridge": {"serial": "0400000000c001", "display_name": "Grey V5", "is_empty": false}},
    {"cartridge_slot": "BACK", "cartridge": {"serial": "only-on-the-dashboard", "display_name": "Clear V5"}}
  ],
  "previous_print_run": {"guid": "g-1", "name": "bracket_v3", "status": "FINISHED",
    "print_finished_at": "2026-12-20T12:00:00Z", "volume_ml": 37.82, "layer_count": 577}
}`

func decodePrinter(t *testing.T, body string) dashboardPrinter {
	t.Helper()

	var printer dashboardPrinter
	if err := json.Unmarshal([]byte(body), &printer); err != nil {
		t.Fatalf("the answer is not readable: %v", err)
	}

	return printer
}

func treeValue(t *testing.T, tree map[string]json.RawMessage, path string) string {
	t.Helper()

	value, ok := tree[path]
	if !ok {
		t.Fatalf("%s is not in the tree", path)
	}

	return string(value)
}

// TestTheDashboardTelemetryReachesTheTree reads the fields the reference
// documents into the paths under /formlabs/.
func TestTheDashboardTelemetryReachesTheTree(t *testing.T) {
	t.Parallel()

	printer := decodePrinter(t, dashboardAnswer)
	r := load(t, oneRealPrint[1])
	r.dash = &printer

	track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}
	out := tree(r, track.step(r), true, true)

	for path, want := range map[string]string{
		temperaturePath:                         "31.3",
		buildPlatformPath:                       `"BUILD_PLATFORM_CONTENTS_HAS_PARTS"`,
		dashboardReadyPath:                      `"READY_TO_PRINT_READY"`,
		dashboardPingPath:                       `"2026-12-20T14:15:22Z"`,
		tankNamePath:                            `"Grey tank"`,
		tankPrintTimePath:                       "7201",
		tankFirstFillPath:                       `"2026-11-02T09:00:00Z"`,
		previousNamePath:                        `"bracket_v3"`,
		previousOutcomePath:                     `"finished"`,
		previousFinishedPath:                    `"2026-12-20T12:00:00Z"`,
		previousVolumePath:                      "37.8",
		previousLayersPath:                      "577",
		cartridgesRoot + "0400000000c001/slot":  `"FRONT"`,
		cartridgesRoot + "0400000000c001/name":  `"Grey V5"`,
		cartridgesRoot + "0400000000c001/empty": "false",
	} {
		if got := treeValue(t, out, path); got != want {
			t.Errorf("%s is %s, want %s", path, got, want)
		}
	}

	for path := range out {
		if strings.Contains(path, "only-on-the-dashboard") {
			t.Errorf("%s is a cartridge PreFormServer does not list", path)
		}
	}
}

// TestAFieldOfAnotherTypeCostsOnlyItself is an answer whose newer fields have
// types the reference does not promise. The print keeps its name.
func TestAFieldOfAnotherTypeCostsOnlyItself(t *testing.T) {
	t.Parallel()

	body := strings.NewReplacer(
		`"current_temperature": 31.26`, `"current_temperature": "warm"`,
		`"cartridge_status": [`, `"cartridge_status": {"x": [`,
		`"display_name": "Clear V5"}}
  ],`, `"display_name": "Clear V5"}}
  ]},`,
		`"previous_print_run": {`, `"previous_print_run": [{`,
		`"layer_count": 577}`, `"layer_count": 577}]`,
	).Replace(dashboardAnswer)

	printer := decodePrinter(t, body)
	if run := printer.PrinterStatus.CurrentPrintRun; run == nil || run.Name != "bracket_v4" {
		t.Fatalf("the print run is %+v, want bracket_v4", run)
	}

	r := load(t, oneRealPrint[1])
	r.dash = &printer

	track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}
	out := tree(r, track.step(r), true, true)

	for _, path := range []string{temperaturePath, previousNamePath, cartridgesRoot + "0400000000c001/slot"} {
		if value, ok := out[path]; ok {
			t.Errorf("%s is %s from a field of another type, want it left out", path, value)
		}
	}

	if got := treeValue(t, out, tankNamePath); got != `"Grey tank"` {
		t.Errorf("the tank name is %s, want the one beside the unreadable fields", got)
	}
}

// TestTheDashboardsElapsedTimeMeasuresAPrintFoundRunning is a server restarted
// mid-print with a Dashboard that gives no start time: the progress comes from
// the run's own elapsed time.
func TestTheDashboardsElapsedTimeMeasuresAPrintFoundRunning(t *testing.T) {
	t.Parallel()

	printer := decodePrinter(t, dashboardAnswer)

	// The first look is already mid-print, so the driver did not see it start.
	r := load(t, oneRealPrint[1])
	r.dash = &printer
	r.local.RemainingMS = new(float64)
	*r.local.RemainingMS = 1_800_000

	track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}
	v := track.step(r)

	if v.printing != 10*time.Minute {
		t.Fatalf("the print has printed %s, want the Dashboard's 10m0s", v.printing)
	}

	if v.progress != 25 {
		t.Fatalf("the progress is %d, want 25 from 10 minutes of 40", v.progress)
	}
}

// TestTheNewestEventsReachTheTree keeps five events, newest first, and cuts a
// long message.
func TestTheNewestEventsReachTheTree(t *testing.T) {
	t.Parallel()

	events := make([]dashboardEvent, 0, 7)

	for i := range 7 {
		var event dashboardEvent
		body := `{"created_at": "2026-12-20T1` + string(rune('0'+i)) + `:00:00Z", "type": "PRINT_FINISHED",
			"type_label": "Print finished", "message": "` + strings.Repeat("x", 300) + `"}`

		if err := json.Unmarshal([]byte(body), &event); err != nil {
			t.Fatal(err)
		}

		events = append([]dashboardEvent{event}, events...)
	}

	r := load(t, oneRealPrint[0])
	printer := decodePrinter(t, dashboardAnswer)
	r.dash = &printer
	r.events = events

	track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}

	var shown []treeEvent
	if err := json.Unmarshal(tree(r, track.step(r), true, true)[recentEventsPath], &shown); err != nil {
		t.Fatal(err)
	}

	if len(shown) != eventsShown || shown[0].At != "2026-12-20T16:00:00Z" {
		t.Fatalf("the tree holds %d events starting at %q, want %d from 16:00", len(shown), shown[0].At, eventsShown)
	}

	if got := len([]rune(shown[0].Message)); got != eventMaxRunes+1 {
		t.Fatalf("a message of 300 characters is %d long, want %d and the ellipsis", got, eventMaxRunes)
	}
}

// eventsServer is a Dashboard that also answers the events route, and counts
// both reads.
type eventsServer struct {
	printers atomic.Int32
	events   atomic.Int32
	query    atomic.Pointer[string]
}

func (e *eventsServer) start(t *testing.T) *dashboard {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+tokenPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"token","expires_in":86400}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/", func(w http.ResponseWriter, _ *http.Request) {
		e.printers.Add(1)
		_, _ = w.Write([]byte(dashboardAnswer))
	})
	mux.HandleFunc("GET "+eventsPath, func(w http.ResponseWriter, r *http.Request) {
		e.events.Add(1)

		query := r.URL.RawQuery
		e.query.Store(&query)

		// Oldest first, so the driver has to sort them.
		_, _ = w.Write([]byte(`{"count": 2, "next": null, "previous": null, "results": [
			{"created_at": "2026-12-20T10:00:00Z", "type_label": "Print started"},
			{"created_at": "2026-12-20T11:00:00Z", "type_label": "Print finished"}]}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &dashboard{client: server.Client(), base: server.URL, clientID: "id", clientSecret: "secret", timeout: time.Second}
}

// TestEventsAreReadOncePerEventsInterval reads the printer every Dashboard
// interval and its events only once per events interval, which is the second
// request the rate limit counts.
func TestEventsAreReadOncePerEventsInterval(t *testing.T) {
	t.Parallel()

	server := &switchable{}
	local := server.serve(t, "1-idle.json")
	fake := &eventsServer{}
	dash := fake.start(t)

	first, err := find(t.Context(), local, examplePrinter)
	if err != nil {
		t.Fatal(err)
	}

	session := newSession(local, dash, nil, first, connectorapi.Identity{Model: Model},
		connectorapi.Set{VerbSendStateInfo: {Flag: true}}, settings{
			poll: 10 * time.Millisecond, dashPoll: 10 * time.Millisecond, grace: time.Minute,
			dashSerial: examplePrinter, discoverEvery: time.Minute, eventsEvery: time.Hour,
		}, nopLogger())
	t.Cleanup(func() { _ = session.Close() })

	patches := until(t, session, recentEventsPath)

	var shown []treeEvent
	if value, _ := valueOf(t, patches, recentEventsPath); json.Unmarshal([]byte(value), &shown) != nil ||
		len(shown) != 2 || shown[0].Label != "Print finished" {
		t.Fatalf("the events are %s, want both, newest first", value)
	}

	deadline := time.Now().Add(10 * time.Second)
	for fake.printers.Load() < 5 {
		if time.Now().After(deadline) {
			t.Fatalf("the Dashboard was read %d times in 10s", fake.printers.Load())
		}

		time.Sleep(10 * time.Millisecond)
	}

	if got := fake.events.Load(); got != 1 {
		t.Fatalf("five printer reads read the events %d times, want once", got)
	}

	if query := *fake.query.Load(); !strings.Contains(query, "printer="+examplePrinter) ||
		!strings.Contains(query, "date__gt=") {
		t.Fatalf("the events were asked for with %q, want this printer and a start date", query)
	}
}

// TestARecordedDashboardAnswerReads is the answer a Form Studio 1 on firmware
// 1.1.1-3226 gave on 2026-12-20, between prints, with its names and ids
// replaced. Most readings are null or _NOT_SUPPORTED, and none of them may
// reach the tree. The print before is there, with the account's own offset.
func TestARecordedDashboardAnswerReads(t *testing.T) {
	t.Parallel()

	body, err := os.ReadFile("testdata/dashboard-printer.json")
	if err != nil {
		t.Fatal(err)
	}

	printer := decodePrinter(t, string(body))
	r := load(t, oneRealPrint[0])
	r.dash = &printer

	track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}
	out := tree(r, track.step(r), true, true)

	for path, want := range map[string]string{
		previousNamePath:     `"bracket_v3"`,
		previousOutcomePath:  `"finished"`,
		previousFinishedPath: `"2026-12-20T09:38:55-05:00"`,
	} {
		if got := treeValue(t, out, path); got != want {
			t.Errorf("%s is %s, want %s", path, got, want)
		}
	}

	for _, path := range []string{
		temperaturePath, buildPlatformPath, dashboardReadyPath, dashboardPingPath, tankNamePath, recentEventsPath,
	} {
		if value, ok := out[path]; ok {
			t.Errorf("%s is %s, from a reading the printer does not have", path, value)
		}
	}
}

// TestEventsSortByTimeAndNotByText puts an event at 10:00 in New York after
// one at 14:30 UTC, which is earlier although its text sorts later.
func TestEventsSortByTimeAndNotByText(t *testing.T) {
	t.Parallel()

	var events []dashboardEvent
	if err := json.Unmarshal([]byte(`[
		{"created_at": "2026-12-20T14:30:00Z", "type_label": "earlier"},
		{"created_at": "2026-12-20T10:00:00-05:00", "type_label": "later"}]`), &events); err != nil {
		t.Fatal(err)
	}

	if !events[1].at().After(events[0].at()) {
		t.Fatalf("10:00-05:00 reads as %s, not after %s", events[1].at(), events[0].at())
	}
}
