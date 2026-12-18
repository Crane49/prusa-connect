// Package link answers the PrusaLink requests PrusaSlicer 2 sends to a
// printer: the version check, the storage list and the upload of a file.
//
// One address serves one printer of this server. The printer is the
// {printer} segment of the path, so a person adds one physical printer in
// PrusaSlicer for each printer here, each with its own address.
//
// Every upload goes to the printer through the host's device door. One with
// Print-After-Upload starts there, and one without it only lands on the
// printer's USB drive, as PrusaLink's Upload does.
package link

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// The storage PrusaSlicer uploads to. The slicer reads its path from the
// storage list and puts it into the upload address as /local.
const (
	storageName = "local"
	storagePath = "/" + storageName
)

// The bounds a file name is held to. The printer keeps the file on its USB
// drive, so a name holds no character a FAT file system refuses: none of
// \ / : * ? " < > | and no control character. A trailing dot or space, which
// FAT drops, leaves no print extension, so the extension check refuses such
// a name. A name also holds no invisible formatting character, such as U+202E
// that shows the rest of the name reversed, so the name on the printer's
// screen is the name that was sent.
const (
	maxFileNameBytes   = 248
	forbiddenNameChars = "\\/:*?\"<>|"
)

// The bounds a folder is held to. Each segment is a name on the USB drive, so
// it is held to the same bytes as a file name, and the whole target is held
// to the longest path the core takes.
const (
	maxTargetBytes = 1024
	usbRoot        = "/usb"
)

// folderWait is how long an upload waits for the printer to say whether a
// folder exists. A printer that is slow to read a large folder is not told
// the folder is missing: the upload is answered as busy and a retry finds the
// folder held.
const folderWait = 15 * time.Second

// printExtensions are the file extensions a Prusa printer prints.
//
//nolint:gochecknoglobals // a fixed set, read-only.
var printExtensions = map[string]bool{
	"bgcode": true, "bgc": true, "bg": true, "gcode": true, "gco": true, "g": true,
}

// printableStates are the states of a printer that starts a print now. This
// server has no print queue, so a printer in any other state refuses the file.
//
//nolint:gochecknoglobals // a fixed set, read-only.
var printableStates = map[string]bool{"READY": true, "IDLE": true, "FINISHED": true, "STOPPED": true}

// Printer is what the module reads of one printer.
type Printer struct {
	ID    string
	Name  string
	Model string
	State string
}

// Fleet is the part of the host's device door this package calls.
type Fleet interface {
	// Printer reads one printer principal may see.
	Printer(ctx context.Context, principal, id string) (Printer, error)
	// Print sends a file of the module's print folder to a printer and starts
	// it, as principal. source is relative to the print folder, and target is
	// where the file lands on the printer, or a free name beside it when the
	// printer holds a file there.
	// storage is the storage of this server source is in, and empty for the
	// print folder, which the host deletes the file from once it landed.
	//
	// It returns once the printer has taken the file. accept is the longest
	// it waits for that. At the bound the host stops the transfer, nothing
	// prints, and the answer is ErrBusy.
	Print(ctx context.Context, principal, id, storage, source, target string, accept time.Duration) error
	// Send is Print without the start: the file only lands on the printer.
	Send(ctx context.Context, principal, id, storage, source, target string, accept time.Duration) error
	// Folder asks whether the printer holds the folder at target, such as
	// /usb/models. nil means it does. ErrNoFolder means it did not open as a
	// folder, and ErrFolderUnread means the read did not finish.
	Folder(ctx context.Context, principal, id, target string) error
}

// Access answers whether a person may print on a printer.
type Access interface {
	MayPrint(ctx context.Context, principal, printer string) (bool, error)
}

// The refusals Fleet and Access report.
var (
	ErrNoPrinter    = errors.New("link: no such printer")
	ErrDenied       = errors.New("link: the person may not do that")
	ErrNameTaken    = errors.New("link: the printer holds a file of that name")
	ErrNotReady     = errors.New("link: the printer is not ready to print")
	ErrPrintRefused = errors.New("link: the printer refused to start the print")
	ErrBusy         = errors.New("link: the printer or the server is busy")
	ErrNoStorage    = errors.New("link: no such storage")
	// ErrNoFolder is a folder the printer did not open as a folder. The host
	// gives no cause for a failed listing, so this covers a folder that is
	// missing and any other failure to read it.
	ErrNoFolder = errors.New("link: the printer could not open the folder")
	// ErrFolderUnread is a folder read that did not finish.
	ErrFolderUnread = errors.New("link: the printer did not finish reading the folder")
	// ErrCannotAsk is an Access the operator did not let the module ask. The
	// print itself is then the check.
	ErrCannotAsk = errors.New("link: the module may not ask whether a person may print")
)

// Options are what New needs.
type Options struct {
	Fleet  Fleet
	Access Access
	// Files saves an upload in a storage of this server for a printer whose
	// person turned Save to storage on.
	Files Files
	// Data is the module's data folder. It holds the print folder and the
	// folder a form upload is unpacked into.
	Data string
	// Version is the module's own version, reported as the server version.
	Version string
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
	// FolderWait is how long a folder check may take. Zero is folderWait.
	FolderWait time.Duration
}

// Service answers the PrusaLink requests.
type Service struct {
	fleet   Fleet
	access  Access
	files   Files
	data    string
	version string
	now     func() time.Time
	// folderWait bounds a folder check.
	folderWait time.Duration

	next atomic.Uint64
	// keepMu guards keepFile.
	keepMu sync.Mutex
	// seenMu guards seen, which is seenFile once read.
	seenMu sync.Mutex
	seen   map[string]time.Time
}

// New returns a Service.
func New(opts Options) *Service {
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	wait := opts.FolderWait
	if wait <= 0 {
		wait = folderWait
	}

	return &Service{
		fleet: opts.Fleet, access: opts.Access, files: opts.Files,
		data: opts.Data, version: opts.Version, now: now, folderWait: wait,
	}
}

// Version answers GET api/version. PrusaSlicer reads api and text, and from
// capabilities whether it may send the file with PUT. It is told no, so the
// slicer sends a form, which carries the folder in a field and not in the
// address. The printer is read first, so a wrong address or a credential that cannot see the printer fails
// the slicer's connection test.
func (s *Service) Version(w http.ResponseWriter, r *http.Request, principal, printerID string) {
	printer, err := s.fleet.Printer(r.Context(), principal, printerID)
	if err != nil {
		refusal(printerID, err).Write(w)

		return
	}

	s.markSeen(printer.ID)

	writeJSON(w, http.StatusOK, map[string]any{
		"api":      "2.0.0",
		"server":   s.version,
		"original": "PrusaLink " + printer.Model,
		"text":     "PrusaLink",
		"hostname": printer.Name,
		"capabilities": map[string]any{
			"upload-by-put": false,
		},
	})
}

// Storage answers GET api/v1/storage: one storage that is never full. The
// printer reports no free space through this server, and the printer itself
// refuses a file it has no room for.
func (s *Service) Storage(w http.ResponseWriter, r *http.Request, principal, printerID string) {
	printer, err := s.fleet.Printer(r.Context(), principal, printerID)
	if err != nil {
		refusal(printerID, err).Write(w)

		return
	}

	s.markSeen(printer.ID)

	writeJSON(w, http.StatusOK, map[string]any{
		"storage_list": []map[string]any{{
			"path":      storagePath,
			"name":      printer.Name,
			"type":      "LOCAL",
			"read_only": false,
			"available": true,
		}},
	})
}

// Upload is one file as it arrived, before the module acts on it.
type Upload struct {
	Principal string
	Printer   string
	Storage   string
	// Name is the file's name, with no folder.
	Name string
	// Folder is the folder on the printer's USB drive the file goes into,
	// with / between segments and none at either end. Empty is the root.
	Folder string
	// File is the body, relative to the data folder.
	File string
	// Print reports Print-After-Upload, or print=true in a form.
	Print bool

	// began is when the request reached this module, which the time the
	// printer is given to answer is counted from.
	began time.Time
}

// Put answers PUT api/v1/files/{storage}/{name}. The host wrote the body to
// bodyFile, relative to the data folder. When the operator did not approve
// the staged route, bodyFile is empty and the body is on the request.
func (s *Service) Put(w http.ResponseWriter, r *http.Request, upload Upload) {
	upload.began = s.now()

	file, err := s.bodyOf(r, upload.File)
	if err != nil {
		refusal(upload.Printer, err).Write(w)

		return
	}
	defer s.discard(file)

	upload.File = file
	upload.Print = truthy(r.Header.Get("Print-After-Upload"))

	s.finish(r.Context(), w, upload)
}

// Post answers POST api/files/{storage}, the form PrusaSlicer sends when the
// version answer says it may not use PUT: the file in the part named file,
// the folder in path and print=true to start it.
func (s *Service) Post(w http.ResponseWriter, r *http.Request, upload Upload) {
	upload.began = s.now()

	body, err := s.bodyOf(r, upload.File)
	if err != nil {
		refusal(upload.Printer, err).Write(w)

		return
	}
	defer s.discard(body)

	posted, err := s.unpack(r.Header.Get("Content-Type"), body)
	if err != nil {
		refusal(upload.Printer, err).Write(w)

		return
	}
	defer s.discard(posted.file)

	upload.File = posted.file
	upload.Name = posted.name
	upload.Folder = posted.folder
	upload.Print = posted.print

	s.finish(r.Context(), w, upload)
}

// finish checks the upload and sends it to the printer.
func (s *Service) finish(ctx context.Context, w http.ResponseWriter, upload Upload) {
	printer, err := s.fleet.Printer(ctx, upload.Principal, upload.Printer)
	if err != nil {
		refusal(upload.Printer, err).Write(w)

		return
	}

	if upload.Storage != storageName {
		refusal(upload.Printer, ErrNoStorage).Write(w)

		return
	}

	if bad, refused := checkName(upload.Name); refused {
		bad.Write(w)

		return
	}

	if bad, refused := checkFolder(upload.Folder, upload.Name); refused {
		bad.Write(w)

		return
	}

	if err = s.deliver(ctx, upload, printer); err != nil {
		if errors.Is(err, ErrNoFolder) {
			noFolder(upload.Printer, upload.Folder, err).Write(w)

			return
		}

		refusal(upload.Printer, err).Write(w)

		return
	}

	w.WriteHeader(http.StatusCreated)
}

// deliver moves the file into the print folder and sends it to the printer,
// started when the upload asked for a print. A printer that already holds a
// file of that name gets the file under a free name the host picks, because
// PrusaSlicer always asks to overwrite and the printer keeps the file it has.
// A file that only lands may go to a busy printer, as with PrusaLink.
func (s *Service) deliver(ctx context.Context, upload Upload, printer Printer) error {
	if err := s.mayOperate(ctx, upload.Principal, printer.ID); err != nil {
		return err
	}

	if upload.Print && !printableStates[printer.State] {
		return fmt.Errorf("%w: it is %s", ErrNotReady, strings.ToLower(printer.State))
	}

	target := path.Join(usbRoot, upload.Folder, upload.Name)

	if err := s.checkTarget(ctx, upload); err != nil {
		return err
	}

	body := filepath.Join(s.data, filepath.FromSlash(upload.File))
	info, statErr := os.Stat(body)
	if statErr != nil {
		return fmt.Errorf("read the upload: %w", statErr)
	}

	if info.Size() == 0 {
		return errEmpty
	}

	keep, err := s.keepOf(printer.ID)
	if err != nil {
		return err
	}

	if keep.Storage != "" && s.files != nil {
		return s.deliverKept(ctx, upload, keep, body, info.Size())
	}

	s.Sweep()

	folder := strconv.FormatUint(s.next.Add(1), 10) + "-" + strconv.FormatInt(s.now().UnixNano(), 36)
	source := path.Join(folder, upload.Name)
	kept := filepath.Join(s.data, printFolder, filepath.FromSlash(source))

	if err = os.MkdirAll(filepath.Dir(kept), 0o750); err != nil {
		return fmt.Errorf("make the print folder: %w", err)
	}

	if err = os.Rename(body, kept); err != nil {
		return fmt.Errorf("move the file into the print folder: %w", err)
	}

	send := s.fleet.Send
	if upload.Print {
		send = s.fleet.Print
	}

	err = send(ctx, upload.Principal, upload.Printer, "", source, target, s.acceptLeft(upload.began))
	if refusedBeforeTransfer(err) {
		_ = os.RemoveAll(filepath.Dir(kept))
	}

	return err
}

// The time one upload aims to take to answer PrusaSlicer, and the least a
// printer is given when the work before it used most of that. A proxy in front
// of this server commonly cuts a request at 60 s, so the answer aims to come
// before that.
const (
	answerGoal  = 55 * time.Second
	answerFloor = 10 * time.Second
)

// acceptLeft is how long the printer has to take the file: what is left of the
// goal since the request began, and never less than the floor.
func (s *Service) acceptLeft(began time.Time) time.Duration {
	if began.IsZero() {
		return answerGoal
	}

	return max(answerGoal-s.now().Sub(began), answerFloor)
}

// checkTarget asks the printer for the folder of an upload. An upload with no
// folder asks nothing. A read that outlasts folderWait, or that did not
// finish, is answered as a busy printer. The read holds the printer's one
// command slot, so a send now would wait behind it and reach the accept
// bound. The core goes on with the read after the call ends, so a retry finds
// the folder held.
func (s *Service) checkTarget(ctx context.Context, upload Upload) error {
	if upload.Folder == "" {
		return nil
	}

	asked, cancel := context.WithTimeout(ctx, s.folderWait)
	defer cancel()

	err := s.fleet.Folder(asked, upload.Principal, upload.Printer, path.Join(usbRoot, upload.Folder))

	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrFolderUnread), ctx.Err() == nil && asked.Err() != nil:
		return fmt.Errorf("%w: the folder read did not finish", ErrBusy)
	}

	return err
}

// refusedBeforeTransfer reports a print the host refused before the printer
// could start reading the file, so the file can go at once. After any other
// failure, such as the slicer going away mid-call, the printer may be reading
// it, and the sweep removes it later.
func refusedBeforeTransfer(err error) bool {
	for _, refusal := range []error{ErrNoPrinter, ErrDenied, ErrNameTaken, ErrNotReady, ErrPrintRefused, ErrBusy} {
		if errors.Is(err, refusal) {
			return true
		}
	}

	return false
}

// mayOperate refuses a person who may not operate the printer before the
// printer is asked.
func (s *Service) mayOperate(ctx context.Context, principal, printer string) error {
	if s.access == nil {
		return nil
	}

	allowed, err := s.access.MayPrint(ctx, principal, printer)

	switch {
	case errors.Is(err, ErrCannotAsk):
		// The send itself is the check.
		return nil
	case err != nil:
		return err
	case !allowed:
		return ErrDenied
	}

	return nil
}

// checkName holds a name to what a printer prints and what its USB drive
// keeps.
func checkName(name string) (Reply, bool) {
	switch {
	case name == "" || name == "." || name == "..":
		return badRequest("The upload names no file."), true
	case !printExtensions[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))]:
		return Reply{
			status:  http.StatusUnsupportedMediaType,
			title:   "Unsupported Media Type",
			message: "Only a .gcode or .bgcode file can be sent to a printer.",
		}, true
	case strings.ContainsAny(name, forbiddenNameChars) || hidesCharacters(name):
		return badRequest("The file name holds a character a printer does not accept."), true
	case len(name) > maxFileNameBytes:
		return badRequest("The file name is too long."), true
	}

	return Reply{}, false
}

// checkFolder holds a folder to what a printer's USB drive keeps: each
// segment is a name that checkName would take for a file, without the
// extension rule, and does not end in a dot or a space, which FAT drops.
func checkFolder(folder, name string) (Reply, bool) {
	if folder == "" {
		return Reply{}, false
	}

	if len(usbRoot)+1+len(folder)+1+len(name) > maxTargetBytes {
		return badRequest("The folder is too long."), true
	}

	for segment := range strings.SplitSeq(folder, "/") {
		switch {
		case segment == "" || segment == "." || segment == "..":
			return badRequest("The folder holds an empty segment, a . or a .."), true
		case strings.ContainsAny(segment, forbiddenNameChars) || hidesCharacters(segment):
			return badRequest("The folder holds a character a printer does not accept."), true
		case strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " "):
			return badRequest("A folder name must not end in a dot or a space."), true
		case len(segment) > maxFileNameBytes:
			return badRequest("A folder name is too long."), true
		}
	}

	return Reply{}, false
}

// hidesCharacters reports a name that is not UTF-8 or holds a control or an
// invisible formatting character.
func hidesCharacters(name string) bool {
	if !utf8.ValidString(name) {
		return true
	}

	return strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}

// truthy reads a structured-field boolean, ?1, and the forms older releases
// of PrusaSlicer and other clients send.
func truthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "?1", "1", "true", "yes":
		return true
	}

	return false
}
