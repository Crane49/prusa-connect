package xbuddy_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/prusa3d/prusa-connect/internal/connector/xbuddy"
	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/internal/printer/profile"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// sdkPrinter is a printer on Prusa-Connect-SDK-Printer (master 3fd4d4d), cut
// down to what a file transfer touches. Each part is the SDK's:
//
//   - headers: Printer.make_headers (__init__.py)
//   - registration: Printer.register and models.Register
//   - frames: Printer.handle_ws_message and models.Event.to_payload, so
//     transfer_id and command_id ride top level and the rest under data
//   - a command: Command.check_state, accept and __call__, so ACCEPTED first
//     and then the handler's event, or REJECTED "Unknown command"
//   - START_CONNECT_DOWNLOAD: Printer.start_connect_download, Transfer.start
//     and DownloadMgr.download and _save (download.py)
//   - SEND_FILE_INFO: Printer.get_file_info and fileinfo.file_info
type sdkPrinter struct {
	server string
	client *http.Client
	dialer *websocket.Dialer

	fingerprint string
	token       string

	// hold answers START_CONNECT_DOWNLOAD and fetches nothing, so a case can
	// make the requests itself while the server is holding the file.
	hold bool
	url  chan string

	// fetchFirst fetches the whole file and sends TRANSFER_FINISHED before
	// the answer to START_CONNECT_DOWNLOAD. The SDK queues the answer first,
	// and the server can still act on it after the fetch has counted bytes
	// and the end has been read, so this is that window made certain.
	fetchFirst bool

	writeMu sync.Mutex
	conn    *websocket.Conn

	mu       sync.Mutex
	files    map[string][]byte
	asked    []string
	response *http.Response
}

func newSDKPrinter(server *httptest.Server) *sdkPrinter {
	dialer := &websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	if transport, ok := server.Client().Transport.(*http.Transport); ok && transport.TLSClientConfig != nil {
		dialer.TLSClientConfig = transport.TLSClientConfig.Clone()
	}

	return &sdkPrinter{
		server:      server.URL,
		client:      server.Client(),
		dialer:      dialer,
		fingerprint: "sdk-fingerprint-" + strconv.FormatUint(rand.Uint64(), 16),
		url:         make(chan string, 1),
		files:       map[string][]byte{},
	}
}

// headers is Printer.make_headers.
func (p *sdkPrinter) headers() http.Header {
	header := http.Header{}
	header.Set("Fingerprint", p.fingerprint)
	header.Set("Timestamp", strconv.FormatFloat(float64(time.Now().Unix()), 'f', 1, 64))
	header.Set("User-Agent", "Prusa-Connect-SDK-Printer/0.9.0dev0")
	header.Set("User-Agent-Printer", "6.1.0")
	header.Set("User-Agent-Version", "1.3.78")

	if p.token != "" {
		header.Set("Token", p.token)
	}

	return header
}

func (p *sdkPrinter) request(ctx context.Context, method, url string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}

	req.Header = p.headers()

	return p.client.Do(req)
}

// register is Printer.register and the Register loop object polling on the
// code until the operator decides.
func (p *sdkPrinter) register(ctx context.Context, approve func()) error {
	body, _ := json.Marshal(map[string]string{
		"sn": "SN-HT90-1", "fingerprint": p.fingerprint, "printer_type": "6.1.0", "firmware": "1.3.78",
	})

	res, err := p.request(ctx, http.MethodPost, p.server+"/p/register", bytes.NewReader(body))
	if err != nil {
		return err
	}

	_ = res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("register answered %d", res.StatusCode)
	}

	code := res.Header.Get("Code")

	approve()

	for range 100 {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, p.server+"/p/register", nil)
		req.Header = p.headers()
		req.Header.Set("Code", code)

		poll, pollErr := p.client.Do(req)
		if pollErr != nil {
			return pollErr
		}

		_ = poll.Body.Close()

		if poll.StatusCode == http.StatusOK {
			p.token = poll.Header.Get("Token")

			return nil
		}

		time.Sleep(10 * time.Millisecond)
	}

	return errors.New("the registration was never approved")
}

// connect dials /p/ws the way Printer.ensure_ws_connected does.
func (p *sdkPrinter) connect(ctx context.Context) error {
	wsURL := strings.Replace(strings.Replace(p.server, "https://", "wss://", 1), "http://", "ws://", 1) + "/p/ws"

	conn, res, err := p.dialer.DialContext(ctx, wsURL, p.headers())
	if res != nil {
		_ = res.Body.Close()
	}

	if err != nil {
		return err
	}

	p.conn = conn

	go p.loop()

	return nil
}

func (p *sdkPrinter) close() {
	if p.conn != nil {
		_ = p.conn.Close()
	}
}

// send is PrinterWS.send of models.Event.to_payload.
func (p *sdkPrinter) send(event, source string, commandID uint32, transferID int64, data map[string]any) {
	payload := map[string]any{"event": event, "source": source, "data": data}
	if commandID != 0 {
		payload["command_id"] = commandID
	}

	if transferID != 0 {
		payload["transfer_id"] = transferID
	}

	encoded, _ := json.Marshal(payload)

	p.writeMu.Lock()
	defer p.writeMu.Unlock()

	_ = p.conn.WriteMessage(websocket.TextMessage, encoded)
}

func (p *sdkPrinter) loop() {
	for {
		_, message, err := p.conn.ReadMessage()
		if err != nil {
			return
		}

		if len(message) < 9 || message[0] != 'J' {
			continue
		}

		id, err := strconv.ParseUint(string(message[1:9]), 16, 32)
		if err != nil {
			continue
		}

		var command struct {
			Command string         `json:"command"`
			Kwargs  map[string]any `json:"kwargs"`
		}
		if json.Unmarshal(message[9:], &command) != nil {
			continue
		}

		p.mu.Lock()
		p.asked = append(p.asked, command.Command)
		p.mu.Unlock()

		p.send("ACCEPTED", "CONNECT", uint32(id), 0, map[string]any{})
		p.handle(uint32(id), command.Command, command.Kwargs)
	}
}

func (p *sdkPrinter) handle(id uint32, command string, kwargs map[string]any) {
	switch command {
	case "START_CONNECT_DOWNLOAD":
		p.startConnectDownload(id, kwargs)
	case "SEND_FILE_INFO":
		path, _ := kwargs["path"].(string)

		p.mu.Lock()
		data, found := p.files[path]
		p.mu.Unlock()

		if !found {
			p.send("REJECTED", "CONNECT", id, 0, map[string]any{"reason": "Not found"})

			return
		}

		p.send("FILE_INFO", "CONNECT", id, 0, map[string]any{
			"type": "PRINT_FILE", "path": path, "read_only": false,
			"m_timestamp": time.Now().Unix(), "size": len(data),
		})
	default:
		// START_INLINE_DOWNLOAD among them: const.Command has no such member.
		p.send("REJECTED", "WUI", id, 0, map[string]any{"reason": "Unknown command"})
	}
}

// startConnectDownload is Printer.start_connect_download: the URL from the
// server setting and the template, TRANSFER_INFO with a new transfer_id as the
// command's answer, and the download on the loop's own thread.
func (p *sdkPrinter) startConnectDownload(id uint32, kwargs map[string]any) {
	path, _ := kwargs["path"].(string)
	url := p.server + fmt.Sprintf("/p/teams/%v/files/%v/raw", kwargs["team_id"], kwargs["hash"])
	transferID := rand.Int64N(1<<31) + 1

	answer := func() {
		p.send("TRANSFER_INFO", "WUI", id, transferID, map[string]any{
			"start_cmd_id": id, "type": "FROM_CONNECT", "path": path, "url": url,
		})
	}

	if p.fetchFirst {
		data, err := p.download(url)
		if err == nil {
			p.mu.Lock()
			p.files[path] = data
			p.mu.Unlock()

			p.send("TRANSFER_FINISHED", "CONNECT", 0, transferID, map[string]any{"path": path, "start_cmd_id": id})
		}

		answer()

		return
	}

	answer()

	if p.hold {
		p.url <- url

		return
	}

	go func() {
		data, err := p.download(url)
		if err != nil {
			p.send("TRANSFER_ABORTED", "CONNECT", 0, transferID, map[string]any{
				"reason": err.Error(), "path": path, "start_cmd_id": id,
			})

			return
		}

		p.mu.Lock()
		p.files[path] = data
		p.mu.Unlock()

		p.send("TRANSFER_FINISHED", "CONNECT", 0, transferID, map[string]any{"path": path, "start_cmd_id": id})
	}()
}

// download is DownloadMgr.download and _save: status 200, a type the SDK
// accepts, a body that is not empty and as long as Content-Length said.
func (p *sdkPrinter) download(url string) ([]byte, error) {
	res, err := p.request(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	defer func() { _ = res.Body.Close() }()

	p.mu.Lock()
	p.response = res
	p.mu.Unlock()

	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Invalid status code: %d", res.StatusCode)
	}

	valid := []string{"text/plain", "text/x.gcode", "application/binary", "application/octet-stream"}
	if mime := strings.ToLower(res.Header.Get("Content-Type")); mime != "" && !slices.Contains(valid, mime) {
		return nil, fmt.Errorf("Invalid content type: %s", mime)
	}

	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}

	if len(data) == 0 {
		return nil, errors.New("Empty response")
	}

	if length := res.Header.Get("Content-Length"); length != "" && length != strconv.Itoa(len(data)) {
		return nil, fmt.Errorf("Incomplete download: %d of %s bytes", len(data), length)
	}

	return data, nil
}

func (p *sdkPrinter) commands() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return append([]string(nil), p.asked...)
}

// sdkHost is the host's half the way the real one admits a model no profile
// covers: Resolver.Arrive on the baseline.
type sdkHost struct {
	resolver *capability.Resolver
	baseline connectorapi.Set
	sessions chan connectorapi.Session
}

func (h *sdkHost) Admit(ctx context.Context, identity connectorapi.Identity) (connectorapi.Set, error) {
	return h.resolver.Arrive(ctx, h.baseline, identity, nil).Capabilities, nil
}

func (h *sdkHost) Arrived(_ context.Context, session connectorapi.Session) error {
	h.sessions <- session

	return nil
}

type sdkRig struct {
	driver *xbuddy.Driver
	server *httptest.Server
	// closed is told each time the server closes a connection, which is after
	// the handler on it has returned.
	closed  chan struct{}
	printer *sdkPrinter
	session connectorapi.Session
}

// startSDK serves the driver over plain HTTP or TLS, registers an SDK printer
// and connects it.
func startSDK(t *testing.T, secure bool, options ...xbuddy.Option) *sdkRig {
	t.Helper()

	profiles, err := profile.Builtin()
	if err != nil {
		t.Fatalf("load the profiles: %v", err)
	}

	quiet := slog.New(slog.DiscardHandler)
	driver := xbuddy.NewDriver(xbuddy.ModeToken, 8, 0, "", quiet, options...)
	host := &sdkHost{
		resolver: capability.NewResolver(profiles, quiet),
		baseline: driver.Baseline(),
		sessions: make(chan connectorapi.Session, 1),
	}

	handler, err := driver.Handler(host)
	if err != nil {
		t.Fatalf("handler: %v", err)
	}

	server := httptest.NewUnstartedServer(handler)
	closed := make(chan struct{}, 16)
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			select {
			case closed <- struct{}{}:
			default:
			}
		}
	}

	if secure {
		server.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
		server.StartTLS()
	} else {
		server.Start()
	}

	t.Cleanup(server.Close)

	printer := newSDKPrinter(server)
	t.Cleanup(printer.close)

	ctx := t.Context()

	approve := func() {
		for _, waiting := range driver.Pending() {
			if _, approveErr := driver.Approve(ctx, waiting.Code, "user:tester"); approveErr != nil {
				t.Errorf("approve: %v", approveErr)
			}
		}
	}

	if err = printer.register(ctx, approve); err != nil {
		t.Fatalf("register: %v", err)
	}

	if err = printer.connect(ctx); err != nil {
		t.Fatalf("connect: %v", err)
	}

	var session connectorapi.Session

	select {
	case session = <-host.sessions:
	case <-time.After(5 * time.Second):
		t.Fatal("the SDK printer was never announced")
	}

	t.Cleanup(func() { _ = session.Close() })

	return &sdkRig{driver: driver, server: server, closed: closed, printer: printer, session: session}
}

// A printer on Prusa-Connect-SDK-Printer is told START_CONNECT_DOWNLOAD and
// fetches the file over HTTP with its own credentials, over plain HTTP and over
// TLS as its tls setting chooses.
func TestAnSDKPrinterFetchesTheFileOverHTTP(t *testing.T) {
	t.Parallel()

	for _, secure := range []bool{false, true} {
		t.Run("tls="+strconv.FormatBool(secure), func(t *testing.T) {
			t.Parallel()

			rig := startSDK(t, secure)
			data := sampleFile(300_000)

			var (
				reportMu sync.Mutex
				last     int64
				warning  string
			)

			err := uploadsOf(t, rig.session).Send(t.Context(), connectorapi.Upload{
				Path:    "usb/part.gcode",
				Content: bytesContent{data: data},
				Progress: func(progress connectorapi.Progress) {
					reportMu.Lock()
					last = progress.Sent
					warning = progress.Warning
					reportMu.Unlock()
				},
			})
			if err != nil {
				t.Fatalf("send: %v (the printer was asked %v)", err, rig.printer.commands())
			}

			asked := rig.printer.commands()
			t.Logf("observed: the printer was asked %v", asked)

			if !slices.Contains(asked, "START_CONNECT_DOWNLOAD") || slices.Contains(asked, "START_INLINE_DOWNLOAD") {
				t.Errorf("the printer was asked %v, want START_CONNECT_DOWNLOAD and no inline transfer", asked)
			}

			rig.printer.mu.Lock()
			// The HT90 shows a USB drive as the folder /local/usb of its one storage.
			landed := rig.printer.files["/local/usb/part.gcode"]
			res := rig.printer.response
			rig.printer.mu.Unlock()

			if !bytes.Equal(landed, data) {
				t.Errorf("the printer holds %d bytes that differ from the %d sent", len(landed), len(data))
			}

			if got := res.Header.Get("Content-Type"); got != "text/x.gcode" {
				t.Errorf("Content-Type %q, want text/x.gcode", got)
			}

			if got := res.Header.Get("Content-Disposition"); got != `attachment; filename=part.gcode` {
				t.Errorf("Content-Disposition %q", got)
			}

			if got := res.Header.Get("Content-Length"); got != strconv.Itoa(len(data)) {
				t.Errorf("Content-Length %q, want %d", got, len(data))
			}

			if warning != "" {
				t.Errorf("the landing was not confirmed: %s", warning)
			}

			if last != int64(len(data)) {
				t.Errorf("the last report said %d bytes were sent, want %d", last, len(data))
			}

			// Send has returned, so the URL answers nothing any more.
			again, err := rig.printer.request(t.Context(), http.MethodGet, res.Request.URL.String(), nil)
			if err != nil {
				t.Fatalf("fetch again: %v", err)
			}

			_ = again.Body.Close()

			if again.StatusCode != http.StatusNotFound {
				t.Errorf("a fetch after Send returned answered %d, want 404", again.StatusCode)
			}
		})
	}
}

// hold starts a Send the printer answers and does not fetch, so a case makes
// the requests itself. It returns the URL the printer was told and a stop that
// cancels the Send and returns what it returned.
func (r *sdkRig) hold(t *testing.T, upload connectorapi.Upload) (string, func() error) {
	t.Helper()

	r.printer.hold = true

	ctx, cancel := context.WithCancel(t.Context())
	sent := make(chan error, 1)

	go func() { sent <- uploadsOf(t, r.session).Send(ctx, upload) }()

	stop := func() error {
		cancel()

		return <-sent
	}

	select {
	case url := <-r.printer.url:
		return url, stop
	case err := <-sent:
		t.Fatalf("Send returned before the printer was told to fetch: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the printer was never told to fetch the file")
	}

	return "", stop
}

// get starts a fetch with the printer's credentials and returns the response
// with its body unread.
func (r *sdkRig) get(t *testing.T, method, url string) *http.Response {
	t.Helper()

	res, err := r.printer.request(t.Context(), method, url, nil)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}

	t.Cleanup(func() { _ = res.Body.Close() })

	return res
}

// bigFile is long enough that no socket buffer holds it, so a server that
// stops writing leaves the printer with less than the whole file.
const bigFile = 64 << 20

// Send ending stops a fetch that is still running: the printer gets a short
// body and not the rest of a file nobody is waiting for.
func TestEndingSendCutsARunningFetchShort(t *testing.T) {
	t.Parallel()

	rig := startSDK(t, false)
	url, stop := rig.hold(t, connectorapi.Upload{Path: "usb/big.bgcode", Content: generatedContent{size: bigFile}})

	res := rig.get(t, http.MethodGet, url)

	first, err := io.ReadFull(res.Body, make([]byte, 1024))
	if err != nil {
		t.Fatalf("read the start of the file: %v", err)
	}

	if err = stop(); !errors.Is(err, context.Canceled) {
		t.Errorf("Send returned %v, want the cancellation", err)
	}

	rest, _ := io.Copy(io.Discard, res.Body)
	t.Logf("observed: the printer got %d of %d bytes", int64(first)+rest, int64(bigFile))

	if int64(first)+rest >= bigFile {
		t.Error("the printer got the whole file after Send had returned")
	}
}

// A printer that stops reading is cut off after the idle window, and the
// handler does not wait on it for ever.
func TestAStalledFetchIsCutOff(t *testing.T) {
	t.Parallel()

	rig := startSDK(t, false, xbuddy.WithDownloadIdleWindow(100*time.Millisecond))
	url, stop := rig.hold(t, connectorapi.Upload{Path: "usb/big.bgcode", Content: generatedContent{size: bigFile}})

	defer func() { _ = stop() }()

	res := rig.get(t, http.MethodGet, url)

	time.Sleep(time.Second)

	got, _ := io.Copy(io.Discard, res.Body)
	t.Logf("observed: the stalled printer got %d of %d bytes", got, int64(bigFile))

	if got >= bigFile {
		t.Error("a printer that read nothing for ten idle windows still got the whole file")
	}
}

// Progress never goes back. A second fetch of the same file starts again at
// byte zero, and a HEAD, which net/http answers without a body, is refused
// and counts nothing.
func TestDownloadProgressNeverGoesBack(t *testing.T) {
	t.Parallel()

	rig := startSDK(t, false)

	const size = 1 << 20

	var (
		mu   sync.Mutex
		sent []int64
	)

	url, stop := rig.hold(t, connectorapi.Upload{
		Path: "usb/part.bgcode", Content: generatedContent{size: size},
		Progress: func(progress connectorapi.Progress) {
			mu.Lock()
			sent = append(sent, progress.Sent)
			mu.Unlock()
		},
	})

	head := rig.get(t, http.MethodHead, url)
	if head.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("HEAD answered %d, want 405", head.StatusCode)
	}

	mu.Lock()
	afterHead := slices.Clone(sent)
	mu.Unlock()

	for _, value := range afterHead {
		if value != 0 {
			t.Errorf("a HEAD reported %v bytes sent", afterHead)
		}
	}

	for range 2 {
		res := rig.get(t, http.MethodGet, url)
		if got, _ := io.Copy(io.Discard, res.Body); got != size {
			t.Fatalf("a fetch got %d bytes, want %d", got, size)
		}

		_ = res.Body.Close()
	}

	_ = stop()

	mu.Lock()
	defer mu.Unlock()

	for i := 1; i < len(sent); i++ {
		if sent[i] < sent[i-1] {
			t.Fatalf("progress went from %d back to %d", sent[i-1], sent[i])
		}
	}

	if last := sent[len(sent)-1]; last != size {
		t.Errorf("the last report said %d bytes, want %d", last, size)
	}
}

// The route serves the file only to the printer whose Send holds it, only
// under its hash and team, and only to GET.
func TestTheDownloadRouteServesOnlyTheHeldTransfer(t *testing.T) {
	t.Parallel()

	rig := startSDK(t, false)
	data := sampleFile(5_000)
	url, stop := rig.hold(t, connectorapi.Upload{Path: "usb/part.bgcode", Content: bytesContent{data: data}})

	hash := strings.TrimSuffix(url[strings.Index(url, "/files/")+len("/files/"):], "/raw")

	status := func(method, target string, edit func(http.Header)) (int, http.Header, []byte) {
		t.Helper()

		req, _ := http.NewRequestWithContext(t.Context(), method, target, nil)
		req.Header = rig.printer.headers()

		if edit != nil {
			edit(req.Header)
		}

		res, err := rig.printer.client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, target, err)
		}

		defer func() { _ = res.Body.Close() }()

		body, _ := io.ReadAll(res.Body)

		return res.StatusCode, res.Header, body
	}

	base := rig.server.URL

	cases := []struct {
		name   string
		method string
		target string
		edit   func(http.Header)
		want   int
	}{
		{"no token", http.MethodGet, url, func(h http.Header) { h.Del("Token") }, http.StatusUnauthorized},
		{"wrong token", http.MethodGet, url, func(h http.Header) { h.Set("Token", "nope") }, http.StatusUnauthorized},
		{"unknown hash", http.MethodGet, base + "/p/teams/0/files/other/raw", nil, http.StatusNotFound},
		{"other team", http.MethodGet, base + "/p/teams/1/files/" + hash + "/raw", nil, http.StatusNotFound},
		{"post", http.MethodPost, url, nil, http.StatusMethodNotAllowed},
	}

	for _, c := range cases {
		if got, _, _ := status(c.method, c.target, c.edit); got != c.want {
			t.Errorf("%s: answered %d, want %d", c.name, got, c.want)
		}
	}

	code, header, body := status(http.MethodGet, url, nil)
	if code != http.StatusOK || !bytes.Equal(body, data) {
		t.Errorf("the held file answered %d with %d bytes, want 200 with %d", code, len(body), len(data))
	}

	if got := header.Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type of a .bgcode %q, want application/octet-stream", got)
	}

	if err := stop(); !errors.Is(err, context.Canceled) {
		t.Errorf("Send returned %v, want the cancellation", err)
	}

	if got, _, _ := status(http.MethodGet, url, nil); got != http.StatusNotFound {
		t.Errorf("after Send returned the URL answered %d, want 404", got)
	}
}

// A Buddy printer still gets the inline transfer.
func TestABuddyPrinterStillGetsTheInlineTransfer(t *testing.T) {
	t.Parallel()

	rig := start(t, "MK4", withAutoRegistration)
	defer rig.stop(t)

	rig.connect(t)

	if err := uploadsOf(t, rig.spy.inner).Send(rig.ctx, connectorapi.Upload{
		Path: "usb/part.bgcode", Content: bytesContent{data: sampleFile(10_000)},
	}); err != nil {
		t.Fatalf("send: %v", err)
	}

	if got := rig.printer.Asked("START_INLINE_DOWNLOAD"); got != 1 {
		t.Errorf("START_INLINE_DOWNLOAD was sent %d times, want 1", got)
	}

	if got := rig.printer.Asked("START_CONNECT_DOWNLOAD"); got != 0 {
		t.Errorf("START_CONNECT_DOWNLOAD was sent %d times, want 0", got)
	}
}

// progressOf collects every Sent figure a Send reports, in order.
type progressOf struct {
	mu   sync.Mutex
	sent []int64
}

func (p *progressOf) record(progress connectorapi.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.sent = append(p.sent, progress.Sent)
}

func (p *progressOf) snapshot() []int64 {
	p.mu.Lock()
	defer p.mu.Unlock()

	return slices.Clone(p.sent)
}

// requireRising fails a case whose reports ever went back.
func requireRising(t *testing.T, sent []int64) {
	t.Helper()

	for i := 1; i < len(sent); i++ {
		if sent[i] < sent[i-1] {
			t.Fatalf("progress went from %d back to %d, report %d of %d", sent[i-1], sent[i], i+1, len(sent))
		}
	}
}

// A printer that fetched the file and said it finished before its answer to
// the start command arrived has its bytes counted already, and Send's first
// report does not take them back. Its TRANSFER_FINISHED, read before the
// transfer id is known, still ends the transfer.
func TestAFetchBeforeTheAnswerKeepsItsProgress(t *testing.T) {
	t.Parallel()

	rig := startSDK(t, false)
	rig.printer.fetchFirst = true

	const size = 1 << 20

	progress := &progressOf{}

	// Bounded, so a TRANSFER_FINISHED the session ignored fails the case
	// instead of hanging it.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	if err := uploadsOf(t, rig.session).Send(ctx, connectorapi.Upload{
		Path: "usb/part.bgcode", Content: generatedContent{size: size}, Progress: progress.record,
	}); err != nil {
		t.Fatalf("send: %v", err)
	}

	sent := progress.snapshot()
	requireRising(t, sent)

	if last := sent[len(sent)-1]; last != size {
		t.Errorf("the last report said %d bytes, want %d", last, size)
	}
}

// A fetch that ends partway after a whole one does not lower the figure the
// first one reached, not even in the last report it makes.
func TestAPartialFetchAfterAWholeOneKeepsTheProgress(t *testing.T) {
	t.Parallel()

	rig := startSDK(t, false)
	progress := &progressOf{}

	url, stop := rig.hold(t, connectorapi.Upload{
		Path: "usb/big.bgcode", Content: generatedContent{size: bigFile}, Progress: progress.record,
	})

	defer func() { _ = stop() }()

	whole := rig.get(t, http.MethodGet, url)
	if got, _ := io.Copy(io.Discard, whole.Body); got != bigFile {
		t.Fatalf("the whole fetch got %d bytes, want %d", got, int64(bigFile))
	}

	// The whole fetch's connection stays open for the next request, so the
	// second fetch goes on a new one and that is the connection that closes.
	partial, err := rig.printer.request(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("second fetch: %v", err)
	}

	if _, err = io.ReadFull(partial.Body, make([]byte, 1024)); err != nil {
		t.Fatalf("read the start of the second fetch: %v", err)
	}

	_ = partial.Body.Close()

	select {
	case <-rig.closed:
	case <-time.After(10 * time.Second):
		t.Fatal("the handler of the partial fetch never returned")
	}

	sent := progress.snapshot()
	requireRising(t, sent)

	if last := sent[len(sent)-1]; last != bigFile {
		t.Errorf("the last report after the partial fetch said %d bytes, want %d", last, int64(bigFile))
	}
}
