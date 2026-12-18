package app

// The start command of a print from a storage, from the moment the print is
// accepted until the printer has answered it.
//
// A print from a storage is two steps: the file is relayed to the printer and
// then the start command is sent. The caller is answered between them, often
// minutes before the second one. A start that only lived in memory would be
// lost with a process that stopped in that gap, leaving the file on an idle
// printer and the caller with nothing to say the print will never begin.
//
// So the start command's id is minted, and its requested frame published, when
// the print is accepted. The frame is written to the store as it is published,
// so the record of the start exists for as long as the print does, and it is
// closed exactly once:
//
//   - by the command itself, when the start is sent and the printer answers
//   - as failed, with the transfer's own code, when the file never arrives
//   - as failed with core.printer/SESSION_ENDED, when a shutdown comes before
//     the start was sent. A shutdown first waits up to startDrainBudget for a
//     start whose file has already arrived, so a print seconds from beginning
//     still begins
//   - by the restart sweep, as server_restarted, when the process stopped
//     without a shutdown. See closeOpenCommands
//
// Nothing is started late after a restart. The session that would carry the
// command is gone, and whether the bed is still clear or another print has
// begun is something only a person or the caller can judge. The caller is told
// on device.command.settled and decides.

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// startDrainBudget is how long a shutdown waits for start commands whose file
// has already reached the printer. A start still waiting for its file is not
// waited for: a transfer can run for an hour.
const startDrainBudget = 10 * time.Second

// The stages of one reserved start.
const (
	// startRelaying is a start whose file is still on its way.
	startRelaying = iota
	// startArrived is a start whose file has reached the printer.
	startArrived
	// startDispatched is a start whose command is with the printer.
	startDispatched
)

// reservedStart is the start command of one accepted print.
type reservedStart struct {
	commandID string
	device    string
	path      string
	// transfer and stage are guarded by the register's lock.
	transfer string
	stage    int
}

// reservedStarts is every start command this process accepted and has not
// closed, and the id of every command this process requested and has not
// settled.
type reservedStarts struct {
	mu   sync.Mutex
	open map[string]*reservedStart
	// requested is every command, a start or not, whose requested frame this
	// process published and whose settled frame it has not yet written. The
	// restart sweep leaves these open, because they are this run's.
	requested map[string]struct{}
	// closing is set once a shutdown has given up waiting. A start not yet
	// sent by then is recorded as dropped and is never sent.
	closing bool
	// changed is closed and replaced on every change, so a shutdown waiting
	// for the starts to settle wakes without polling.
	changed chan struct{}
	// budget is startDrainBudget, a field so a case can shorten it.
	budget time.Duration
}

// newReservedStarts returns an empty register.
func newReservedStarts() *reservedStarts {
	return &reservedStarts{
		open:      map[string]*reservedStart{},
		requested: map[string]struct{}{},
		changed:   make(chan struct{}),
		budget:    startDrainBudget,
	}
}

// signal wakes whoever waits on a change. The caller holds the lock.
func (r *reservedStarts) signal() {
	close(r.changed)
	r.changed = make(chan struct{})
}

// reserve files the start command of a print that was just accepted. It
// answers nil once a shutdown has begun: the command then runs, or fails, the
// way any other command does.
func (r *reservedStarts) reserve(commandID, device, path string) *reservedStart {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closing {
		return nil
	}

	start := &reservedStart{commandID: commandID, device: device, path: path}
	r.open[commandID] = start

	return start
}

// relaying names the transfer that carries a start's file.
func (r *reservedStarts) relaying(start *reservedStart, transfer string) {
	if start == nil {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	start.transfer = transfer
}

// arrived records that a transfer finished, for the start it carries a file
// for.
func (r *reservedStarts) arrived(transfer string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, start := range r.open {
		if start.transfer == transfer && start.stage == startRelaying {
			start.stage = startArrived
			r.signal()

			return
		}
	}
}

// dispatch takes a start out of the reach of a shutdown, just before its
// command is sent. It answers false for a start a shutdown already recorded as
// dropped, which must then not be sent.
func (r *reservedStarts) dispatch(start *reservedStart) bool {
	if start == nil {
		return true
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, open := r.open[start.commandID]; !open || r.closing {
		return false
	}

	start.stage = startDispatched
	r.signal()

	return true
}

// request records a command whose requested frame is being published.
func (r *reservedStarts) request(commandID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.requested[commandID] = struct{}{}
}

// holds reports whether this process requested the command and has not
// settled it.
func (r *reservedStarts) holds(commandID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	_, held := r.requested[commandID]

	return held
}

// forget ends a settled command's place in requested.
func (r *reservedStarts) forget(commandID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.requested, commandID)
}

// settle removes one start, and reports whether it was still open: true means
// the caller is the one that closes its record.
func (r *reservedStarts) settle(commandID string) bool {
	if commandID == "" {
		return false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, open := r.open[commandID]; !open {
		return false
	}

	delete(r.open, commandID)
	r.signal()

	return true
}

// drain waits up to the budget for every start whose file has arrived to be
// sent and answered, then refuses every later dispatch and hands back the
// starts that were never sent, for the caller to record as dropped.
func (r *reservedStarts) drain() []*reservedStart {
	timer := time.NewTimer(r.budget)
	defer timer.Stop()

	r.mu.Lock()

	for r.near() {
		wait := r.changed
		r.mu.Unlock()

		expired := false

		select {
		case <-wait:
		case <-timer.C:
			expired = true
		}

		r.mu.Lock()

		if expired {
			break
		}
	}

	r.closing = true

	dropped := make([]*reservedStart, 0, len(r.open))

	for id, start := range r.open {
		if start.stage == startDispatched {
			// Its command is with the printer, and the command closes its
			// record whichever way it ends.
			continue
		}

		dropped = append(dropped, start)
		delete(r.open, id)
	}

	r.mu.Unlock()

	return dropped
}

// near reports whether any start's file has arrived and its command has not
// been answered yet. The caller holds the lock.
func (r *reservedStarts) near() bool {
	for _, start := range r.open {
		if start.stage != startRelaying {
			return true
		}
	}

	return false
}

// startCommand is the start command of one print: the path the file is at,
// and the start arguments the caller gave, which name no path.
func startCommand(path string, extra map[string]string) httpapi.PrinterCommand {
	args := make(map[string]string, len(extra)+1)
	maps.Copy(args, extra)
	args[httpapi.StartPrintPathArgument] = path

	return httpapi.PrinterCommand{Verb: httpapi.StartPrintVerb, Args: args}
}

// acceptsStartArgs refuses a print whose start arguments the printer's
// capabilities do not take, before the file is sent. The start command would
// be refused for them anyway, but only once the file had been relayed for
// nothing. The check is the one the start command gets, so an argument the
// printer does not declare, or a value out of its declared bounds, is refused
// here as it would be there. What an opaque value means stays the driver's,
// and a driver that can check it is asked here too.
// A print with no start arguments is not asked about.
func (d *devices) acceptsStartArgs(
	ctx context.Context, principal, id string, request httpapi.DevicePrint,
) error {
	if len(request.StartArgs) == 0 {
		return nil
	}

	entry, err := d.reachLive(ctx, principal, id, authz.ActionOperate)
	if err != nil {
		return err
	}

	set, _ := entry.session.Capabilities()

	start := startCommand(request.Path, request.StartArgs)

	checked, err := set.Validate(connectorapi.Command{
		Verb: connectorapi.Capability(start.Verb), Args: start.Args,
	})
	if err != nil {
		return err
	}

	return entry.session.CheckArguments(checked)
}

// reserveStart mints the id of a print's start command and publishes its
// requested frame, which is the durable record that the start is owed.
//
// It answers nil when nothing was reserved: for a caller that cannot operate
// the printer, which the print refuses anyway, and when no id could be minted.
// The start command then mints its own id when it is sent, as before.
func (d *devices) reserveStart(
	ctx context.Context, principal, id string, request httpapi.DevicePrint,
) *reservedStart {
	kind, err := d.kindOf(ctx, id)
	if err != nil {
		return nil
	}

	entry, err := d.reachLive(ctx, principal, id, authz.ActionOperate)
	if err != nil {
		return nil
	}

	commandID := d.mintCommand()
	if commandID == "" {
		return nil
	}

	start := d.starts.reserve(commandID, entry.id, request.Path)
	if start == nil {
		return nil
	}

	d.publishRequested(ctx, entry.id, commandID, startCommand(request.Path, request.StartArgs), kind,
		entry.resolution())

	return start
}

// finishStart closes the record of a reserved start that the start command did
// not close itself: the file never arrived, or something refused the print
// before the command was sent. failure is why, and its code is the record's.
func (d *devices) finishStart(ctx context.Context, start *reservedStart, failure error, elapsed time.Duration) {
	if start == nil || !d.starts.settle(start.commandID) {
		return
	}

	code := ""
	if failure != nil {
		code = codeOf(failure)
	}

	d.publishCommand(context.WithoutCancel(ctx), start.device, event.TypeDeviceCommandSettled, event.ClassState,
		settledFrame(start.commandID, httpapi.StartPrintVerb, event.CommandFailed, false,
			false, "", nil, nil, code, elapsed),
		start.commandID, nil, "", "")
}

// startDropped is the failure of a start a shutdown came before. The printer
// was never asked, so the caller may start the print again once the server is
// back and the printer is clear.
func startDropped(start *reservedStart) error {
	return fault.PrinterSessionEnded.
		New("the server stopped before the print was started").
		With(
			fault.StringParam("device_id", start.device),
			fault.StringParam("command_id", start.commandID),
		)
}

// dropStarts is the shutdown's half: it waits for the starts about to be sent,
// and records every other one as dropped while the store can still take it.
func (d *devices) dropStarts() {
	for _, start := range d.starts.drain() {
		failure := startDropped(start)

		d.publishCommand(context.Background(), start.device, event.TypeDeviceCommandSettled, event.ClassState,
			settledFrame(start.commandID, httpapi.StartPrintVerb, event.CommandFailed, false,
				false, "", nil, nil, codeOf(failure), 0),
			start.commandID, nil, "", "")

		d.log.Warn("a print start was dropped by the shutdown and was not sent",
			"device", start.device, "command_id", start.commandID, "path", start.path)
	}
}

// pathOf is the path a reserved start's requested frame named, and false for
// a command no start reserved.
func (r *reservedStarts) pathOf(commandID string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	start, open := r.open[commandID]
	if !open {
		return "", false
	}

	return start.path, true
}

// landedPath is the substituted map the settled frame of a reserved start
// carries. Its requested frame was published when the print was accepted,
// with the path asked for, and keep_both may have sent the file under a free
// name since. The start names that free name, so the settled frame names it as
// the path the command was sent with. Without it the record names the
// printer's other file, the one keep_both kept. What the printer substituted
// itself is kept, and a path it reported wins. requested says the requested
// frame was published when the print was accepted; without it the requested
// frame names the path the command is sent with, and nothing is added.
func (d *devices) landedPath(
	requested bool, commandID string, cmd httpapi.PrinterCommand, substituted map[string]string,
) map[string]string {
	asked, reserved := d.starts.pathOf(commandID)
	landed := cmd.Args[httpapi.StartPrintPathArgument]

	if !requested || !reserved || landed == asked {
		return substituted
	}

	if _, reported := substituted[httpapi.StartPrintPathArgument]; reported {
		return substituted
	}

	out := make(map[string]string, len(substituted)+1)
	maps.Copy(out, substituted)
	out[httpapi.StartPrintPathArgument] = landed

	return out
}

// commandIDFor is the id a command is sent under: the one reserved when its
// print was accepted, or a new one. requested says the requested frame of a
// reserved id is on the device's origin already, so it is not published again.
func (d *devices) commandIDFor(reserved string) (commandID string, requested bool) {
	if reserved != "" {
		return reserved, true
	}

	return d.mintCommand(), false
}
