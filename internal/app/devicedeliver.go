package app

// The steps a file takes onto a printer once its content is known. A stored
// file and a request body take the same steps: the name check, the transfer
// record and the send.

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// keepBothRenames is how many times a keep_both transfer moves to the next
// free number after the printer refuses its name, before the refusal stands.
// A printer that does not answer the question about a name is offered the next
// number each time, and ten unanswered questions of nameAskBudget fit in the
// 55 s a caller waits.
const keepBothRenames = 10

// defaultAcceptWait is how long a keep_both transfer waits for the printer to
// accept it before it is announced under the name it has. It is under the 60 s
// at which a proxy in front of this server cuts a request.
const defaultAcceptWait = 55 * time.Second

// offer is what the caller of a transfer is told, and when. The zero value is
// a caller that waits for the whole send.
type offer struct {
	// opened is called once the record is written, before the first byte
	// leaves. Nil is nobody.
	opened func(httpapi.DeviceTransfer)
	// accepted is called once, with the final path, when the printer has
	// accepted the transfer: at its first report, or when the send returns.
	// Nil is nobody.
	accepted func(httpapi.DeviceTransfer)
	// early says the caller was answered at the open, so the name may not move.
	early bool
	// within, above zero, is how long the caller waits for the acceptance,
	// counted from the instant from. At that bound an unaccepted transfer is
	// stopped.
	within time.Duration
	// from is when the caller's call began. Zero is the start of the transfer.
	from time.Time
	// caller is the caller's own context, for a caller that waits for the
	// acceptance. Its end before the acceptance stops the transfer, as the
	// bound does. Nil is a caller whose end changes nothing.
	caller context.Context
	// unanswered is called once when the bound stopped the transfer, or when
	// the printer's connection ended before it answered. Nil is nobody.
	unanswered func()
}

// boundedBy is ctx ended by the bound of a caller that waits, counted from
// called. The function it answers releases the context.
func (o offer) boundedBy(ctx context.Context, called time.Time) (context.Context, context.CancelFunc) {
	if o.within <= 0 {
		return ctx, func() {}
	}

	return context.WithDeadline(ctx, called.Add(o.within))
}

// passed reports whether the bound of a caller that waits has run out at the
// moment called began, or the caller has gone.
func (o offer) passed(called time.Time) bool {
	if o.within <= 0 {
		return false
	}

	return time.Until(called.Add(o.within)) <= 0 || (o.caller != nil && o.caller.Err() != nil)
}

// singleUse is the content of a driver that reads a file once. It says
// whether that read has begun.
type singleUse interface {
	spent() bool
}

// canOfferAgain reports whether the content can go to a printer a second time.
func canOfferAgain(content connectorapi.Content) bool {
	once, ok := content.(singleUse)

	return !ok || !once.spent()
}

// unansweredInTime is the answer to a call that waits for the printer when the
// printer has not accepted the file by the bound. Nothing prints.
func unansweredInTime(at string) error {
	return connectorapi.TransferBusy.
		New("the printer did not answer in time").
		With(fault.StringParam("path", at)).
		Wrap(connectorapi.ErrTransferBusy)
}

// deliver puts content on a printer the caller may operate, at upload.Path,
// and records the transfer while it runs. Storage and Source of upload only
// name the file in the record.
//
// A keep_both transfer is announced once the printer has accepted it, and until
// then its name may move: a printer that refuses the name as held is offered
// the file under the next free number. Every other transfer is announced at the
// open.
func (d *devices) deliver(
	ctx context.Context, principal string, entry *device, id string, upload httpapi.DeviceUpload,
	content connectorapi.Content, told offer, reuse bool,
	send func(context.Context, connectorapi.Upload) error,
) (httpapi.DeviceTransfer, error) {
	called := cmp.Or(told.from, time.Now())

	wanted := upload.Path
	heldBack := upload.KeepBoth && !told.early

	// The steps before the open count against the bound of a caller that
	// waits, so a printer that is slow to answer the question about the name
	// cannot hold the call past it.
	asking, done := told.boundedBy(ctx, called)
	defer done()

	// Only asked here. A replace deletes the printer's file below, once every
	// check that can still refuse the send has passed.
	replacing, at, number, err := d.destination(asking, entry, id, upload, content, reuse, heldBack)
	if err != nil {
		return httpapi.DeviceTransfer{}, err
	}

	// keep_both may have moved the file to a free name. Every step below, the
	// record and the event stream included, names the path it lands at.
	upload.Path = at

	// A bound that passed while the name was asked for, or a caller that has
	// gone, refuses the open.
	if told.passed(called) {
		return httpapi.DeviceTransfer{}, unansweredInTime(upload.Path)
	}

	// The transfer runs under a context of this plane's own, derived from the
	// caller's. Cancelling it is how another request stops a transfer: the
	// goroutine that is blocked in Send is the only one that can end it, and
	// this is the handle the stop route pulls.
	sending, cancel := context.WithCancel(ctx)
	defer cancel()

	record, err := d.openTransferRecord(principal, id, upload, content.Size(), cancel)
	if err != nil {
		return httpapi.DeviceTransfer{}, err
	}

	if !heldBack {
		d.announceTransfer(ctx, record)
	}

	if told.opened != nil {
		told.opened(transferOf(record.snapshot()))
	}

	began := time.Now()

	// The register holds one transfer per machine, so a record left behind by
	// a driver that panics refuses every later transfer to that printer for as
	// long as the process runs. Closing it here is what keeps the printer free.
	// The panic then goes on to the goroutine the relay runs on, whose own
	// recovery writes it down: outliveCaller's for a caller over HTTP, and
	// StartPrint's for a print nobody is waiting for.
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}

		d.settleAfterPanic(ctx, record, upload.Path, time.Since(began))

		panic(recovered)
	}()

	// takes records that the printer accepted the transfer. Its first caller
	// fixes the name, announces the transfer and tells the caller.
	takes := func() {
		if !record.accept() {
			return
		}

		d.announceTransfer(ctx, record)

		if told.accepted != nil {
			told.accepted(transferOf(record.snapshot()))
		}
	}

	defer d.watchAcceptance(record, told, called, heldBack, takes)()

	entry.stopPrefetch()

	if replacing != "" {
		err = d.replaceHeld(sending, entry, id, upload.Path, replacing)
	}

	if err == nil {
		upload.Path, err = d.sendRenaming(
			ctx, sending, entry, id, upload, wanted, number, content, record, heldBack, takes, send)
	}

	if err == nil {
		takes()

		// A person who stopped the transfer before the printer accepted it
		// has stopped what the caller that waits was never told began, even
		// when the driver finished the file anyway.
		if told.within > 0 && !record.taken() {
			err = context.Canceled
		}
	}

	d.expireWhenLost(record, told, err)

	d.settleTransferRecord(ctx, record, err, time.Since(began))

	if failure := d.deliveryFailure(entry, id, upload, record, err); failure != nil {
		return httpapi.DeviceTransfer{}, failure
	}

	d.rememberLanded(ctx, entry, id, upload, content)

	return transferOf(record.snapshot()), nil
}

// deliveryFailure is what a caller is told about a transfer that did not finish,
// and nil for one that did. A transfer the bound stopped is the bound's answer
// whichever way the driver ended: it may have failed on the stop, or finished a
// file nobody will print.
func (d *devices) deliveryFailure(
	entry *device, id string, upload httpapi.DeviceUpload, record *liveTransfer, err error,
) error {
	timedOut := record.timedOut()

	if err != nil || timedOut {
		d.fileChanged(entry, verbSend, upload.Path, nil, err)
	}

	switch {
	case timedOut:
		d.copies.forget(id, upload.Path)

		return unansweredInTime(upload.Path)
	case refusedAsHeld(err):
		return nameTaken(id, upload.Path, false, false)
	case err != nil:
		d.copies.forget(id, upload.Path)

		return sendFailure(upload, record, err)
	}

	return nil
}

// replaceHeld deletes the printer's file that the transfer replaces. It is the
// last step before the bytes leave, with the printer's slot already held, so
// nothing this server decides can refuse the send after the printer's file is
// gone.
func (d *devices) replaceHeld(ctx context.Context, entry *device, id, at, replacing string) error {
	d.copies.forget(id, at)

	if err := entry.session.DeleteFile(ctx, replacing); err != nil {
		return fmt.Errorf("replace %s on the printer: %w", replacing, err)
	}

	if replacing != at {
		d.fileChanged(entry, connectorapi.VerbDeleteFile, replacing, nil, nil)
	}

	return nil
}

// rememberLanded records the copy as the printer reports it after a send. It
// is what a later print of the same file is held to, and what its folder's held
// listing gains. A printer that does not say has still reported the transfer
// finished, so the folder gains the file as sent rather than being read whole
// again.
func (d *devices) rememberLanded(
	ctx context.Context, entry *device, id string, upload httpapi.DeviceUpload, content connectorapi.Content,
) {
	asked, done := context.WithTimeout(ctx, landedAskBudget)
	landed, found, _ := heldAt(asked, entry, upload.Path)

	done()

	if found {
		d.copies.remember(id, upload, identityOfContent(content), landed)
	} else {
		landed = connectorapi.File{Size: content.Size()}
	}

	d.fileChanged(entry, verbSend, upload.Path, &landed, nil)
}

// sendRenaming sends content to the printer and answers the path it landed at
// with the error that ended the send. A held-back transfer whose name the
// printer refuses is offered again under the next free number, up to
// keepBothRenames times.
func (d *devices) sendRenaming(
	ctx, sending context.Context, entry *device, id string, upload httpapi.DeviceUpload, wanted string, number int,
	content connectorapi.Content, record *liveTransfer, heldBack bool, takes func(),
	send func(context.Context, connectorapi.Upload) error,
) (string, error) {
	for renames := 0; ; renames++ {
		err := send(sending, connectorapi.Upload{
			Path:     upload.Path,
			Content:  content,
			Progress: d.reportProgress(ctx, record, takes),
		})

		if err == nil || !heldBack || renames == keepBothRenames || sending.Err() != nil ||
			!refusedAsHeld(err) || !canOfferAgain(content) {
			return upload.Path, err
		}

		next, taken, free := d.freeName(sending, entry, wanted, number+1, true)
		if !free || !record.moveTo(next) {
			return upload.Path, err
		}

		d.log.WarnContext(ctx, "the printer refused a name it did not list, so the file is offered under the next",
			slog.String("device", id), slog.String("refused", upload.Path), slog.String("next", next))

		upload.Path, number = next, taken
	}
}

// watchAcceptance starts the timers that end the wait for the printer to
// accept a transfer and answers the function that stops them. A caller that
// waits is bound by told.within from called and by its own context. Any other held-back
// transfer is taken as accepted after acceptWait.
func (d *devices) watchAcceptance(
	record *liveTransfer, told offer, called time.Time, heldBack bool, takes func(),
) func() {
	switch {
	case told.within > 0:
		bound := time.AfterFunc(time.Until(called.Add(told.within)), func() {
			d.expireUnanswered(record, told)
		})

		if told.caller == nil {
			return func() { bound.Stop() }
		}

		gone := context.AfterFunc(told.caller, func() { d.expireUnanswered(record, told) })

		return func() {
			bound.Stop()
			gone()
		}
	case heldBack:
		fixed := time.AfterFunc(d.acceptWait, takes)

		return func() { fixed.Stop() }
	}

	return func() {}
}

// expireWhenLost answers a caller that waits for the acceptance when the printer
// dropped its connection before it answered, as the transfer has been told to
// stop.
func (d *devices) expireWhenLost(record *liveTransfer, told offer, err error) {
	if err != nil && told.within > 0 && fault.HasCode(err, connectorapi.CommandUnanswered.Code()) {
		d.expireUnanswered(record, told)
	}
}

// expireUnanswered stops a transfer the printer has not accepted and tells the
// caller that waits for the acceptance. An acceptance that came first wins.
func (d *devices) expireUnanswered(record *liveTransfer, told offer) {
	if !record.expire("the printer did not answer in time") {
		return
	}

	if told.unanswered != nil {
		told.unanswered()
	}
}
