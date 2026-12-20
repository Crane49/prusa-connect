package formlabs

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// The Dashboard's print runs, shown as one read-only storage so that a print's
// picture reaches the page through the host's own file listing. The printer's
// own files are not reachable: PreFormServer and the Web API offer no way to
// list them on a Form Studio 1. See ADR-20261220-372.
const (
	// pictureStorage is the storage's name, and the first segment of every
	// path on it. A run is the file dashboard/<run id>.
	pictureStorage = "dashboard"

	// runsListed is how many of the newest runs the folder lists, in one
	// request to the Web API.
	runsListed = 20
	// runsFresh is how long a read of the runs is used before it is read
	// again, so a page that lists the folder often costs one request a minute.
	runsFresh = time.Minute
	// picturesHeld bounds the pictures kept in memory. A run's picture does
	// not change, so one download serves every later request for it.
	picturesHeld = 32
)

// pictures is what the storage holds between requests. The host lists from its
// own goroutines, so everything here is guarded by mu.
type pictures struct {
	mu      sync.Mutex
	runs    []dashboardRun
	runsAt  time.Time
	held    map[string][]byte
	heldOld []string
}

// Storages reports the Dashboard storage when a Dashboard is configured.
func (s *Session) Storages(context.Context) ([]connectorapi.Storage, error) {
	if s.dash == nil {
		return []connectorapi.Storage{}, nil
	}

	return []connectorapi.Storage{{
		Mountpoint: "/" + pictureStorage,
		Name:       pictureStorage,
		Type:       "Formlabs Dashboard",
		ReadOnly:   true,
	}}, nil
}

// List answers the root, the Dashboard folder, or one run with its picture.
func (s *Session) List(ctx context.Context, path string) (connectorapi.Listing, error) {
	if err := connectorapi.RefusePathEscape(path); err != nil {
		return connectorapi.Listing{}, err
	}

	if s.dash == nil {
		return connectorapi.Listing{}, connectorapi.ErrNoFilesystem
	}

	path = strings.Trim(path, "/")

	switch {
	case path == "":
		return connectorapi.Listing{
			Directory: connectorapi.File{Folder: true, ReadOnly: true},
			Entries:   []connectorapi.File{folderEntry()},
		}, nil
	case path == pictureStorage:
		runs, err := s.recentRuns(ctx, runsFresh)
		if err != nil {
			return connectorapi.Listing{}, refused(path, err)
		}

		entries := make([]connectorapi.File, 0, len(runs))
		for _, run := range runs {
			if run.GUID != "" {
				entries = append(entries, runFile(run))
			}
		}

		return connectorapi.Listing{Directory: folderEntry(), Entries: entries}, nil
	}

	id, ok := strings.CutPrefix(path, pictureStorage+"/")
	if !ok || id == "" || strings.Contains(id, "/") {
		return connectorapi.Listing{}, nothingAt(path)
	}

	run, found, err := s.runByID(ctx, id)
	if err != nil {
		return connectorapi.Listing{}, refused(path, err)
	}

	if !found {
		return connectorapi.Listing{}, nothingAt(path)
	}

	file := runFile(run)
	// A run whose picture does not download is still listed, with no picture,
	// so the host answers that it carries none and does not fail the page.
	file.Preview = s.picture(ctx, run)

	return connectorapi.Listing{Directory: file}, nil
}

// runByID finds a run among the two the printer answer names, and then among
// the newest runs.
func (s *Session) runByID(ctx context.Context, id string) (dashboardRun, bool, error) {
	if snap := s.dashLast.Load(); snap != nil && snap.ok {
		if run := snap.printer.PrinterStatus.CurrentPrintRun; run != nil && run.GUID == id {
			return *run, true, nil
		}

		if run, ok := snap.printer.PreviousPrintRun.get(); ok && run.GUID == id {
			return run, true, nil
		}
	}

	runs, err := s.recentRuns(ctx, runsFresh)
	if err != nil {
		return dashboardRun{}, false, err
	}

	for _, run := range runs {
		if run.GUID == id {
			return run, true, nil
		}
	}

	return dashboardRun{}, false, nil
}

// recentRuns is the newest runs, read again once fresh has passed.
func (s *Session) recentRuns(ctx context.Context, fresh time.Duration) ([]dashboardRun, error) {
	s.pics.mu.Lock()
	defer s.pics.mu.Unlock()

	if s.pics.runs != nil && time.Since(s.pics.runsAt) < fresh {
		return s.pics.runs, nil
	}

	runs, err := s.dash.prints(ctx, s.settings.dashSerial, runsListed)
	if err != nil {
		return nil, err
	}

	if runs == nil {
		runs = []dashboardRun{}
	}

	s.pics.runs, s.pics.runsAt = runs, time.Now()

	return runs, nil
}

// picture is the run's picture, downloaded once and then held. Nil is a run
// with no picture, or one whose download failed, which is asked again later.
func (s *Session) picture(ctx context.Context, run dashboardRun) []byte {
	s.pics.mu.Lock()
	held, ok := s.pics.held[run.GUID]
	s.pics.mu.Unlock()

	if ok {
		return held
	}

	thumb, ok := run.Thumbnail.get()
	if !ok || thumb.URL == "" {
		return nil
	}

	body, err := s.dash.picture(ctx, thumb.URL)
	if err != nil {
		s.log.DebugContext(ctx, "a Formlabs print picture did not download", "run", run.GUID, "error", err.Error())

		return nil
	}

	s.pics.mu.Lock()
	defer s.pics.mu.Unlock()

	if s.pics.held == nil {
		s.pics.held = map[string][]byte{}
	}

	if _, again := s.pics.held[run.GUID]; !again {
		s.pics.heldOld = append(s.pics.heldOld, run.GUID)
	}

	s.pics.held[run.GUID] = body

	for len(s.pics.heldOld) > picturesHeld {
		delete(s.pics.held, s.pics.heldOld[0])
		s.pics.heldOld = s.pics.heldOld[1:]
	}

	return body
}

func folderEntry() connectorapi.File {
	return connectorapi.File{Path: pictureStorage, Name: pictureStorage, Folder: true, ReadOnly: true}
}

// runFile is one run as a file. Its time is when the run ended, or when it
// started for a run still on the printer, so a later run sorts later.
func runFile(run dashboardRun) connectorapi.File {
	file := connectorapi.File{
		Path:        pictureStorage + "/" + run.GUID,
		Name:        run.GUID,
		DisplayName: run.Name,
		ReadOnly:    true,
	}

	when := run.startedAt()
	if finished, ok := run.PrintFinishedAt.get(); ok {
		if at, err := time.Parse(time.RFC3339Nano, finished); err == nil {
			when = at
		}
	}

	if !when.IsZero() {
		file.Modified = when.Unix()
	}

	return file
}

func refused(path string, err error) error {
	return connectorapi.ListingRefused.
		New("the Formlabs Dashboard did not list its print runs").
		With(
			fault.StringParam("path", path),
			fault.StringParam("machine_reason", "DASHBOARD_UNREACHABLE"),
			fault.StringParam("reason", err.Error()),
		).
		Wrap(errors.Join(connectorapi.ErrListingRefused, err))
}

func nothingAt(path string) error {
	return connectorapi.ListingRefused.
		New("the Formlabs Dashboard has no print run at that path").
		With(
			fault.StringParam("path", path),
			fault.StringParam("machine_reason", "NO_SUCH_RUN"),
			fault.StringParam("reason", ""),
		).
		Wrap(errors.Join(connectorapi.ErrListingRefused, connectorapi.ErrNothingAtPath))
}

// withRunningRun fills in the run on the printer when the printer answer leaves
// it out. A Form Studio 1 on firmware 1.1.1 answered current_print_run null
// all through a print on 2026-12-20, while the Web API listed that run as
// printing. Without it the print has no name, no run id and so no picture.
//
// It is asked only while PreFormServer says a print is on. A list that holds
// no running run is read again at once, because a print that has just started
// is not in a list read before it, and the tracker gives up waiting for the
// Dashboard's id after two Dashboard intervals.
func (s *Session) withRunningRun(ctx context.Context, printer dashboardPrinter) dashboardPrinter {
	current := printer.PrinterStatus.CurrentPrintRun
	if current != nil {
		if thumb, ok := current.Thumbnail.get(); ok && thumb.URL != "" {
			return printer
		}
	}

	runs, err := s.recentRuns(ctx, runsFresh)
	if err == nil && runningRun(runs) == nil {
		runs, err = s.recentRuns(ctx, 0)
	}

	if err != nil {
		return printer
	}

	running := runningRun(runs)
	if running == nil {
		return printer
	}

	switch {
	case current == nil:
		run := *running
		printer.PrinterStatus.CurrentPrintRun = &run
	case current.GUID == running.GUID:
		// The same run, from the answer that carries its picture.
		run := *current
		run.Thumbnail = running.Thumbnail
		printer.PrinterStatus.CurrentPrintRun = &run
	}

	return printer
}

// runningRun is the newest run that is still on the printer, or nil.
func runningRun(runs []dashboardRun) *dashboardRun {
	for i := range runs {
		if runs[i].active() {
			return &runs[i]
		}
	}

	return nil
}
