package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/kernel/lane"
	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/stream"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// The durable command record.
//
// A command publishes three append-only frames on the device's own origin and
// exactly three: the audit frame at the authorization point, the instruction
// before it is handed to the driver, and the outcome after. A host-minted
// command id joins them, carried in the envelope's causation id, and whoever
// wants a mutable command row folds them.
//
// Three and not five is arithmetic and not taste. The replay window is 32
// events and 32 KiB per origin, so eleven commands evict a printer's whole
// window on count and about five evict it on bytes. dispatched and acknowledged
// are observable only inside the driver and would cost a contract change for
// two more frames, so they are not published.

// mintCommand returns the id of one invocation.
//
// It is a ULID, the tree's existing shape for a host-minted id, and it is not
// the caller's idempotency key: the two identities are distinct and both are
// carried. A mint that cannot draw entropy is not a reason to refuse a command,
// so the record is skipped and the command runs: a printer that pauses is worth
// more than a record of it pausing.
func (d *devices) mintCommand() string {
	id, err := d.commands.Mint(time.Now().UTC())
	if err != nil {
		d.log.Error("a command could not be given an id, so it is unrecorded", "error", err.Error())

		return ""
	}

	return id.String()
}

// refuseCommand records an invocation this host refused before any machine was
// reached, and hands the caller back the id it was recorded under.
//
// It publishes two frames and not three. The instruction was issued, so there
// is a requested frame; the invocation ended, so there is a settled one
// carrying event.CommandUnauthorized and the registered code of the refusal.
// There is no authorized frame, because nothing authorized it: an audit record
// of an authorization that did not happen would be the one lie in the trail.
//
// The caller is told the id on the problem document rather than in a body,
// because a refusal has no body. Without it the caller holds a 403 and no way
// to read back the record this just wrote.
//
// requested says the requested frame is already on the origin, which it is
// for a start reserved when its print was accepted.
func (d *devices) refuseCommand(
	ctx context.Context, entry *device, commandID string, requested bool,
	cmd httpapi.PrinterCommand, kind authz.DeviceKind, refusal error,
) error {
	if commandID == "" {
		return refusal
	}

	var substituted map[string]string

	if requested {
		substituted = d.landedPath(true, commandID, cmd, nil)
	} else {
		d.publishRequested(ctx, entry.id, commandID, cmd, kind, entry.resolution())
	}

	d.publishCommand(ctx, entry.id, event.TypeDeviceCommandSettled, event.ClassState,
		settledFrame(commandID, cmd.Verb, event.CommandUnauthorized, false,
			false, "", nil, substituted, codeOf(refusal), 0),
		commandID, nil, "", "")

	return withCommandID(refusal, commandID)
}

// withCommandID puts the id the record was written under on a refusal, so that
// a caller holding the problem document can read the row back. Without it the
// caller holds a 403 or a 409 and no way to address the record this just wrote.
//
// It reaches a caller only on a code that declares command_id. fault.With drops
// a param the code does not name, so the promise this function makes is kept by
// the registry and not here: every code reachable from a refusal path declares
// it, which is what the case beside this one holds. A code that does not is not
// a silent drop either, because Error() names the param in the log line.
//
// An error carrying no fault is handed back unchanged rather than wrapped,
// because there is nothing on it for a param to ride on.
func withCommandID(refusal error, commandID string) error {
	if commandID == "" {
		return refusal
	}

	if carried, ok := errors.AsType[*fault.Fault](refusal); ok {
		return carried.With(fault.StringParam("command_id", commandID))
	}

	return refusal
}

// resolution is the capability set this device was last resolved against, and
// the zero value for a device this process has never held a session for.
//
// A device read back out of the record store at start-up has no session: the
// socket died with the process that held it. It is still an entry a caller can
// reach and be refused on, and a refusal is a record, so the record has to be
// renderable without a session. The empty resolution says what is true of
// such a device, which is that nothing here resolved a capability set for it.
func (e *device) resolution() capability.Resolution {
	if e.session == nil {
		return capability.Resolution{}
	}

	return e.session.Resolution()
}

// dangerousVerb reports whether this verb's arguments are published as their
// digest rather than as text.
//
// It reads the `dangerous` marking of the verb. A marked verb's arguments
// travel as a digest, because the requested frame reaches every subscriber
// who sees the device, and the payload of a dangerous verb must not reach
// every viewer of the device.
//
// The digest still proves what was issued. The accepted cost is that the durable
// record of a dangerous verb's payload is its hash and not its text.
func dangerousVerb(kind authz.DeviceKind, verb string) bool {
	return authz.Dangerous(kind, verb)
}

// argumentsDigest is the SHA-256 of one argument map, hex encoded.
//
// The rendering is sorted by key and length-prefixed on nothing, because both
// halves are already delimited: a key may not contain '=' or '\n' in any
// descriptor this host validates against, so no two distinct maps render the
// same text.
func argumentsDigest(args map[string]string) string {
	sum := sha256.New()

	for _, key := range slices.Sorted(maps.Keys(args)) {
		sum.Write([]byte(key))
		sum.Write([]byte("="))
		sum.Write([]byte(args[key]))
		sum.Write([]byte("\n"))
	}

	return hex.EncodeToString(sum.Sum(nil))
}

// requestedFrame renders the instruction, holding it inside its declared bound.
//
// Arguments that would break the bound are replaced by their digest rather than
// truncated: a truncated argument list proves nothing about what was issued,
// and a hash proves exactly it. A dangerous verb takes the same treatment
// whatever its arguments cost.
func requestedFrame(
	commandID, verb, key string, kind authz.DeviceKind,
	args map[string]string, resolution capability.Resolution,
) json.RawMessage {
	payload := event.CommandRequested{
		CommandID:        commandID,
		Verb:             verb,
		Key:              key,
		CapabilityEpoch:  resolution.Epoch,
		CapabilityDigest: resolution.Digest,
		Args:             args,
	}

	if dangerousVerb(kind, verb) {
		payload.Args = nil
		payload.ArgsDigest = argumentsDigest(args)
		payload.ArgsOmitted = true
	}

	rendered, err := json.Marshal(payload)
	if err != nil {
		return nil
	}

	if len(rendered) <= event.CommandRequestedMaxBytes {
		return rendered
	}

	payload.Args = nil
	payload.ArgsDigest = argumentsDigest(args)
	payload.ArgsOmitted = true

	rendered, err = json.Marshal(payload)
	if err != nil {
		return nil
	}

	return rendered
}

// settledFrame renders the outcome, and it is honest about what this host
// observed.
//
// A command whose caller went away may already have been written to the wire:
// the driver settles the call locally and deliberately has no cancellation case
// there, so the printer may execute it and the reply arrives to nobody. That
// outcome is recorded as unknown and never guessed. It is half of the gap this
// record closes and half of one it only documents: the invocation, the
// authorization and the abandonment are always recorded, and what the printer
// did after the abandonment is known only to the printer.
func settledFrame(
	commandID, verb string, status string, unknown bool,
	ok bool, reason string, ignored []string, substituted map[string]string,
	code string, elapsed time.Duration,
) json.RawMessage {
	payload := event.CommandSettled{
		CommandID:      commandID,
		Verb:           verb,
		Status:         status,
		OutcomeUnknown: unknown,
		OK:             ok,
		MachineReason:  reason,
		Ignored:        ignored,
		Substituted:    substituted,
		FaultCode:      code,
		ElapsedMS:      elapsed.Milliseconds(),
	}

	rendered, err := json.Marshal(payload)
	if err != nil {
		return nil
	}

	// The bound is held by dropping what a fold already has from the requested
	// frame, never by truncating a field: the arguments are not here at all,
	// and what is left that a device controls is the machine reason, already
	// clipped to the host's bound.
	if len(rendered) > event.CommandSettledMaxBytes {
		payload.Ignored = nil
		payload.Substituted = nil

		if rendered, err = json.Marshal(payload); err != nil {
			return nil
		}
	}

	return rendered
}

// authorizedFrame renders who authorized the command.
//
// The actor is in the payload as well as on the envelope's audit attributes,
// deliberately: a hop reads the envelope without parsing data and a history
// provider stores the data member, so an audit frame with the actor on the
// envelope alone is stored as an audit record with no actor.
func authorizedFrame(commandID, verb, authType, authID string) json.RawMessage {
	rendered, err := json.Marshal(event.CommandAuthorized{
		CommandID: commandID,
		Verb:      verb,
		AuthType:  authType,
		AuthID:    authID,
	})
	if err != nil {
		return nil
	}

	return rendered
}

// principalParts splits a principal into the pair the envelope's audit
// attributes carry. A principal with no type is carried whole as the id, which
// is what an audit record of an actor this build cannot parse should say.
func principalParts(principal string) (authType, authID string) {
	kind, id, found := strings.Cut(principal, ":")
	if !found {
		return "", principal
	}

	return kind, id
}

// settleStatus is the word one invocation ended under, and whether this host
// observed the outcome at all.
//
// A caller's context that died is the case the honesty matters for. The command
// may have been on the wire, so the status says the caller went away and the
// outcome says it is not known. A driver answering connectorapi.CommandUnanswered
// says the same thing in its own words: the frame reached the machine and the
// connection went before any answer, so the status is failed and the outcome is
// not known. Everything else is observed: a printer that answered no is
// refused, another error is failed, and a clean reply succeeded.
//
// A deadline the driver owns reads the same way as the caller's, because the
// record answers "how long did this wait and what came back", and a driver that
// stopped waiting for a printer waited out a deadline. The caller's is read
// first: a caller that went away is abandoned even where a driver deadline fired
// as well, because that is the fact an operator is looking at.
//
// The refusal is read off the result and never off an error, which is the
// driver contract on connectorapi.Result: the machine saying no is not the same
// event as the command failing on the way to it, and one status for both would
// put the printer's answer and a broken connection in the same row.
func settleStatus(ctx context.Context, result connectorapi.Result, err error) (string, bool) {
	switch {
	case err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		return event.CommandTimedOut, true
	case err != nil && errors.Is(ctx.Err(), context.Canceled):
		return event.CommandAbandoned, true
	case errors.Is(err, context.DeadlineExceeded):
		return event.CommandTimedOut, true
	case fault.HasCode(err, connectorapi.CommandUnanswered.Code()):
		return event.CommandFailed, true
	case err != nil:
		return event.CommandFailed, false
	case !result.OK:
		return event.CommandRefused, false
	case result.Running:
		// Accepted, and its end was not seen inside the wait the caller asked
		// for, so how it ended is not known here.
		return event.CommandSucceeded, true
	}

	return event.CommandSucceeded, false
}

// inFlight is the idempotency map, scoped to (device, key), and it survives
// nothing by design.
//
// A second command with a live (device, key) is not dispatched twice: it is
// answered with the first invocation's id and publishes no frames of its own.
// That is a real and stated gap in the trail: it then shows one principal
// requesting a command two callers asked for, and the second asker exists only
// in the access log. The window is the first invocation's lifetime. The
// caller's context bounds it until the printer takes the command, and for a
// printer that is away the context is the only bound. A filament load answered
// pending holds the key until the driver settles it. The driver waits for as
// long as the printer works on the load, up to its ceiling of twelve hours or
// until the printer goes on to print.
//
// Dedup across a restart is not promised and nothing here may promise it. The
// requested frame is in memory for up to the feed's flush interval, nothing in
// the core waits on a provider, and the driver session is gone on a restart
// anyway: only the printer knows what it executed. This is not a queue.
type inFlight struct {
	device string
	key    string
}

// claimKey registers an invocation under its idempotency key, reporting the id of
// the invocation already holding it. An empty key is not deduplicated, which is
// what connectorapi.Command.Key already declares.
func (d *devices) claimKey(device, key, commandID string) (held string, mine bool) {
	if key == "" {
		return "", true
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.running == nil {
		d.running = make(map[inFlight]string)
	}

	if already, live := d.running[inFlight{device: device, key: key}]; live {
		return already, false
	}

	d.running[inFlight{device: device, key: key}] = commandID

	return commandID, true
}

// releaseKey drops the claim, whatever the invocation ended as.
func (d *devices) releaseKey(device, key string) {
	if key == "" {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	delete(d.running, inFlight{device: device, key: key})
}

// The publishers. Each one puts a frame the readers above built on the device's
// own origin, so a frame's shape and the act of publishing it read together.

// publishAudit puts the authorized frame on the device's origin.
//
// The actor rides on the envelope's audit attributes and in the payload both,
// which is deliberate and is written out at sdk/event.CommandAuthorized.
func (d *devices) publishAudit(ctx context.Context, id, commandID, verb, authType, authID string) {
	if commandID == "" {
		return
	}

	d.publishCommand(ctx, id, event.TypeDeviceCommandAuthorized, event.ClassAudit,
		authorizedFrame(commandID, verb, authType, authID),
		commandID, nil, authType, authID)
}

// publishRequested puts the instruction on the device's origin, with the
// remaining seconds of the caller's deadline as its TTL.
//
// A caller with no deadline publishes no TTL rather than a made-up one: the
// envelope's expiry is what a consumer that acts on a replayed instruction
// checks, and an invented deadline would expire a live instruction.
func (d *devices) publishRequested(
	ctx context.Context, id, commandID string, cmd httpapi.PrinterCommand,
	kind authz.DeviceKind, resolution capability.Resolution,
) {
	if commandID == "" {
		return
	}

	var ttl *uint32

	if deadline, set := ctx.Deadline(); set {
		remaining := time.Until(deadline)
		if remaining > 0 {
			seconds := uint32(min(remaining.Seconds()+1, math.MaxUint32))
			ttl = &seconds
		}
	}

	d.publishCommand(ctx, id, event.TypeDeviceCommandRequested, event.ClassCommand,
		requestedFrame(commandID, cmd.Verb, cmd.Key, kind, cmd.Args, resolution),
		commandID, ttl, "", "")
}

// publishSettled puts the outcome on the device's origin.
//
// It takes two contexts on purpose. detached is what the publication runs on,
// so the frame is written even when the caller has gone; asked is the caller's
// own context, read only to tell a deadline that expired from a caller that
// went away, which are two different words in the record.
func (d *devices) publishSettled(
	detached, asked context.Context, id, commandID, verb string,
	result connectorapi.Result, failure error, elapsed time.Duration,
) {
	if commandID == "" {
		return
	}

	status, unknown := settleStatus(asked, result, failure)

	// The code comes off whichever of the two carries it: a failure's own, and
	// for a refusal the one the driver put on the result. A row with no code
	// says the command was carried out, so a refusal that lost its code here
	// would read back as a success that happened to say no.
	code := refusalCode(result)
	if failure != nil {
		code = codeOf(failure)
	}

	d.publishCommand(detached, id, event.TypeDeviceCommandSettled, event.ClassState,
		settledFrame(commandID, verb, status, unknown, result.OK, refusalReason(result),
			result.Ignored, result.Substituted, code, elapsed),
		commandID, nil, "", "")
}

// publishCommand is publish with the fields only a command frame carries: the
// causation id that joins the three transitions, the TTL the instruction alone
// takes, and the audit attributes.
//
// A frame that could not be rendered is not published. A record that is missing
// is a record a reader can see is missing; a record carrying half a payload is
// one it cannot.
func (d *devices) publishCommand(
	ctx context.Context, id, kind string, class event.Class, data json.RawMessage,
	causation string, ttl *uint32, authType, authID string,
) {
	// A start reserved when its print was accepted has its outcome now, so a
	// shutdown no longer has to record it as dropped. A requested command is
	// this run's until it settles, which the restart sweep reads.
	switch kind {
	case event.TypeDeviceCommandRequested:
		d.starts.request(causation)
	case event.TypeDeviceCommandSettled:
		d.starts.settle(causation)
		// Only once the settled frame is written, so a sweep that reads the
		// store in between does not settle the command a second time.
		defer d.starts.forget(causation)
	}

	if len(data) == 0 {
		d.log.ErrorContext(ctx, "a command frame could not be rendered and is unpublished",
			"device", id, "type", kind, "command_id", causation)

		return
	}

	origin, err := event.NewOrigin(event.KindDevice, id)
	if err != nil {
		d.log.ErrorContext(ctx, "a device id is not an origin", "device", id, "error", err.Error())

		return
	}

	env, _, err := d.hub.PublishStored(stream.Publication{
		Origin:      origin,
		Type:        kind,
		Class:       class,
		Data:        data,
		CausationID: causation,
		TTL:         ttl,
		AuthType:    authType,
		AuthID:      authID,
	})
	if err != nil {
		d.log.DebugContext(ctx, "a command frame reached no hub",
			"device", id, "type", kind, "error", err.Error())

		return
	}

	// The frame is also written to the store here, on this goroutine. The feed
	// behind the bus writes it within two seconds, and a process killed inside
	// those two seconds would leave no row for the command.
	d.durable.write(ctx, factNow(origin, env))

	d.meters.published(kind)
}

// doCommand is entry.session.Do on a goroutine Command started. A driver is
// code this project did not write, and nothing above that goroutine catches a
// panic, so one is written down here and becomes the command's error. caller
// is the context the command was asked on, whose deadline bounds a wait for
// the command's end: ctx is detached from it.
func (d *devices) doCommand(
	ctx, caller context.Context, entry *device, cmd httpapi.PrinterCommand,
) (result connectorapi.Result, err error) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}

		d.log.ErrorContext(ctx, "a driver stopped while running a command",
			"device_id", entry.id, "verb", cmd.Verb, "panic", fmt.Sprint(recovered),
			"stack", string(debug.Stack()))

		result, err = connectorapi.Result{}, fmt.Errorf("the driver stopped while running %s", cmd.Verb)
	}()

	return dispatch(ctx, caller, entry.session, connectorapi.Command{
		Verb: connectorapi.Capability(cmd.Verb),
		Args: cmd.Args,
		Key:  cmd.Key,
	}, cmd.AwaitEndMS)
}

// callerEnded adds the caller's reason to an error Do returned because the
// caller stopped waiting before the printer took the command. Do runs on a
// context detached from the caller and cancelled by it, so its error says
// canceled even when the caller's deadline passed. The transport reads the
// reason to answer REQUEST_TIMED_OUT or REQUEST_ABANDONED.
func callerEnded(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return errors.Join(err, ctx.Err())
	}

	return err
}

// recoverSettle is deferred on the goroutine Command starts. doCommand already
// catches a driver panic, so a panic here came from settling the record.
// Nothing above that goroutine would catch it, so it is written down here and
// a caller still waiting is answered with a failure.
func (d *devices) recoverSettle(
	ctx context.Context, id, commandID, verb string, answered chan<- detachedAnswer[httpapi.PrinterResult],
) {
	recovered := recover()
	if recovered == nil {
		return
	}

	d.log.ErrorContext(ctx, "settling a command stopped",
		"device_id", id, "command_id", commandID, "verb", verb, "panic", fmt.Sprint(recovered),
		"stack", string(debug.Stack()))

	failed := withCommandID(fmt.Errorf("settling %s stopped", verb), commandID)

	select {
	case answered <- detachedAnswer[httpapi.PrinterResult]{err: failed}:
	default:
	}
}

// commandSettled records how one command ended and makes the caller's answer.
// asked is the context the caller waited on, which says whether it gave up.
// requested says the command's requested frame was published when the print
// it starts was accepted: see landedPath.
func (d *devices) commandSettled(
	ctx, asked context.Context, entry *device, commandID string, requested bool, cmd httpapi.PrinterCommand,
	result connectorapi.Result, err error, started time.Time,
) (httpapi.PrinterResult, error) {
	elapsed := time.Since(started)

	if changesStorage(cmd.Verb) {
		written := err
		if written == nil && !result.OK {
			written = fmt.Errorf("the printer refused %s", cmd.Verb)
		}

		d.fileChanged(entry, connectorapi.Capability(cmd.Verb), cmd.Args["path"], nil, written)
	}

	d.meters.commanded(entry.driver, cmd.Verb, commandOutcome(result, err), elapsed)

	// The instruction is held for the print it starts, so the frame that opens
	// that print can name it. A start the machine refused names nothing: see
	// printStarts in devicejobevents.go.
	d.notePrintStart(entry.id, commandID, cmd.Verb, result, err)

	result.Substituted = d.landedPath(requested, commandID, cmd, result.Substituted)

	// On a context detached from the request, so a command abandoned by its
	// caller still terminates its own record. On the request's context, a
	// caller that went away would leave the command with no settled frame.
	d.publishSettled(context.WithoutCancel(ctx), asked, entry.id, commandID, cmd.Verb, result, err, elapsed)

	if err != nil {
		d.meters.failed(codeOf(err), entry.id)

		// The id goes back with the failure as well as with the answer. A
		// caller that cannot address the row this wrote holds a problem
		// document naming a record it cannot read.
		return httpapi.PrinterResult{}, withCommandID(err, commandID)
	}

	// A refusal the printer decided is an answer and not a fault of this
	// server's, so it leaves as a 200 whose body says no, carrying the code for
	// the refusal beside the machine's own word. That holds whether or not the
	// firmware said why: a bare REJECTED answering a 409 problem document while a
	// refusal carrying FILE_EXISTS answers 200 puts the machine's own no in the
	// shape this API reserves for a refusal this server decided.
	//
	// A refusal is not counted as an error either. printer_errors is what an
	// operator watches to see a machine or a link going wrong, and a printer
	// answering no is neither.
	return httpapi.PrinterResult{
		OK:            result.OK,
		CommandID:     commandID,
		Running:       result.Running,
		FaultCode:     refusalCode(result),
		MachineReason: refusalReason(result),
		Answer:        commandAnswer(result),
		Ignored:       result.Ignored,
		Substituted:   result.Substituted,
	}, nil
}

// Command validates one command against the printer's resolved capability set
// and, only if it passes, sends it. The check is capability.Session's, which is
// above the driver: a driver is never reached with an argument nothing checked.
//
// A command for a printer that is away waits for it rather than failing, which
// is the queue-and-drain rule, and the caller's context is what bounds the wait.
// The print start is the exception: it is refused at once.
//
// The action is derived from the verb and never named here. This is the one
// place every transport passes through. A site that named operate directly
// would hand the raw gcode verbs to anybody who may pause a print.
//
// The refusal for a verb nothing declares happens in two stages, so that one
// answer stays uniform and the other does not become an oracle.
//
// Stage one runs before the device is resolved. The verb is looked up in the
// union of every kind this build carries, both halves of the verb table
// together. A verb the union does not hold is refused with
// core.printer/VERB_UNKNOWN, carrying the verb and no fact about any device:
// the same answer whatever the caller holds and whether or not the id names a
// machine. The refusal names the verb this build spells the same command under
// where the spelling only differs in case or in the prefix, and that suggestion
// comes from the same union, so every caller gets the same one. The union is
// published to a caller holding no credential, so neither discloses anything
// the vocabulary route does not.
//
// Stage two runs behind the read grant. A verb the union holds but this
// device's kind does not declare is refused by name, and a caller who reaches
// nothing on the device gets the ordinary not-found instead, indistinguishable
// from a device that does not exist. That is deliberate: what stage two tells a
// caller is the device's kind, which the read grant already discloses.
func (d *devices) Command(
	ctx context.Context, principal string, id string, cmd httpapi.PrinterCommand,
) (httpapi.PrinterResult, error) {
	return d.command(ctx, principal, id, cmd, "")
}

// command is Command, sent under an id reserved earlier when reserved is not
// empty. A reserved id already has its requested frame on the device's origin,
// published when the print it starts was accepted, so it is not published a
// second time. See reservedStarts.
func (d *devices) command(
	ctx context.Context, principal string, id string, cmd httpapi.PrinterCommand, reserved string,
) (httpapi.PrinterResult, error) {
	if !authz.KnownVerb(cmd.Verb) {
		refusal := fault.PrinterVerbUnknown.
			New("this build has no such capability verb").
			With(fault.StringParam("verb", cmd.Verb))

		if suggestion, named := authz.CanonicalVerb(cmd.Verb); named {
			refusal = refusal.With(fault.StringParam("suggested_verb", suggestion))
		}

		return httpapi.PrinterResult{}, refusal
	}

	kind, err := d.kindOf(ctx, id)
	if err != nil {
		return httpapi.PrinterResult{}, err
	}

	action := authz.ActionForVerb(kind, cmd.Verb)
	if !action.Valid() {
		// Stage two, and it is behind the read grant: a caller who holds
		// nothing on this device is told the device is not there, before it is
		// told what kind of device it is not.
		if _, sightErr := d.reach(ctx, principal, id, authz.ActionObserve); sightErr != nil {
			return httpapi.PrinterResult{}, sightErr
		}

		return httpapi.PrinterResult{}, fault.PrinterVerbUnknown.
			New("this device's kind does not declare that verb, though another kind in this build does").
			With(fault.StringParam("verb", cmd.Verb), fault.StringParam("kind", kind.String()))
	}

	// Minted before the authorization check and not after it. A refusal is
	// recorded under this id. With no id, a caller reaching for a verb they
	// may not send would exist only in the access log.
	commandID, requested := d.commandIDFor(reserved)

	entry, err := d.reach(ctx, principal, id, action)
	if err != nil {
		// A caller the graph refuses publishes nothing. A frame put on a
		// device's origin is a frame in that device's replay window, and
		// letting a caller who reaches nothing write into one would be a way to
		// evict a printer's presence frames while holding no grant on it. The
		// id is minted and unused, which costs a ULID.
		return httpapi.PrinterResult{}, err
	}

	// Past this line the caller reaches the device, so every refusal below is
	// recorded on the device's own origin: the reach check is what separates a
	// refusal worth a durable record from one that would be a write primitive
	// for anybody who can spell an id.
	if departed := entry.departure(); departed != nil {
		return httpapi.PrinterResult{}, d.refuseCommand(ctx, entry, commandID, requested, cmd, kind,
			fault.PrinterSessionEnded.
				New("the printer's session has ended, so nothing can be sent to it").
				With(fault.StringParam("device_id", id)))
	}

	// The dangerous tier, after the class and never instead of it. A verb no
	// class confers is reached by a row naming it or by owning the machine.
	// CanVerb answers true for a verb no hand marked, so the ordinary verb
	// pays one indexed lookup.
	if err = d.reachesVerb(ctx, principal, id, kind, cmd.Verb); err != nil {
		return httpapi.PrinterResult{}, d.refuseCommand(ctx, entry, commandID, requested, cmd, kind, err)
	}

	held, mine := d.claimKey(entry.id, cmd.Key, commandID)
	if !mine {
		// A second caller inside the first invocation's lifetime. It is not
		// dispatched twice and it publishes no frames of its own: the trail
		// then shows one principal requesting a command two callers asked for.
		// See inFlight.
		return httpapi.PrinterResult{CommandID: held, Duplicate: true}, nil
	}

	// The instruction first, because that is the order the two things happened
	// in: a caller asked, and then this server allowed it. Each frame is
	// stamped as it is published. Published the other way round, a stored
	// command would read authorized_at before requested_at, and the record
	// would say the command was allowed before anybody asked for it.
	//
	// It is still after the reach check and after the claim, which is what keeps
	// a caller who reaches nothing from writing into a device's replay window
	// and a deduplicated second caller from publishing frames of its own. It is
	// before the driver is reached, which narrows the window in which a command
	// can run unrecorded from the whole call to the feed's flush interval. It is
	// the only one of the three that carries a TTL, because it is the only one
	// of the three that expires.
	if !requested {
		d.publishRequested(ctx, entry.id, commandID, cmd, kind, entry.session.Resolution())
	}

	// Then the audit frame, at the authorization point, which is the only place
	// holding the principal, the action and the device together. Its class is
	// audit and seeing it takes view_audit on this device, on the live stream
	// and on the history read alike.
	authType, authID := principalParts(principal)
	d.publishAudit(ctx, entry.id, commandID, cmd.Verb, authType, authID)

	if cmd.Verb == httpapi.StartPrintVerb {
		entry.stopPrefetch()
	}

	// The gauge is moved either side of the call and not around the whole
	// function, because a command for a printer that is away waits inside Do:
	// what this measures is commands a machine has been given and not answered,
	// which is the queue an operator wants to see.
	pending := d.meters.pending(entry.driver)
	pending.Add(1)

	started := time.Now()

	// A filament load runs for minutes, longer than any request budget, so Do
	// runs on a goroutine of its own, on a context the caller ends only until
	// the printer takes the command. The driver closes the started mark then,
	// and the caller is answered pending with the command id. The command's
	// record settles when Do returns, which the driver bounds by its own
	// deadline. Every other command is answered when Do returns, as before.
	mark := lane.NewStarted()
	running, stop := context.WithCancel(lane.WithStarted(context.WithoutCancel(ctx), mark))
	stopWithCaller := context.AfterFunc(ctx, func() {
		select {
		case <-mark.Done():
		default:
			stop()
		}
	})

	// Buffered, so the goroutine never blocks on a caller that has gone.
	answered := make(chan detachedAnswer[httpapi.PrinterResult], 1)

	d.settling.Go(func() {
		defer stop()
		defer stopWithCaller()
		defer d.releaseKey(entry.id, cmd.Key)
		defer d.recoverSettle(ctx, entry.id, commandID, cmd.Verb, answered)

		result, failure := d.doCommand(running, ctx, entry, cmd)

		pending.Add(-1)

		// The caller's context says how a command it waited for ended, and
		// it is gone once the caller was answered pending.
		asked := ctx

		select {
		case <-mark.Done():
			asked = context.WithoutCancel(ctx)
		default:
			failure = callerEnded(ctx, failure)
		}

		answer, failure := d.commandSettled(ctx, asked, entry, commandID, requested, cmd, result, failure, started)
		answered <- detachedAnswer[httpapi.PrinterResult]{value: answer, err: failure}
	})

	select {
	case got := <-answered:
		return got.value, got.err
	case <-mark.Done():
		return httpapi.PrinterResult{OK: true, Pending: true, CommandID: commandID}, nil
	}
}
