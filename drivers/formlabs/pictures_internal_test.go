package formlabs

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// pngBytes is a picture's first bytes: the host checks a picture, and the
// driver passes what it downloaded through as it came.
var pngBytes = []byte("\x89PNG\r\n\x1a\nnot a whole picture")

// runsServer is a Dashboard and the picture host behind its signed links, on
// one TLS server so a link is https as Formlabs' are.
type runsServer struct {
	prints   atomic.Int32
	pictures atomic.Int32
	// tokenSent is a picture request that carried an Authorization header.
	tokenSent atomic.Bool
	// plainAsked counts requests to a picture host on plain http.
	plainAsked atomic.Int32
}

func (f *runsServer) start(t *testing.T) *dashboard {
	t.Helper()

	var server *httptest.Server

	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.plainAsked.Add(1)
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(plain.Close)

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+tokenPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"token","expires_in":86400}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/prints/", func(w http.ResponseWriter, _ *http.Request) {
		f.prints.Add(1)

		_, _ = w.Write([]byte(`{"count": 2, "results": [
			{"guid": "run-b", "name": "bracket_v4", "status": "FINISHED",
			 "print_started_at": "2026-12-20T08:22:49-05:00", "print_finished_at": "2026-12-20T09:38:55-05:00",
			 "print_thumbnail": {"thumbnail": "` + server.URL + `/thumbnails/run-b.png?Signature=x&Expires=1"}},
			{"guid": "run-a", "name": "bracket_v3", "status": "ERROR",
			 "print_started_at": "2026-12-18T13:02:29-05:00",
			 "print_thumbnail": {"thumbnail": "` + plain.URL + `/run-a.png"}}]}`))
	})
	mux.HandleFunc("GET /thumbnails/{name}", func(w http.ResponseWriter, r *http.Request) {
		f.pictures.Add(1)

		if r.Header.Get("Authorization") != "" {
			f.tokenSent.Store(true)
		}

		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	})

	server = httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)

	return &dashboard{client: server.Client(), base: server.URL, clientID: "id", clientSecret: "secret", timeout: time.Second}
}

func picturesSession(t *testing.T, dash *dashboard) *Session {
	t.Helper()

	server := &switchable{}
	local := server.serve(t, "1-idle.json")

	first, err := find(t.Context(), local, examplePrinter)
	if err != nil {
		t.Fatal(err)
	}

	session := newSession(local, dash, nil, first, connectorapi.Identity{Model: Model},
		connectorapi.Set{VerbSendStateInfo: {Flag: true}}, settings{
			poll: time.Hour, dashPoll: time.Hour, grace: time.Minute,
			dashSerial: examplePrinter, discoverEvery: time.Minute,
		}, nopLogger())
	t.Cleanup(func() { _ = session.Close() })

	return session
}

// TestTheDashboardStorageListsTheNewestRuns lists the runs as read-only files
// named by run id, with the print's name to show and the time it ended.
func TestTheDashboardStorageListsTheNewestRuns(t *testing.T) {
	t.Parallel()

	fake := &runsServer{}
	session := picturesSession(t, fake.start(t))

	storages, err := session.Storages(t.Context())
	if err != nil || len(storages) != 1 || storages[0].Name != pictureStorage || !storages[0].ReadOnly {
		t.Fatalf("the storages are %+v, %v; want one read-only %s", storages, err, pictureStorage)
	}

	for range 2 {
		listing, err := session.List(t.Context(), pictureStorage)
		if err != nil {
			t.Fatal(err)
		}

		if len(listing.Entries) != 2 {
			t.Fatalf("the folder lists %+v, want two runs", listing.Entries)
		}

		newest := listing.Entries[0]
		ended := time.Date(2026, 12, 20, 14, 38, 55, 0, time.UTC).Unix()

		if newest.Path != "dashboard/run-b" || newest.DisplayName != "bracket_v4" ||
			newest.Modified != ended || !newest.ReadOnly || newest.Folder {
			t.Fatalf("the newest run lists as %+v", newest)
		}
	}

	if got := fake.prints.Load(); got != 1 {
		t.Fatalf("two listings read the runs %d times, want once inside a minute", got)
	}
}

// TestARunListsWithItsPicture downloads the picture once, without the token,
// and hands it to the host on the run's own listing.
func TestARunListsWithItsPicture(t *testing.T) {
	t.Parallel()

	fake := &runsServer{}
	session := picturesSession(t, fake.start(t))

	for range 3 {
		listing, err := session.List(t.Context(), "dashboard/run-b")
		if err != nil {
			t.Fatal(err)
		}

		if string(listing.Directory.Preview) != string(pngBytes) || listing.Directory.DisplayName != "bracket_v4" {
			t.Fatalf("the run lists as %+v", listing.Directory)
		}
	}

	if got := fake.pictures.Load(); got != 1 {
		t.Fatalf("three listings downloaded the picture %d times, want once", got)
	}

	if fake.tokenSent.Load() {
		t.Fatal("the picture request carried the Web API's token to the picture host")
	}
}

// TestALinkThatIsNotHTTPSIsNotFollowed lists the run with no picture.
func TestALinkThatIsNotHTTPSIsNotFollowed(t *testing.T) {
	t.Parallel()

	fake := &runsServer{}
	session := picturesSession(t, fake.start(t))

	listing, err := session.List(t.Context(), "dashboard/run-a")
	if err != nil {
		t.Fatal(err)
	}

	if listing.Directory.Preview != nil || fake.plainAsked.Load() != 0 {
		t.Fatalf("a plain http link was asked %d times and gave %d bytes",
			fake.plainAsked.Load(), len(listing.Directory.Preview))
	}
}

// TestAPathTheStorageDoesNotHoldIsRefused tells a missing run from a path
// that leaves the storage.
func TestAPathTheStorageDoesNotHoldIsRefused(t *testing.T) {
	t.Parallel()

	session := picturesSession(t, (&runsServer{}).start(t))

	for _, path := range []string{"dashboard/no-such-run", "dashboard/run-b/more", "elsewhere"} {
		_, err := session.List(t.Context(), path)
		if !errors.Is(err, connectorapi.ErrNothingAtPath) || !fault.HasCode(err, connectorapi.ListingRefused.Code()) {
			t.Errorf("%s: %v, want a listing refused for nothing at the path", path, err)
		}
	}

	if _, err := session.List(t.Context(), "dashboard/../etc"); !fault.HasCode(err, connectorapi.PathNotAllowed.Code()) {
		t.Errorf("a path out of the storage: %v, want PathNotAllowed", err)
	}
}

// TestADashboardPrintIsItsRun points the print's path at its run, so the
// host's picture request for the print reaches the run, and shows its name.
func TestADashboardPrintIsItsRun(t *testing.T) {
	t.Parallel()

	printer := decodePrinter(t, dashboardAnswer)
	r := load(t, oneRealPrint[1])
	r.dash = &printer

	track := tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}
	out := tree(r, track.step(r), true, true)

	for path, want := range map[string]string{
		connectorapi.JobPathPath:    `"dashboard/g-2"`,
		connectorapi.JobDisplayPath: `"bracket_v4"`,
		connectorapi.JobSizePath:    "null",
	} {
		if got := treeValue(t, out, path); got != want {
			t.Errorf("%s is %s, want %s", path, got, want)
		}
	}
}

// TestOnlyADashboardOffersTheFileReads keeps the Files tab off a printer whose
// driver has no Dashboard, because its only storage would be empty.
func TestOnlyADashboardOffersTheFileReads(t *testing.T) {
	t.Parallel()

	server := &switchable{}
	local := server.serve(t, "1-idle.json")
	endpoint := connectorapi.Endpoint{Address: local.base, Options: map[string]string{OptionPrinter: examplePrinter}}

	for name, opts := range map[string]Options{
		"without": {},
		"with":    {ClientID: "id", ClientSecret: "secret", DashboardURL: "https://dashboard.example"},
	} {
		driver := NewDriver(opts)

		session, err := driver.Connect(t.Context(), endpoint, driver.Baseline())
		if err != nil {
			t.Fatal(err)
		}

		caps, _ := session.Capabilities()
		_ = session.Close()

		want := name == "with"
		if caps.Has(connectorapi.VerbSendFileInfo) != want || caps.Has(connectorapi.VerbSendInfo) != want {
			t.Errorf("%s a Dashboard the set is %v", name, caps.Keys())
		}
	}
}

// TestARunningPrintTheAnswerLeavesOutIsFoundInTheList is the Form Studio 1 of
// 2026-12-20: the printer answer named no current run all through a print,
// and the run list named it printing. The first list answered holds only the
// print before, as a list read just before the print started does.
func TestARunningPrintTheAnswerLeavesOutIsFoundInTheList(t *testing.T) {
	t.Parallel()

	var lists atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+tokenPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"token","expires_in":86400}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"serial": "s", "printer_status": {"status": "UNKNOWN", "current_print_run": null},
			"previous_print_run": {"guid": "run-before", "name": "Untitled Project", "status": "FINISHED"}}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/prints/", func(w http.ResponseWriter, _ *http.Request) {
		before := `{"guid": "run-before", "name": "Untitled Project", "status": "FINISHED"}`
		if lists.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"results": [` + before + `]}`))

			return
		}

		_, _ = w.Write([]byte(`{"results": [{"guid": "run-now", "name": "RigMasterHands", "status": "PRINTING",
			"print_thumbnail": {"thumbnail": "https://thumbnails.example/run-now.png"}}, ` + before + `]}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	dash := &dashboard{client: server.Client(), base: server.URL, clientID: "id", clientSecret: "secret", timeout: time.Second}

	local := &switchable{}
	preform := local.serve(t, "2-printing-88min.json")

	first, err := find(t.Context(), preform, examplePrinter)
	if err != nil {
		t.Fatal(err)
	}

	session := newSession(preform, dash, nil, first, connectorapi.Identity{Model: Model},
		connectorapi.Set{VerbSendStateInfo: {Flag: true}}, settings{
			poll: 20 * time.Millisecond, dashPoll: 20 * time.Millisecond, grace: time.Minute,
			dashSerial: examplePrinter, discoverEvery: time.Minute,
		}, nopLogger())
	t.Cleanup(func() { _ = session.Close() })

	patches := until(t, session, connectorapi.JobPathPath)

	for path, want := range map[string]string{
		connectorapi.JobIDPath:      `"run-now"`,
		connectorapi.JobPathPath:    `"dashboard/run-now"`,
		connectorapi.JobDisplayPath: `"RigMasterHands"`,
	} {
		if got, _ := valueOf(t, patches, path); got != want {
			t.Errorf("%s is %s, want %s", path, got, want)
		}
	}
}

// endedRuns is the run list as a Form Studio 1 gives it once a print is over:
// the run that just ended, and one from earlier in the day.
func endedRuns(t *testing.T, extra string) []dashboardRun {
	t.Helper()

	var runs []dashboardRun
	if err := json.Unmarshal([]byte(`[
		{"guid": "run-now", "name": "RigMasterHands", "status": "FINISHED",
		 "print_finished_at": "2026-12-18T14:35:02-05:00"},`+extra+`
		{"guid": "run-before", "name": "Untitled Project", "status": "FINISHED",
		 "print_finished_at": "2026-12-18T09:38:55-05:00"}]`), &runs); err != nil {
		t.Fatal(err)
	}

	return runs
}

// replayUnnamed replays the recorded print through a driver with a Dashboard
// that never names it while it runs, so the print takes an id of its own.
func replayUnnamed(t *testing.T) (*tracker, reading) {
	t.Helper()

	track := &tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}

	var last reading
	for _, step := range oneRealPrint {
		last = load(t, step)
		track.step(last)
	}

	if track.job == nil || track.job.on() || track.job.name != "" || track.job.id == "" {
		t.Fatalf("the replay left the print as %+v, want one ended with an id and no name", track.job)
	}

	return track, last
}

// TestAPrintTheDashboardNamesAfterItsEndTakesThatName is a Form Studio 1
// print: the Web API lists its run only once it is over. The print keeps the
// id its row is filed under and takes the run's name and picture path.
func TestAPrintTheDashboardNamesAfterItsEndTakesThatName(t *testing.T) {
	t.Parallel()

	track, last := replayUnnamed(t)
	id := track.job.id

	last.at = last.at.Add(time.Minute)
	last.runs = endedRuns(t, "")
	v := track.step(last)

	if track.job.id != id {
		t.Fatalf("the print's id moved from %s to %s, which files it under another row", id, track.job.id)
	}

	out := tree(last, v, true, true)

	for path, want := range map[string]string{
		connectorapi.JobPathPath:    `"dashboard/run-now"`,
		connectorapi.JobDisplayPath: `"RigMasterHands"`,
		connectorapi.JobIDPath:      `"` + id + `"`,
	} {
		if got := treeValue(t, out, path); got != want {
			t.Errorf("%s is %s, want %s", path, got, want)
		}
	}
}

// TestTwoRunsEndingTogetherNameNeither leaves the print unnamed rather than
// guess between two runs that ended within the window.
func TestTwoRunsEndingTogetherNameNeither(t *testing.T) {
	t.Parallel()

	track, last := replayUnnamed(t)

	last.at = last.at.Add(time.Minute)
	last.runs = endedRuns(t, `
		{"guid": "run-other", "name": "Caps", "status": "ERROR",
		 "print_finished_at": "2026-12-18T14:40:00-05:00"},`)
	track.step(last)

	if track.job.name != "" || track.job.run != "" {
		t.Fatalf("two runs in the window named the print %q, run %q", track.job.name, track.job.run)
	}
}

// TestASessionNamesAnEndedPrintFromTheRunList runs the whole loop: the printer
// answer never names the print, the print takes an id of its own, and once it
// ends the run list carries the finished run, which names it.
func TestASessionNamesAnEndedPrintFromTheRunList(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+tokenPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"token","expires_in":86400}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"serial": "s", "printer_status": {"status": "UNKNOWN", "current_print_run": null}}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/prints/", func(w http.ResponseWriter, _ *http.Request) {
		finished := time.Now().UTC().Format(time.RFC3339)
		_, _ = w.Write([]byte(`{"results": [{"guid": "run-now", "name": "RigMasterHands", "status": "FINISHED",
			"print_finished_at": "` + finished + `"}]}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	dash := &dashboard{client: server.Client(), base: server.URL, clientID: "id", clientSecret: "secret", timeout: time.Second}

	local := &switchable{}
	preform := local.serve(t, "2-printing-88min.json")

	first, err := find(t.Context(), preform, examplePrinter)
	if err != nil {
		t.Fatal(err)
	}

	session := newSession(preform, dash, nil, first, connectorapi.Identity{Model: Model},
		connectorapi.Set{VerbSendStateInfo: {Flag: true}}, settings{
			poll: 20 * time.Millisecond, dashPoll: 20 * time.Millisecond, grace: time.Minute,
			dashSerial: examplePrinter, discoverEvery: time.Minute,
		}, nopLogger())
	t.Cleanup(func() { _ = session.Close() })

	// The run list has the finished run all along, so a print still on must
	// not take it: it waits for an id of its own.
	id, _ := valueOf(t, until(t, session, connectorapi.JobIDPath), connectorapi.JobIDPath)
	if id == `"run-now"` {
		t.Fatal("a print still on took a run the list says is finished")
	}

	local.use(t, "6-done.json")

	named := until(t, session, connectorapi.JobDisplayPath)
	if name, _ := valueOf(t, named, connectorapi.JobDisplayPath); name != `"RigMasterHands"` {
		t.Fatalf("the ended print is named %s, want RigMasterHands", name)
	}
}

// TestAPrintSeenEndingLateIsNamedByItsPredictedEnd covers PreFormServer going
// on with Printing after the run is over. On 2026-12-20 a print's row ended 18
// minutes after the Dashboard's end of its run, outside endedRunWindow. The
// end the printer predicted while it printed is still near the run's end.
func TestAPrintSeenEndingLateIsNamedByItsPredictedEnd(t *testing.T) {
	t.Parallel()

	track := &tracker{printer: examplePrinter, dashboard: true, wait: time.Minute}

	var last reading

	for i, step := range oneRealPrint {
		last = load(t, step)
		if i == len(oneRealPrint)-1 {
			// The recorded end was 14:37, two minutes after the run. Here the
			// printer is seen ending 40 minutes later.
			last.at = last.at.Add(40 * time.Minute)
		}

		track.step(last)
	}

	if track.job == nil || track.job.on() || track.job.name != "" {
		t.Fatalf("the replay left the print as %+v, want one ended with no name", track.job)
	}

	last.at = last.at.Add(time.Minute)
	last.runs = endedRuns(t, "")
	track.step(last)

	if track.job.name != "RigMasterHands" || track.job.run != "run-now" {
		t.Fatalf("a print seen ending late is named %q, run %q; want RigMasterHands, run-now",
			track.job.name, track.job.run)
	}
}

// TestARunFarFromBothEndsDoesNotNameThePrint keeps the predicted end from
// widening the match: a run that ended an hour from both ends names nothing.
func TestARunFarFromBothEndsDoesNotNameThePrint(t *testing.T) {
	t.Parallel()

	track, last := replayUnnamed(t)

	last.at = last.at.Add(time.Minute)
	last.runs = endedRuns(t, "")[1:]
	track.step(last)

	if track.job.name != "" {
		t.Fatalf("a run from earlier in the day named the print %q", track.job.name)
	}
}
