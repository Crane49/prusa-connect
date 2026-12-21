package formlabs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// patchBacklog bounds how many patches may wait for the host to read them.
const patchBacklog = 64

// eventsWindow is how far back the Dashboard's events are read.
const eventsWindow = 24 * time.Hour

// settings is what one session runs by. The driver fills it from its config
// block and the endpoint.
type settings struct {
	poll          time.Duration
	dashPoll      time.Duration
	grace         time.Duration
	dashSerial    string
	discoverEvery time.Duration
	// eventsEvery is how often the Dashboard's events are read. Zero reads none.
	eventsEvery time.Duration
}

// dashSnapshot is the Dashboard's last answer about this printer.
type dashSnapshot struct {
	at      time.Time
	printer dashboardPrinter
	ok      bool
	// events is the last events read that succeeded, newest first. A failed
	// read keeps the one before it.
	events []dashboardEvent
	// runs is the newest runs, read while a print that ended waits for its
	// name.
	runs []dashboardRun
}

// Session is one Formlabs printer, read through PreFormServer every poll
// interval and through the Dashboard, when it is configured, every Dashboard
// interval.
//
// One goroutine, run, owns the tracker and the tree. Do and the Dashboard
// goroutine reach it only through channels and one atomic pointer.
type Session struct {
	identity connectorapi.Identity
	caps     connectorapi.Set
	// firmware is the version Connect read. The identity cannot change inside
	// a session, so a printer reporting another one ends it. See moved.
	firmware string

	local preform
	dash  *dashboard
	// web is the website login, nil unless website_api is on.
	web      *website
	printer  string
	settings settings
	log      *slog.Logger

	patches  chan connectorapi.StatePatch
	readings chan localDevice
	dashNow  chan struct{}
	// dashFresh tells run the Dashboard has answered, so a print waiting for
	// its id takes it now and not at the next poll.
	dashFresh chan struct{}
	dashLast  atomic.Pointer[dashSnapshot]
	dropped   atomic.Uint64

	cancel    context.CancelFunc
	done      chan struct{}
	closeOnce sync.Once

	// pics is the Dashboard storage's held runs and pictures.
	pics pictures
	// printing is whether PreFormServer last said a print is on, for the
	// Dashboard loop, which looks for the running run only then.
	printing atomic.Bool
	// naming is whether a print that ended waits for its name, for the
	// Dashboard loop, which reads the runs for it only then.
	naming atomic.Bool
	// webState is the website API's last answer: webUnknown before the first
	// read, then webAnswered or webFailed.
	webState atomic.Int32

	// Owned by run.
	tracker  tracker
	tree     map[string]json.RawMessage
	failFrom time.Time
	lastFind time.Time
}

var (
	_ connectorapi.Session       = (*Session)(nil)
	_ connectorapi.Filesystem    = (*Session)(nil)
	_ connectorapi.Outbound      = (*Driver)(nil)
	_ connectorapi.ShipsProfiles = (*Driver)(nil)
)

// newSession starts reading the printer. first is the reading Connect took,
// which becomes the first state the host sees.
func newSession(
	local preform, dash *dashboard, web *website, first localDevice, identity connectorapi.Identity,
	caps connectorapi.Set, set settings, log *slog.Logger,
) *Session {
	ctx, cancel := context.WithCancel(context.Background())

	s := &Session{
		identity:  identity,
		caps:      caps,
		firmware:  first.FirmwareVersion,
		local:     local,
		dash:      dash,
		web:       web,
		printer:   first.ID,
		settings:  set,
		log:       log.With("printer", first.ID),
		patches:   make(chan connectorapi.StatePatch, patchBacklog),
		readings:  make(chan localDevice),
		dashNow:   make(chan struct{}, 1),
		dashFresh: make(chan struct{}, 1),
		cancel:    cancel,
		done:      make(chan struct{}),
		tracker: tracker{
			printer:   first.ID,
			dashboard: dash != nil,
			wait:      2 * set.dashPoll,
		},
		tree: map[string]json.RawMessage{},
	}

	if dash != nil {
		go s.dashboardLoop(ctx)
	}

	go s.run(ctx, first)

	return s
}

// Identity is what PreFormServer said the printer is.
func (s *Session) Identity() connectorapi.Identity { return s.identity }

// Capabilities is the resolved set, copied, and its epoch, which never moves.
func (s *Session) Capabilities() (connectorapi.Set, uint64) { return s.caps.Clone(), 1 }

// State is the update channel of the state tree. It closes when the session
// does.
func (s *Session) State() <-chan connectorapi.StatePatch { return s.patches }

// Dropped is how many patches were dropped because the host fell behind.
func (s *Session) Dropped() uint64 { return s.dropped.Load() }

// Do carries out the one verb this driver has, the status read: it asks
// PreFormServer at once instead of at the next poll, and the answer reaches
// the tree before Do returns.
func (s *Session) Do(ctx context.Context, cmd connectorapi.Command) (connectorapi.Result, error) {
	if !s.caps.Has(cmd.Verb) || cmd.Verb != VerbSendStateInfo {
		return connectorapi.Result{}, connectorapi.CapabilityNotSupported.
			New("the printer does not have that capability").
			With(fault.StringParam("verb", cmd.Verb.String()))
	}

	if err := ctx.Err(); err != nil {
		return connectorapi.Result{}, err
	}

	list, err := s.local.list(ctx)
	if err != nil {
		return connectorapi.Result{}, err
	}

	device, err := pick(list, s.printer)
	if err != nil {
		return connectorapi.Result{}, err
	}

	select {
	case s.readings <- device:
		return connectorapi.Result{OK: true}, nil
	case <-ctx.Done():
		return connectorapi.Result{}, ctx.Err()
	case <-s.done:
		return connectorapi.Result{}, errors.New("formlabs: the session is closed")
	}
}

// Close ends the session. It is safe to call more than once.
func (s *Session) Close() error {
	s.closeOnce.Do(s.cancel)

	return nil
}

// run is the session's one owner goroutine. It ends when Close cancels ctx or
// when poll answers false, and closing the patch channel is how the host learns
// the printer is gone.
func (s *Session) run(ctx context.Context, first localDevice) {
	defer close(s.patches)
	defer close(s.done)

	s.apply(first)

	ticker := time.NewTicker(s.settings.poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case device := <-s.readings:
			s.apply(device)
		case <-s.dashFresh:
			// A print found already running, as after a restart, shows nothing
			// until it has an id, and with a Dashboard the id is the Dashboard's.
			if !s.tracker.job.on() || s.tracker.job.id != "" {
				continue
			}

			if !s.poll(ctx) {
				return
			}
		case <-ticker.C:
			if !s.poll(ctx) {
				return
			}
		}
	}
}

// poll reads PreFormServer once. It answers false when the session should
// end: the printer has been out of reach for longer than the grace period, or
// it reports other firmware.
//
// A failure inside the grace period changes nothing in the tree: a state of
// UNKNOWN would close the print on the host, and one missed answer is not the
// end of a print.
func (s *Session) poll(ctx context.Context) bool {
	device, err := s.read(ctx)
	if err == nil {
		s.failFrom = time.Time{}
		s.apply(device)

		if s.moved(device) {
			s.log.InfoContext(ctx, "the Formlabs printer reports other firmware, so its session ends and it is dialled again",
				"was", s.firmware, "now", device.FirmwareVersion)

			return false
		}

		return true
	}

	if ctx.Err() != nil {
		return false
	}

	now := time.Now()
	if s.failFrom.IsZero() {
		s.failFrom = now

		s.log.WarnContext(ctx, "the Formlabs printer did not answer", "error", err.Error())
	}

	if now.Sub(s.failFrom) < s.settings.grace {
		return true
	}

	s.log.WarnContext(ctx, "the Formlabs printer has not answered for a while, so its session ends",
		"for", now.Sub(s.failFrom).Round(time.Second).String())

	return false
}

// moved says whether the printer runs firmware other than the version Connect
// read. Ending the session is how the host learns the new one: it dials again,
// and Connect reads it. A print still on the platform keeps the session, so
// its outcome reaches the host first.
func (s *Session) moved(device localDevice) bool {
	return device.FirmwareVersion != "" && device.FirmwareVersion != s.firmware && !s.tracker.job.on()
}

// read lists the printers and finds this one. A printer PreFormServer has
// lost, which it does when it restarts, is searched for at most once per
// discoverEvery.
func (s *Session) read(ctx context.Context) (localDevice, error) {
	list, err := s.local.list(ctx)
	if err != nil {
		return localDevice{}, err
	}

	device, err := pick(list, s.printer)
	if err == nil && device.IsConnected {
		return device, nil
	}

	if err == nil {
		err = PrinterNotFound.New("PreFormServer lists " + s.printer + " as not connected").
			With(fault.StringParam("printer", s.printer))
	}

	if time.Since(s.lastFind) >= s.settings.discoverEvery {
		s.lastFind = time.Now()

		if findErr := s.local.discover(ctx); findErr != nil {
			return localDevice{}, errors.Join(err, findErr)
		}

		// The search is over, so a printer it found is listed now.
		if list, err = s.local.list(ctx); err != nil {
			return localDevice{}, err
		}

		if device, err = pick(list, s.printer); err == nil && device.IsConnected {
			return device, nil
		}
	}

	return localDevice{}, err
}

// apply turns one reading into patches.
func (s *Session) apply(device localDevice) {
	r := reading{at: time.Now(), local: device, website: webState(s.webState.Load())}

	configured := s.dash != nil
	reachable := false

	if snap := s.dashLast.Load(); snap != nil {
		reachable = snap.ok

		if snap.ok && r.at.Sub(snap.at) <= 3*s.settings.dashPoll {
			printer := snap.printer
			r.dash = &printer
			r.events = snap.events
			r.runs = snap.runs
		}
	}

	wasOn := s.tracker.job.on()
	v := s.tracker.step(r)
	s.printing.Store(s.tracker.job.on())
	job := s.tracker.job
	s.naming.Store(configured && job != nil && !job.on() && job.name == "")

	if configured && !wasOn && s.tracker.job.on() && s.tracker.job.id == "" {
		// A print the Dashboard has not named yet: ask it now rather than at
		// its next interval, so the print takes its real id early.
		select {
		case s.dashNow <- struct{}{}:
		default:
		}
	}

	after := tree(r, v, configured, reachable)
	for _, patch := range diff(s.tree, after) {
		s.report(patch)
	}

	s.tree = after
}

// report hands one patch to the host. A host that falls behind loses the
// oldest patch and not the newest, which is connectorapi.Session.State's rule.
func (s *Session) report(patch connectorapi.StatePatch) {
	select {
	case s.patches <- patch:
		return
	default:
	}

	select {
	case <-s.patches:
		s.dropped.Add(1)
	default:
	}

	select {
	case s.patches <- patch:
	default:
		s.dropped.Add(1)
	}
}

// dashboardLoop asks the Dashboard about the printer every Dashboard interval,
// and at once when run asks, until ctx ends. Every events interval it also
// reads the printer's events of the last eventsWindow.
func (s *Session) dashboardLoop(ctx context.Context) {
	ticker := time.NewTicker(s.settings.dashPoll)
	defer ticker.Stop()

	logged, eventsLogged := false, false

	var (
		events   []dashboardEvent
		eventsAt time.Time
	)

	for {
		printer, err := s.dash.printer(ctx, s.settings.dashSerial)

		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			s.dashLast.Store(&dashSnapshot{at: time.Now(), events: events})

			if !logged {
				s.log.WarnContext(ctx, "the Formlabs Dashboard did not answer", "error", err.Error())
				logged = true
			}
		default:
			logged = false

			if s.settings.eventsEvery > 0 && time.Since(eventsAt) >= s.settings.eventsEvery {
				// A failed read waits the whole interval too, so a refusal is
				// not asked again every Dashboard interval.
				eventsAt = time.Now()

				got, eventsErr := s.dash.events(ctx, s.settings.dashSerial, eventsAt.Add(-eventsWindow))

				switch {
				case eventsErr == nil:
					events, eventsLogged = got, false
				case ctx.Err() != nil:
					return
				case !eventsLogged:
					s.log.WarnContext(ctx, "the Formlabs Dashboard did not answer for events", "error", eventsErr.Error())
					eventsLogged = true
				}
			}

			if s.printing.Load() {
				printer = s.withRunningRun(ctx, printer)
				printer = s.withWebsiteRun(ctx, printer)
			}

			// A run is listed only once it is over, so the list is read again
			// each Dashboard interval while an ended print waits for it.
			var runs []dashboardRun
			if s.naming.Load() {
				runs, _ = s.recentRuns(ctx, s.settings.dashPoll)
			}

			s.dashLast.Store(&dashSnapshot{at: time.Now(), printer: printer, ok: true, events: events, runs: runs})

			select {
			case s.dashFresh <- struct{}{}:
			default:
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.dashNow:
		}
	}
}
