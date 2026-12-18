package xbuddy

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	// downloadPattern is where a printer on Prusa-Connect-SDK-Printer fetches
	// the file START_CONNECT_DOWNLOAD names. The SDK builds the URL from its
	// server setting and this template, so the path is fixed by the SDK.
	downloadPattern = "/p/teams/{team_id}/files/{hash}/raw"
	downloadPrefix  = "/p/teams/"

	// sdkUserAgent starts the User-Agent every Prusa-Connect-SDK-Printer
	// request carries. A printer that sends it fetches files over HTTP and does
	// not know START_INLINE_DOWNLOAD.
	sdkUserAgent = "Prusa-Connect-SDK-Printer/"

	// downloadIdleWindow is how long one write of the file may take, unless
	// WithDownloadIdleWindow says otherwise. It is per write and not per
	// request, so a file of any length is served and a printer that stops
	// reading is still cut off.
	downloadIdleWindow = 60 * time.Second

	downloadBuffer = 32 << 10
)

func isDownload(urlPath string) bool {
	_, _, ok := downloadTarget(urlPath)

	return ok
}

// downloadTarget reads team_id and hash out of a download path.
func downloadTarget(urlPath string) (team, hash string, ok bool) {
	rest, found := strings.CutPrefix(urlPath, downloadPrefix)
	if !found {
		return "", "", false
	}

	parts := strings.Split(rest, "/")
	if len(parts) != 4 || parts[0] == "" || parts[1] != "files" || parts[2] == "" || parts[3] != "raw" {
		return "", "", false
	}

	return parts[0], parts[2], true
}

// handleDownload answers an SDK printer fetching the file it was told to. The
// credentials are the ones /p/ws takes.
func (d *Driver) handleDownload(w http.ResponseWriter, r *http.Request) {
	fingerprint, err := d.registrar.authenticate(r.Header.Get(fingerprintHeader), r.Header.Get(tokenHeader))
	if err != nil {
		http.Error(w, "the printer's credentials were refused", http.StatusUnauthorized)

		return
	}

	team, hash, _ := downloadTarget(r.URL.Path)

	session, found := d.lookup(fingerprint)
	if !found {
		http.NotFound(w, r)

		return
	}

	session.serveDownload(w, r, team, hash)
}

// sdkFetch is how a printer on Prusa-Connect-SDK-Printer takes a file: it
// fetches it over HTTP and not as T frames. idle bounds one write of that file.
type sdkFetch struct {
	on   bool
	idle time.Duration
}

// serveDownload writes the file this session's Send is holding, and answers
// 404 for anything else: another hash, another team, or a transfer that has
// ended.
func (s *Session) serveDownload(w http.ResponseWriter, r *http.Request, team, hash string) {
	s.mu.Lock()
	pending := s.transfer

	found := pending != nil && pending.hash == hash && team == strconv.Itoa(teamID)
	if found {
		// The printer has opened the transfer, as a Buddy board does with its
		// first block request. Its TRANSFER_FINISHED can then be read before
		// the answer to the start command has recorded the transfer id, and
		// endsTheTransfer takes it for this transfer only when this is set.
		pending.bound = true
	}
	s.mu.Unlock()

	if !found {
		http.NotFound(w, r)

		return
	}

	reader, err := pending.content.Open(r.Context(), 0)
	if err != nil {
		s.logDebug(r.Context(), "the file a printer asked for could not be opened",
			slog.String("path", pending.path), slog.String("error", err.Error()))
		http.Error(w, "the file could not be read", http.StatusInternalServerError)

		return
	}

	defer func() { _ = reader.Close() }()

	header := w.Header()
	header.Set("Content-Length", strconv.FormatInt(pending.total, 10))
	header.Set("Content-Type", downloadContentType(pending.path))
	header.Set("Content-Disposition",
		mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(pending.path)}))
	w.WriteHeader(http.StatusOK)

	idle := s.sdk.idle
	if idle <= 0 {
		idle = downloadIdleWindow
	}

	out := &downloadWriter{
		w: w, control: http.NewResponseController(w), pending: pending, closed: s.done, idle: idle,
	}

	// The struct hides a WriterTo, so the file is written a buffer at a time
	// and every write moves the deadline and the progress.
	_, err = io.CopyBuffer(out, struct{ io.Reader }{reader}, make([]byte, downloadBuffer))
	if err != nil {
		s.logDebug(r.Context(), "the file a printer asked for was not served whole",
			slog.String("path", pending.path), slog.String("error", err.Error()))
	}

	pending.report()
}

// errTransferEnded stops a download whose transfer has settled or whose
// session has closed.
var errTransferEnded = errors.New("xbuddy: the transfer has ended")

// downloadWriter writes the file to the printer and counts it into the
// transfer's progress.
type downloadWriter struct {
	w       http.ResponseWriter
	control *http.ResponseController
	pending *transfer
	closed  <-chan struct{}
	idle    time.Duration

	written, unreported int64
}

func (d *downloadWriter) Write(chunk []byte) (int, error) {
	select {
	case <-d.pending.stop:
		return 0, errTransferEnded
	case <-d.closed:
		return 0, errTransferEnded
	default:
	}

	if err := d.control.SetWriteDeadline(time.Now().Add(d.idle)); err != nil &&
		!errors.Is(err, http.ErrNotSupported) {
		return 0, fmt.Errorf("arm the write deadline: %w", err)
	}

	wrote, err := d.w.Write(chunk)

	d.written += int64(wrote)
	d.pending.served.Add(int64(wrote))
	d.pending.raiseCovered(d.written)

	d.unreported += int64(wrote)
	if d.unreported >= progressStep {
		d.pending.report()

		d.unreported = 0
	}

	if err != nil {
		return wrote, fmt.Errorf("write to the printer: %w", err)
	}

	return wrote, nil
}

// raiseCovered records that the first upTo bytes have been served. It never
// lowers the figure, so a second fetch of the same file does not move the
// progress back.
func (t *transfer) raiseCovered(upTo int64) {
	for {
		current := t.covered.Load()
		if upTo <= current || t.covered.CompareAndSwap(current, upTo) {
			return
		}
	}
}

// downloadContentType is one of the types the SDK accepts.
func downloadContentType(name string) string {
	if strings.EqualFold(path.Ext(name), ".gcode") {
		return "text/x.gcode"
	}

	return "application/octet-stream"
}
