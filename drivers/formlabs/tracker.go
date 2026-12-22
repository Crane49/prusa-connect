package formlabs

import (
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// derivedIDRounding is the step a derived print id's finish time is rounded
// to. A restart in the middle of a print derives the id again from a fresh
// estimate, and the estimate drifts by a few percent, so a coarser step keeps
// more restarts on the same id. A step coarser than the shortest gap between
// two prints would give two prints one id.
const derivedIDRounding = 10 * time.Minute

// reading is one look at the printer.
type reading struct {
	at    time.Time
	local localDevice
	// dash is the Dashboard's last answer, nil when no Dashboard is configured
	// or its last answer is too old to trust.
	dash *dashboardPrinter
	// events is the Dashboard's recent events for the printer, newest first.
	events []dashboardEvent
	// runs is the Dashboard's newest runs, read only while a print that ended
	// waits for its name.
	runs []dashboardRun
	// website is how the website API last answered, when it is switched on.
	website webState
}

// run is the Dashboard's current print run, nil when there is none.
func (r reading) run() *dashboardRun {
	if r.dash == nil {
		return nil
	}

	return r.dash.PrinterStatus.CurrentPrintRun
}

// print is one print, from the reading that first showed it.
type print struct {
	// id is what /job/id reports. It is empty while the print waits for the
	// Dashboard to name it.
	id   string
	name string
	// run is the Dashboard's run this print is. It is the id for a print the
	// Dashboard named while it ran, and set later for one it named after.
	run string
	// endedAt is when this driver saw the print end, zero while it is on.
	endedAt time.Time
	// predictedEnd is when the last reading that had time left said the print
	// would end. PreFormServer can go on saying Printing well after the end,
	// so this is often nearer the Dashboard's end of the run than endedAt is.
	predictedEnd time.Time
	// firstSeen starts the wait for the Dashboard's id.
	firstSeen time.Time
	// observed is when this driver saw the print start, zero when the print
	// was already running when the driver first looked.
	observed time.Time
	// outcome is empty while the print is on.
	outcome connectorapi.JobOutcome
}

func (p *print) on() bool { return p != nil && p.outcome == "" }

// endedRunWindow is how far apart the Dashboard's end of a run and this
// driver's end of a print may be for the run to name the print. PreFormServer
// is read every poll interval and the Dashboard's clock is its own.
const endedRunWindow = 15 * time.Minute

// view is what one reading means for the state tree.
type view struct {
	state     connectorapi.StateName
	job       *print
	remaining time.Duration
	printing  time.Duration // zero when the start is unknown
	progress  int           // whole percent, -1 when unknown
	sameRun   bool          // the Dashboard's current run is this print
}

// tracker turns readings into states and prints. It is owned by one session
// goroutine and is not safe for concurrent use.
type tracker struct {
	printer string
	// dashboard says a Dashboard is configured, so a new print waits up to
	// wait for its real id before one is derived.
	dashboard bool
	wait      time.Duration

	seen bool
	job  *print
}

// word is a Formlabs status, sorted into what this driver acts on.
type word int

const (
	wordOther word = iota
	wordReady
	wordPrinting
	wordPaused
	wordNotReady
)

// classify sorts Formlabs' status text. Formlabs documents the text as
// human-readable and not for matching, so only the three words a Form Studio 1
// was seen to report are matched, and anything else is read by whether time
// is left on a print.
func classify(status string, remaining time.Duration) word {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "ready":
		return wordReady
	case "printing":
		return wordPrinting
	case "paused", "pausing":
		return wordPaused
	case "not ready":
		return wordNotReady
	}

	if remaining > 0 {
		return wordPrinting
	}

	return wordOther
}

// step reads one reading and answers what it means.
func (t *tracker) step(r reading) view {
	run := r.run()
	remaining := r.local.remaining()

	w := classify(r.local.Status, remaining)
	if w == wordPrinting && run.paused() {
		w = wordPaused
	}

	if w == wordOther && run.active() {
		w = wordPrinting
	}

	// A word this driver has not seen, on a printer that says it would start a
	// print now, is a printer with a clear platform.
	if ready := r.local.ReadyToPrintNow; w == wordOther && ready != nil && *ready {
		w = wordReady
	}

	firstLook := !t.seen
	t.seen = true

	var state connectorapi.StateName

	switch w {
	case wordPrinting, wordPaused:
		if !t.job.on() {
			t.begin(r, firstLook)
		}

		t.adopt(r, run)

		if remaining > 0 {
			t.job.predictedEnd = r.at.Add(remaining)
		}

		state = statePrinting

		switch {
		case run.waiting():
			state = stateAttention
		case w == wordPaused:
			state = statePaused
		}
	case wordNotReady:
		// A print that waits for an answer at the printer is not over.
		if t.job.on() && run.waiting() && run.GUID == t.job.id {
			state = stateAttention

			break
		}

		if t.job.on() {
			t.end(r, run, connectorapi.JobFinished)
		}

		state = stateAttention
		if t.job != nil {
			state = ended(t.job)
		}
	case wordReady:
		// A print that goes straight to Ready is reported as ended for one
		// reading, so its outcome is in the tree before the job is cleared.
		if t.job.on() {
			t.end(r, run, connectorapi.JobUnknown)

			state = ended(t.job)

			break
		}

		t.job = nil
		state = stateIdle
	default:
		state = stateAttention
		if t.job != nil && !t.job.on() {
			state = ended(t.job)
		}
	}

	t.nameEnded(r)

	return t.measure(r, run, state)
}

// endedNear says whether a run that ended at finished may be this print: it
// ended within endedRunWindow of the end this driver saw, or of the end the
// printer last predicted while it printed.
func (p *print) endedNear(finished time.Time) bool {
	if finished.Sub(p.endedAt).Abs() <= endedRunWindow {
		return true
	}

	return !p.predictedEnd.IsZero() && finished.Sub(p.predictedEnd).Abs() <= endedRunWindow
}

// nameEnded names a print that ended without a name, from the run that ended
// within endedRunWindow of it. A Form Studio 1 on firmware 1.1.1 names a run
// to the Web API only once it is over. The print keeps its own id, which its
// row is filed under. Two runs in the window name it with neither.
func (t *tracker) nameEnded(r reading) {
	job := t.job
	if job == nil || job.on() || job.name != "" || job.endedAt.IsZero() {
		return
	}

	var match *dashboardRun

	for i := range r.runs {
		run := &r.runs[i]
		if run.GUID == "" || run.Name == "" || run.active() {
			continue
		}

		finished, ok := run.finishedAt()
		if !ok || !job.endedNear(finished) {
			continue
		}

		if match != nil {
			return
		}

		match = run
	}

	if match != nil {
		job.name, job.run = match.Name, match.GUID
	}
}

// begin opens a print.
func (t *tracker) begin(r reading, firstLook bool) {
	job := &print{firstSeen: r.at}
	if !firstLook {
		job.observed = r.at
	}

	t.job = job
}

// adopt names the print: the Dashboard's id when it has one for the run on the
// printer, otherwise one derived when the wait for it is over.
func (t *tracker) adopt(r reading, run *dashboardRun) {
	job := t.job

	if job.id == "" && run.active() {
		job.id, job.name, job.run = run.GUID, run.Name, run.GUID

		return
	}

	if job.id != "" && job.name == "" && run.active() && run.GUID == job.id {
		job.name, job.run = run.Name, run.GUID
	}

	if job.id == "" && (!t.dashboard || r.at.Sub(job.firstSeen) >= t.wait) {
		job.id = t.derive(r.at, r.local.remaining())
	}
}

// end closes the print with the outcome the Dashboard reports for it, or with
// fallback when it reports none.
func (t *tracker) end(r reading, run *dashboardRun, fallback connectorapi.JobOutcome) {
	job := t.job
	if job.id == "" {
		job.id = t.derive(r.at, 0)
	}

	job.outcome = fallback
	job.endedAt = r.at

	if run == nil || run.GUID != job.id {
		return
	}

	// A Form Studio 1 can report a print it finished as failed, a firmware
	// fault seen on 2026-12-18, so an error ends the print as unknown rather
	// than as a failure that raises an alarm. dashboardRun.outcome holds that.
	if outcome := run.outcome(); outcome != "" {
		job.outcome = outcome
	}
}

// derive is an id for a print Formlabs did not name: the printer and the
// finish time Formlabs predicts, rounded so a restart mid-print finds it
// again. See connectorapi.JobIDRule.
func (t *tracker) derive(at time.Time, remaining time.Duration) string {
	finish := at.Add(remaining).UTC().Round(derivedIDRounding)

	return t.printer + "-" + finish.Format("20060102T1504Z")
}

// ended is the state a closed print leaves the printer in.
func ended(job *print) connectorapi.StateName {
	if job.outcome == connectorapi.JobCancelled {
		return stateStopped
	}

	return stateFinished
}

// measure adds the numbers of the print to a state.
func (t *tracker) measure(r reading, run *dashboardRun, state connectorapi.StateName) view {
	out := view{state: state, job: t.job, progress: -1}

	job := t.job
	if job == nil {
		return out
	}

	out.sameRun = run != nil && run.GUID != "" && run.GUID == job.id

	if !job.on() {
		if job.outcome == connectorapi.JobFinished {
			out.progress = 100
		}

		return out
	}

	out.remaining = r.local.remaining()
	if out.remaining == 0 && out.sameRun && run.EstimatedRemainingMS != nil && *run.EstimatedRemainingMS > 0 {
		out.remaining = time.Duration(*run.EstimatedRemainingMS * float64(time.Millisecond))
	}

	start := job.observed
	if start.IsZero() && out.sameRun {
		start = run.startedAt()
	}

	if !start.IsZero() && r.at.After(start) {
		out.printing = r.at.Sub(start)
	}

	// The Dashboard's own count, for a run whose start it did not give or
	// gave on a clock this one disagrees with.
	if elapsed, ok := run.elapsed(); ok && out.sameRun && out.printing <= 0 {
		out.printing = elapsed
	}

	switch {
	case out.sameRun && run.LayerCount != nil && *run.LayerCount > 0 && run.CurrentlyPrintingLayer != nil:
		out.progress = clampPercent(*run.CurrentlyPrintingLayer * 100 / *run.LayerCount)
	case out.printing > 0 && out.remaining > 0:
		out.progress = clampPercent(int(out.printing * 100 / (out.printing + out.remaining)))
	}

	return out
}

func clampPercent(p int) int {
	return max(0, min(100, p))
}
