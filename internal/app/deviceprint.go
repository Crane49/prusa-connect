package app

// Printing a file in one call. The HTTP route and the module wire both arrive
// here, so the transfer and the start command are composed once.

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// detachedPrintBudget bounds a print the caller has stopped waiting for. The
// transfer, the start command and everything between them run inside it, and a
// file that has not reached the printer by then is abandoned with the transfer
// recorded as failed.
//
// It exists because the caller's context is gone: a module that asked for a
// print and was answered cannot cancel one, so something has to end the work.
// Stopping a transfer before it expires is the stop route's job.
const detachedPrintBudget = 2 * time.Hour

// maxDetachedPrints is how many prints this server relays at once with nobody
// waiting for them.
//
// A caller that asked for a print is answered as soon as the transfer opens,
// and the relay and the start command then run on a goroutine of this plane's
// own for up to detachedPrintBudget. Nothing on the caller's side slows it
// down: it can ask again the moment it is answered. Without a limit a module
// asking in a loop would put a goroutine and an open file on this server for
// every ask. A caller over HTTP that waits for its own upload is not counted
// here, because the HTTP server already bounds how many requests it holds.
const maxDetachedPrints = 16

// claimDetached takes one of the places for a print nobody is waiting for, and
// reports whether there was one free.
func (r *transferRegister) claimDetached() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.detached >= maxDetachedPrints {
		return false
	}

	r.detached++

	return true
}

// releaseDetached gives one place back, once the print has ended. A release
// with nothing claimed changes nothing, so a caller that releases twice cannot
// lift the limit.
func (r *transferRegister) releaseDetached() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.detached > 0 {
		r.detached--
	}
}

// Print relays a file onto a printer and starts it.
//
// It composes the two operations that already exist rather than reaching past
// them: Send relays the bytes and Command starts the print, and both run their
// own permission checks in that order. So a caller who may not write to the
// machine is refused before anything is transferred, and this is not a second
// door onto either.
//
// It returns when the printer has answered the start command, or when the
// caller stops waiting. A caller that leaves while the file moves still gets
// the print it asked for: the relay and the start command run on together, as
// outliveCaller says.
func (d *devices) Print(
	ctx context.Context, principal string, id string, request httpapi.DevicePrint,
) (httpapi.DevicePrintResult, error) {
	return outliveCaller(ctx, d, id, request.Path, func(relaying context.Context) (httpapi.DevicePrintResult, error) {
		return d.printing(relaying, principal, id, request, offer{}, true, nil)
	})
}

// printing is Print, telling the caller what told says and when. The zero offer
// is a caller that waits for the whole print. Without start it only lands the
// file, and sends no start command.
//
// reserved is the start command reserved when the print was accepted, and nil
// lets this reserve it. A print from a storage that starts always carries one,
// so the record of its start exists before the first byte leaves and is closed
// however the print ends: see deviceprintstart.go.
func (d *devices) printing(
	ctx context.Context, principal string, id string, request httpapi.DevicePrint,
	told offer, start bool, reserved *reservedStart,
) (out httpapi.DevicePrintResult, err error) {
	if err = httpapi.ValidatePrint(request); err != nil {
		return httpapi.DevicePrintResult{}, err
	}

	out = httpapi.DevicePrintResult{Path: request.Path}

	commandID := ""

	if err = d.holdsFile(ctx, principal, id, request.Path, request.Size); err != nil {
		return httpapi.DevicePrintResult{}, err
	}

	if request.Storage != "" {
		if start && reserved == nil {
			reserved = d.reserveStart(ctx, principal, id, request)
		}

		if reserved != nil {
			commandID = reserved.commandID
		}

		// Whatever ends this call before the start command has closed its
		// record closes it there, with the reason.
		defer d.closeStartOnReturn(ctx, reserved, request.Path, time.Now(), &err)

		if err = d.acceptsStartArgs(ctx, principal, id, request); err != nil {
			return httpapi.DevicePrintResult{}, err
		}

		told.opened = d.relayed(reserved, start, told.opened)

		transfer, sendErr := d.send(ctx, principal, id, request.Upload(), told, true)

		switch {
		case errors.Is(sendErr, errHeldSame):
			// The printer holds this file already, so the print starts on it.
		case sendErr != nil:
			return httpapi.DevicePrintResult{}, sendErr
		default:
			out.Transfer = &transfer
			// keep_both may have sent it under a free name.
			out.Path = transfer.Path
		}

		if err = d.mayStart(start, out, reserved); err != nil {
			return httpapi.DevicePrintResult{}, err
		}
	}

	if !start {
		return out, nil
	}

	// The start names the path the file landed at, which is a free name
	// under keep_both.
	result, err := d.command(ctx, principal, id, startCommand(out.Path, request.StartArgs), commandID)
	if err != nil {
		return httpapi.DevicePrintResult{}, err
	}

	out.Command = result

	return out, nil
}

// relayed is the callback a print's transfer calls once it has opened. A print
// starts on the file, so a stop that crosses the file's arrival settles the
// transfer as cancelled and the print is not started.
func (d *devices) relayed(
	reserved *reservedStart, start bool, opened func(httpapi.DeviceTransfer),
) func(httpapi.DeviceTransfer) {
	return func(transfer httpapi.DeviceTransfer) {
		d.starts.relaying(reserved, transfer.TransferID)

		if start {
			d.transfers.startsPrint(transfer.TransferID)
		}

		if opened != nil {
			opened(transfer)
		}
	}
}

// mayStart refuses the start of a print whose file has been relayed: a
// transfer settled as cancelled is one a person stopped, even when the file
// arrived, and a start a shutdown already recorded as dropped must not be sent.
// A plain send starts nothing, so it is never refused here.
func (d *devices) mayStart(start bool, out httpapi.DevicePrintResult, reserved *reservedStart) error {
	if !start {
		return nil
	}

	if out.Transfer != nil && out.Transfer.State == event.TransferCancelled {
		return printStopped(out.Path, out.Transfer.Reason)
	}

	if !d.starts.dispatch(reserved) {
		return startDropped(reserved)
	}

	return nil
}

// holdsFile refuses a file the printer does not hold at that size. The held
// listing of its folder answers when it names the file, and the printer is
// asked when it does not. A printer that says the path names no file holds no
// file there that this print can start, and a folder has no size to match.
// Every other refusal, such as a printer
// in its error state, keeps the printer's reason.
//
// The question does not wait for the picture questions, so a print is not held
// behind the pictures a page is loading. A size of zero names no size to hold
// the file to, so nothing is asked.
func (d *devices) holdsFile(ctx context.Context, principal string, id string, path string, size int64) error {
	if size <= 0 {
		return nil
	}

	entry, err := d.reachLive(ctx, principal, id, authz.ActionOperate)
	if err != nil {
		return err
	}

	held := d.listedVersion(id, path).size
	if held == 0 {
		listing, asked := entry.session.List(ctx, path)
		if errors.Is(asked, connectorapi.ErrNothingAtPath) {
			return noFileOfSize(path)
		}

		if asked != nil {
			return asked
		}

		held = listing.Directory.Size
	}

	if held != size {
		return noFileOfSize(path)
	}

	return nil
}

// noFileOfSize is the refusal of a print whose file the printer does not hold
// at the size the request named.
func noFileOfSize(path string) error {
	return fault.StorageFileNotFound.
		New("the printer holds no file of that name and size").
		With(fault.StringParam("path", path))
}

// closeStartOnReturn closes a reserved start's record when printing returns,
// with err as the reason. A driver that panics leaves err nil, so the start
// takes the code the relay recorded the transfer with, and the panic goes on
// to the recovery of the goroutine printing runs on. It must be deferred
// itself, so that its recover sees the panic.
func (d *devices) closeStartOnReturn(
	ctx context.Context, reserved *reservedStart, path string, began time.Time, err *error,
) {
	failure := *err

	recovered := recover()
	if recovered != nil {
		failure = driverStopped(path)
	}

	d.finishStart(ctx, reserved, failure, time.Since(began))

	if recovered != nil {
		panic(recovered)
	}
}

// printStopped is what the caller of a print is told when a person stopped its
// transfer and the file arrived anyway, so the print was not started. It
// carries the code, event and stop reason a stop during the relay gives (see
// sendFailure), because to the caller the two are the same.
func printStopped(path string, reason string) error {
	return connectorapi.TransferFailed.
		New("the transfer was stopped, so the print was not started").
		With(
			fault.StringParam("path", path),
			fault.StringParam("event", "stopped"),
			fault.StringParam("reason", reason),
		)
}

// StartPrint begins a print and answers once the transfer has opened.
//
// A print of a file the printer already holds moves nothing, so that one runs
// here and answers what the machine made of the start command. A print from a
// storage answers with the transfer's id and the id the start command will be
// sent under, and the relay and the start command then run on a goroutine of
// this plane's own, under detachedPrintBudget. The start's record is open from
// the answer on, so it is closed even when this process stops before the file
// arrives: see deviceprintstart.go.
//
// Both permissions are decided before anything is detached, so a caller who may
// not operate the printer or may not read the storage is told so rather than
// being answered and refused out of sight. The detached half checks them again,
// because Send and Command are the same calls the HTTP route makes.
//
// Two limits hold how much a caller can start. One printer fetches one file at
// a time, which the transfer register holds, and this server relays at most
// maxDetachedPrints files with nobody waiting for them. Over either, the answer
// is core.printer/TRANSFER_BUSY and the caller may ask again.
//
// A caller that passes acceptWithin above zero is answered later: when the
// printer has accepted the transfer, with the path it took, or when it has
// refused it, with the refusal. If the printer has done neither within
// acceptWithin of the call, or the caller's context ends first, the transfer
// is stopped, nothing prints, and the answer is TRANSFER_BUSY. An acceptance
// that comes first wins.
func (d *devices) StartPrint(
	ctx context.Context, principal string, id string, request httpapi.DevicePrint, acceptWithin time.Duration,
) (httpapi.DevicePrintResult, error) {
	return d.startDetached(ctx, principal, id, request, true, acceptWithin)
}

// StartSend is StartPrint without the start command: it lands a file from a
// storage on the printer and answers once the transfer has opened. A printer
// that already holds the file answers with no transfer. acceptWithin is that
// of StartPrint.
func (d *devices) StartSend(
	ctx context.Context, principal string, id string, request httpapi.DevicePrint, acceptWithin time.Duration,
) (httpapi.DevicePrintResult, error) {
	if request.Storage == "" {
		return httpapi.DevicePrintResult{}, fmt.Errorf("%w: a send names the storage the file comes from",
			deviceapi.ErrInvalidQuery)
	}

	return d.startDetached(ctx, principal, id, request, false, acceptWithin)
}

// printAnswer is what a detached print tells its caller, once.
type printAnswer = detachedAnswer[httpapi.DevicePrintResult]

// opened is the answer of a transfer that has opened or been accepted, with
// the id its start command will be sent under, empty for a send.
func opened(transfer httpapi.DeviceTransfer, commandID string) printAnswer {
	return printAnswer{value: httpapi.DevicePrintResult{
		Path: transfer.Path, Transfer: &transfer, Command: httpapi.PrinterResult{CommandID: commandID},
	}}
}

// detachedOffer is how a detached print is told of its transfer. A caller that
// does not wait is answered at the open, under the name the transfer has, and
// that name may not move. One that waits is answered at the acceptance, which
// fixes the name, or at the bound.
func detachedOffer(
	ctx context.Context, called time.Time, acceptWithin time.Duration, path string, commandID string,
	reply func(printAnswer),
) offer {
	if acceptWithin <= 0 {
		return offer{
			early:  true,
			opened: func(transfer httpapi.DeviceTransfer) { reply(opened(transfer, commandID)) },
		}
	}

	return offer{
		within:     acceptWithin,
		from:       called,
		caller:     ctx,
		accepted:   func(transfer httpapi.DeviceTransfer) { reply(opened(transfer, commandID)) },
		unanswered: func() { reply(printAnswer{err: unansweredInTime(path)}) },
	}
}

// admitDetached checks a detached print and takes its place among the ones the
// server relays at once. A print of a file the printer already holds moves
// nothing, so it is answered here. Without an answer or an error the print is
// admitted and its place is held.
func (d *devices) admitDetached(
	ctx context.Context, principal string, id string, request httpapi.DevicePrint, start bool,
) (httpapi.DevicePrintResult, bool, error) {
	none := httpapi.DevicePrintResult{}

	if err := httpapi.ValidatePrint(request); err != nil {
		return none, false, err
	}

	// A file the printer already holds moves nothing, so the only thing to do
	// is to start it. A send never starts a file, so it is refused here too,
	// and not only by the caller.
	if request.Storage == "" {
		if !start {
			return none, false, fmt.Errorf("%w: a send names the storage the file comes from",
				deviceapi.ErrInvalidQuery)
		}

		result, err := d.printing(ctx, principal, id, request, offer{}, true, nil)

		return result, true, err
	}

	if _, err := d.reachLive(ctx, principal, id, authz.ActionOperate); err != nil {
		return none, false, err
	}

	if err := permitStorageContents(ctx, d.graph, principal, authz.ActionReadStorage); err != nil {
		return none, false, err
	}

	// The printer's driver judges the start arguments before anything is
	// detached, so one out of shape is refused to the caller and moves no file.
	if err := d.acceptsStartArgs(ctx, principal, id, request); err != nil {
		return none, false, err
	}

	if !d.transfers.claimDetached() {
		return none, false, connectorapi.TransferBusy.
			New("this server is already relaying as many files as it takes at once").
			With(fault.StringParam("path", request.Path)).
			Wrap(connectorapi.ErrTransferBusy)
	}

	return none, false, nil
}

// startDetached is StartPrint and StartSend.
func (d *devices) startDetached(
	ctx context.Context, principal string, id string, request httpapi.DevicePrint, start bool,
	acceptWithin time.Duration,
) (httpapi.DevicePrintResult, error) {
	called := time.Now()

	if result, answered, err := d.admitDetached(ctx, principal, id, request, start); answered || err != nil {
		return result, err
	}

	// The caller is answered once, by whoever speaks first. The channel is
	// buffered, so no answer waits on a caller that has gone.
	replies := make(chan printAnswer, 1)
	reply := func(a printAnswer) {
		select {
		case replies <- a:
		default:
		}
	}

	// Detached from the caller's context and bounded by its own deadline: the
	// caller is answered while the file is still moving, so its context is gone
	// long before the transfer is.
	relaying, stop := context.WithTimeout(context.WithoutCancel(ctx), detachedPrintBudget)

	// The start command's record is opened here, before the caller is
	// answered, so the caller holds its id and learns how the start ended on
	// device.command.settled even when this process stops in between.
	held, reserved := d.reserveIf(relaying, principal, id, request, start)

	told := detachedOffer(ctx, called, acceptWithin, request.Path, reserved, reply)

	go func() {
		transfer := ""

		defer d.transfers.releaseDetached()
		defer stop()

		// A driver is code this project did not write, and a panic in it comes
		// up through the relay to the top of this goroutine. Nothing above a
		// goroutine catches one, so the process would end and every printer
		// this server holds would go with it. It is written down here and goes
		// no further. The record of the transfer is already closed by the relay.
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}

			// The caller is answered as well, for a panic raised before the
			// transfer opened. One that comes later finds the caller answered.
			reply(printAnswer{err: driverStopped(request.Path)})

			// The stack is written beside the panic value, because this
			// goroutine is the only place that still holds where the driver
			// stopped.
			d.log.ErrorContext(relaying, "a driver stopped while relaying a print",
				"device_id", id, "transfer_id", transfer, "storage", request.Storage,
				"path", request.Path, "panic", fmt.Sprint(recovered),
				"stack", string(debug.Stack()))
		}()

		told.opened = recording(told.opened, &transfer)

		result, err := d.printing(relaying, principal, id, request, told, start, held)

		// Whatever the relay ended with, a caller that has not been answered
		// is answered now. This is the only way out of the goroutine besides
		// the recovery above, which answers too.
		reply(printAnswer{value: result, err: err})

		printSettled(relaying, d.log, request.Storage, request.Source, err)

		if err != nil {
			d.log.WarnContext(relaying, "a transfer started for a module did not finish",
				"device_id", id, "storage", request.Storage, "path", request.Path, "error", err.Error())
		}
	}()

	select {
	case answered := <-replies:
		return answered.value, answered.err
	case <-ctx.Done():
		return httpapi.DevicePrintResult{}, ctx.Err()
	}
}

// reserveIf reserves the start command of a print that starts, and answers it
// with its id. A send starts nothing and reserves nothing.
func (d *devices) reserveIf(
	ctx context.Context, principal, id string, request httpapi.DevicePrint, start bool,
) (*reservedStart, string) {
	if !start {
		return nil, ""
	}

	held := d.reserveStart(ctx, principal, id, request)
	if held == nil {
		return nil, ""
	}

	return held, held.commandID
}

// recording wraps the callback that learns the transfer's id, so the recovery
// of the relay can name it.
func recording(next func(httpapi.DeviceTransfer), transfer *string) func(httpapi.DeviceTransfer) {
	return func(record httpapi.DeviceTransfer) {
		*transfer = record.TransferID

		if next != nil {
			next(record)
		}
	}
}
