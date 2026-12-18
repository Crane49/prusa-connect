package app

// A file sent to a name the printer's storage already holds.
//
// A printer refuses a transfer to a name its storage holds and keeps the file
// there (Prusa-Firmware-Buddy src/transfers/transfer.cpp, Transfer::begin). So
// the server asks the printer about the destination before it sends, and
// decides there what the transfer would otherwise fail on.

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// errHeldSame says the printer already holds the very file a print would
// send, so nothing is sent and the print starts on that copy.
var errHeldSame = errors.New("the printer already holds this file")

// machineFileExists is the word a Buddy printer refuses a transfer to a name it
// holds with.
const machineFileExists = "FILE_EXISTS"

// destination decides what happens to the file the printer holds where an
// upload lands, and answers the path to delete before the send, the path the
// file lands at and the number that path carries, which is 0 for the name asked
// for. It only asks: nothing is deleted here.
//
// Nothing there, or a printer that does not answer, decides nothing, and the
// transfer answers for itself. A file there is the one this upload would send
// only when reuse is set and this process sent that very version there and the
// printer's copy has not changed since; that is errHeldSame. An upload that
// says keep_both lands at the first free name instead, as freeName finds it.
// Anything else is refused with FILE_NAME_TAKEN unless the upload says
// replace, and then the path to delete is the printer's file. A folder is
// never deleted to make room, with or without replace, and the refusal says a
// folder holds the name.
//
// renamable says the transfer can still move to another name after the printer
// refuses its own, which is what a question may be given up on. A caller that
// was answered at the open cannot be offered another name, so its questions
// wait for the printer as long as the caller does.
func (d *devices) destination(
	ctx context.Context, entry *device, id string, upload httpapi.DeviceUpload,
	content connectorapi.Content, reuse, renamable bool,
) (replacing, at string, number int, err error) {
	asking := ctx
	if renamable {
		var done context.CancelFunc

		asking, done = context.WithTimeout(ctx, cmp.Or(d.nameAsk, nameAskBudget))
		defer done()
	}

	held, found, unanswered := heldAt(asking, entry, upload.Path)
	if !found {
		if unanswered != nil && renamable {
			d.logUnanswered(ctx, id, upload.Path, unanswered)
		}

		return "", upload.Path, 0, nil
	}

	if reuse && !upload.Replace && !held.Folder && d.copies.holds(id, upload, identityOfContent(content), held) {
		return "", upload.Path, 0, errHeldSame
	}

	if upload.KeepBoth {
		name, taken, free := d.freeName(ctx, entry, upload.Path, 1, renamable)
		if !free {
			return "", "", 0, nameTaken(id, upload.Path, false, false)
		}

		return "", name, taken, nil
	}

	if !upload.Replace || held.Folder {
		return "", "", 0, nameTaken(id, upload.Path, held.ReadOnly, held.Folder)
	}

	return held.Path, upload.Path, 0, nil
}

// nameAskBudget bounds one question about a name keep_both may land on. A
// printer that has not answered by then is taken to hold nothing there, and
// its own answer to the offer decides.
const nameAskBudget = 5 * time.Second

// freeNameTries bounds how many numbered names keep_both asks the printer
// about. Each one is a listing of one path.
//
// The probe is linear, one listing per number. A printer that holds every
// one of them is refused after the last.
const freeNameTries = 99

// freeName finds the first name from number from on that the printer holds
// nothing at, numbering the file: part.bgcode becomes part[1].bgcode, then
// part[2].bgcode. It answers the name and its number. The printer fetches one
// file at a time, so no transfer of this server can take the name between the
// probe and the send.
//
// A question the printer leaves unanswered ends the asking and its name is
// offered, because the printer decides when it is sent. renamable is that of
// destination: a question about a transfer that cannot be renamed later is
// not given up on at nameAskBudget.
func (d *devices) freeName(
	ctx context.Context, entry *device, at string, from int, renamable bool,
) (string, int, bool) {
	for n := from; n <= freeNameTries; n++ {
		candidate := numberedName(at, n)

		asking := ctx
		done := func() {}

		if renamable {
			asking, done = context.WithTimeout(ctx, cmp.Or(d.nameAsk, nameAskBudget))
		}

		_, held, unanswered := heldAt(asking, entry, candidate)

		done()

		if unanswered != nil {
			if renamable {
				d.logUnanswered(ctx, entry.id, candidate, unanswered)
			}

			return candidate, n, true
		}

		if !held {
			return candidate, n, true
		}
	}

	return "", 0, false
}

// logUnanswered says a question about a name went unanswered, which sends the
// name to the printer as it is.
func (d *devices) logUnanswered(ctx context.Context, device, at string, err error) {
	d.log.DebugContext(ctx, "the printer did not answer the question about a name, so it is offered as it is",
		slog.String("device", device), slog.String("path", at), slog.String("error", err.Error()))
}

// numberedName puts [n] before the file's extension, keeping a two-part
// extension such as .gcode.gz whole.
func numberedName(at string, n int) string {
	dir, name := path.Split(at)

	extension := path.Ext(name)
	if strings.HasSuffix(strings.ToLower(name), ".gcode.gz") {
		extension = name[len(name)-len(".gcode.gz"):]
	}

	return dir + strings.TrimSuffix(name, extension) + "[" + strconv.Itoa(n) + "]" + extension
}

// nameTaken refuses a send onto a name the printer holds. readOnly is the
// printer listing its file read-only, which it refuses to delete. folder is a
// folder holding the name, which is never deleted either. Callers that did not
// see what holds the name pass false for both.
func nameTaken(id, at string, readOnly, folder bool) error {
	message := "a file of that name is already on the printer"
	if folder {
		message = "a folder of that name is already on the printer"
	}

	return fault.PrinterFileNameTaken.
		New(message).
		With(
			fault.StringParam("device_id", id), fault.StringParam("path", at),
			fault.BoolParam("read_only", readOnly),
			fault.BoolParam("folder", folder),
		)
}

// refusedAsHeld reports whether a failed transfer is the printer refusing a
// name it holds, which the probe before the send could not see.
//
// It reads the fault code and the machine's reason, and not the error a driver
// wrapped: a driver in a module process loses what a fault wrapped, and the
// code and the params are what its wire carries.
func refusedAsHeld(err error) bool {
	if !fault.HasCode(err, connectorapi.TransferRefused.Code()) {
		return false
	}

	carried, ok := errors.AsType[*fault.Fault](err)
	if !ok {
		return false
	}

	for _, param := range carried.Params() {
		if param.Key == "machine_reason" && param.Value.String() == machineFileExists {
			return true
		}
	}

	return false
}

// heldAt asks the printer about the one path a file lands on. It reports the
// entry and true when the printer holds one there, and false when it holds
// nothing there or does not answer. unanswered is nil for a printer that says
// it holds nothing at the path, and the printer's error for one that does not
// say.
//
// It asks about that path and not about its folder. A folder on a full USB
// stick takes seconds to list, and one entry is all this needs.
func heldAt(ctx context.Context, entry *device, at string) (held connectorapi.File, found bool, unanswered error) {
	listing, err := entry.session.List(ctx, at)
	if err != nil {
		if errors.Is(err, connectorapi.ErrNothingAtPath) {
			return connectorapi.File{}, false, nil
		}

		return connectorapi.File{}, false, err
	}

	held = listing.Directory
	if !namesFile(held, path.Base(at)) {
		return connectorapi.File{}, false, nil
	}

	return held, true, nil
}

// namesFile reports whether an entry is the file a name addresses. The storage
// is FAT, where one name in two spellings is one entry, so it is matched
// without case against the long name and the short one.
func namesFile(entry connectorapi.File, name string) bool {
	for _, spelling := range []string{entry.DisplayName, entry.Name, path.Base(entry.Path)} {
		if spelling != "" && strings.EqualFold(spelling, name) {
			return true
		}
	}

	return false
}

// identityOfContent is the version of the stored file a transfer reads, and
// empty for a source that cannot say.
func identityOfContent(content connectorapi.Content) string {
	versioned, ok := content.(interface{ Identity() string })
	if !ok {
		return ""
	}

	return versioned.Identity()
}

// sentCopies remembers, per printer and destination, which version of which
// stored file this process sent there and how the printer reported the copy
// afterwards. The zero value is ready to use.
//
// It lives in memory. After a restart nothing is remembered and the person is
// asked, which costs a question and never a wrong print.
type sentCopies struct {
	mu     sync.Mutex
	copies map[sentKey]sentCopy
}

// sentKey is a destination on one printer. The path is folded to lower case,
// because the storage is FAT and finds a name without regard to case.
type sentKey struct {
	device string
	path   string
}

type sentCopy struct {
	// at is the destination as it was sent, which names the file in the
	// spelling the caller used.
	at       string
	storage  string
	source   string
	identity string
	size     int64
	modified int64
}

// sentCopiesLimit bounds the memo. Each entry is a few short strings.
//
// ponytail: a full memo forgets an arbitrary entry, and that print asks once
// more; a least-recently-used order is the upgrade if that ever shows.
const sentCopiesLimit = 4096

func keyOf(device, at string) sentKey {
	return sentKey{device: device, path: strings.ToLower(at)}
}

// remember records the copy the printer reports after a send. A version with
// no identity, or a printer copy with no time, is not remembered, so it is
// never taken for the same file later.
func (c *sentCopies) remember(device string, upload httpapi.DeviceUpload, identity string, held connectorapi.File) {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := keyOf(device, upload.Path)

	if identity == "" || held.Modified == 0 {
		delete(c.copies, key)

		return
	}

	if c.copies == nil {
		c.copies = make(map[sentKey]sentCopy)
	}

	if _, kept := c.copies[key]; !kept && len(c.copies) >= sentCopiesLimit {
		for other := range c.copies {
			delete(c.copies, other)

			break
		}
	}

	c.copies[key] = sentCopy{
		at: upload.Path, storage: upload.Storage, source: upload.Source, identity: identity,
		size: held.Size, modified: held.Modified,
	}
}

// forget drops what is remembered for a destination whose copy is gone or
// unknown.
func (c *sentCopies) forget(device, at string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.copies, keyOf(device, at))
}

// holds reports whether the printer's copy is the one this process sent from
// the same version of the same stored file. The printer's own length and
// modification time must be what it reported right after that send, so a file
// put there since, by hand or by another client, is not taken for it.
//
// The destination is matched the way the printer's entry is: in the same
// folder, by either of the file's names and without regard to case.
func (c *sentCopies) holds(device string, upload httpapi.DeviceUpload, identity string, held connectorapi.File) bool {
	if identity == "" {
		return false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	sent, found := c.copies[keyOf(device, upload.Path)]
	if !found {
		sent, found = c.sameFolderLocked(device, upload.Path, held)
	}

	return found &&
		sent.storage == upload.Storage &&
		sent.source == upload.Source &&
		sent.identity == identity &&
		sent.size == held.Size &&
		sent.modified == held.Modified
}

// sameFolderLocked finds a copy sent to the folder of at under a name the
// printer's entry also answers to, such as its 8.3 spelling. The caller holds
// the lock.
func (c *sentCopies) sameFolderLocked(device, at string, held connectorapi.File) (sentCopy, bool) {
	folder := strings.ToLower(path.Dir(at))

	for key, sent := range c.copies {
		if key.device == device && strings.ToLower(path.Dir(sent.at)) == folder && namesFile(held, path.Base(sent.at)) {
			return sent, true
		}
	}

	return sentCopy{}, false
}
