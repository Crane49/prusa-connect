package formlabs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// The Formlabs Web API routes this driver reads. Its reference is
// https://support.formlabs.com/s/article/Formlabs-Web-API.
const (
	tokenPath   = "/developer/v1/o/token/"
	printerPath = "/developer/v1/printers/"
	eventsPath  = "/developer/v1/events/"

	// maxPictureBytes bounds one run's picture. Formlabs' are about 120 kB.
	maxPictureBytes = 4 << 20

	// eventsPage is how many events one read asks for. The newest few are
	// shown, and a day of one printer's events fits in one page.
	eventsPage = 50

	// tokenMargin renews a token this long before it expires, so a request
	// never carries one that lapses on the way. Tokens last a day.
	tokenMargin = 5 * time.Minute
)

// errDashboardRefused is a Web API that answered and would not serve the
// request: bad credentials, a printer not on the account, or the rate limit.
var errDashboardRefused = errors.New("formlabs: the Dashboard refused the request")

// dashboardPrinter is one printer as the Web API describes it. Only the
// fields this driver shows are declared.
//
// The reference gives the later fields by example only, with no types. Each of
// those is a loose value, so one field of another type reads as absent and
// does not cost the print's name and layers, which the rest of the answer
// carries.
type dashboardPrinter struct {
	Serial          string `json:"serial"`
	Alias           string `json:"alias"`
	FirmwareVersion string `json:"firmware_version"`
	PrinterStatus   struct {
		Status          string        `json:"status"`
		CurrentPrintRun *dashboardRun `json:"current_print_run"`

		CurrentTemperature    loose[float64] `json:"current_temperature"`
		ReadyToPrint          loose[string]  `json:"ready_to_print"`
		BuildPlatformContents loose[string]  `json:"build_platform_contents"`
		LastPingedAt          loose[string]  `json:"last_pinged_at"`
	} `json:"printer_status"`
	TankStatus *struct {
		Tank *struct {
			Serial        string `json:"serial"`
			Material      string `json:"material"`
			LayersPrinted *int   `json:"layers_printed"`

			DisplayName   loose[string]  `json:"display_name"`
			PrintTimeMS   loose[float64] `json:"print_time_ms"`
			FirstFillDate loose[string]  `json:"first_fill_date"`
		} `json:"tank"`
	} `json:"tank_status"`
	CartridgeStatus  loose[[]dashboardCartridgeSlot] `json:"cartridge_status"`
	PreviousPrintRun loose[dashboardRun]             `json:"previous_print_run"`
}

// dashboardCartridgeSlot is one cartridge and the slot it sits in.
type dashboardCartridgeSlot struct {
	Slot      loose[string] `json:"cartridge_slot"`
	Cartridge loose[struct {
		Serial      loose[string] `json:"serial"`
		DisplayName loose[string] `json:"display_name"`
		IsEmpty     loose[bool]   `json:"is_empty"`
	}] `json:"cartridge"`
}

// dashboardRun is one print run, as the Web API reports it.
type dashboardRun struct {
	GUID                   string   `json:"guid"`
	Name                   string   `json:"name"`
	Status                 string   `json:"status"`
	LayerCount             *int     `json:"layer_count"`
	CurrentlyPrintingLayer *int     `json:"currently_printing_layer"`
	EstimatedRemainingMS   *float64 `json:"estimated_time_remaining_ms"`
	PrintStartedAt         string   `json:"print_started_at"`
	MaterialName           string   `json:"material_name"`
	VolumeML               *float64 `json:"volume_ml"`

	ElapsedMS       loose[float64] `json:"elapsed_duration_ms"`
	PrintFinishedAt loose[string]  `json:"print_finished_at"`
	// Thumbnail is a signed link to Formlabs' picture of the run. It needs no
	// token and expires about an hour after the answer that carried it.
	Thumbnail loose[struct {
		URL string `json:"thumbnail"`
	}] `json:"print_thumbnail"`
}

// dashboardEvent is one event the Web API recorded for a printer.
type dashboardEvent struct {
	CreatedAt loose[string] `json:"created_at"`
	Type      loose[string] `json:"type"`
	TypeLabel loose[string] `json:"type_label"`
	Action    loose[string] `json:"action"`
	Message   loose[string] `json:"message"`
}

// at is when the event was recorded, zero when the Web API did not say.
func (e dashboardEvent) at() time.Time {
	text, _ := e.CreatedAt.get()

	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}
	}

	return at
}

// outcome is how the run ended, in the closed set the host reads, and empty
// while it is on the printer. ERROR is unknown and not failed, for the reason
// end gives.
func (r *dashboardRun) outcome() connectorapi.JobOutcome {
	switch r.Status {
	case runFinished:
		return connectorapi.JobFinished
	case runAborted, runAborting:
		return connectorapi.JobCancelled
	case runError, runResolution:
		return connectorapi.JobUnknown
	}

	return ""
}

// loose is a field the reference shows by example only. A value of another
// type, or null, reads as absent and is not an error.
type loose[T any] struct {
	value T
	ok    bool
}

// UnmarshalJSON keeps the value when it has the declared type and ignores it
// otherwise.
func (l *loose[T]) UnmarshalJSON(data []byte) error {
	var value T
	if string(data) == "null" || json.Unmarshal(data, &value) != nil {
		*l = loose[T]{}

		return nil
	}

	*l = loose[T]{value: value, ok: true}

	return nil
}

// get answers the value and whether the Web API sent one of the declared type.
func (l loose[T]) get() (T, bool) { return l.value, l.ok }

// The print run states of the Web API this driver acts on, verbatim. QUEUED is
// a run not yet on the printer. The rest of the published list, PREPRINT,
// PREHEAT, PRECOAT, PRINTING and POSTCOAT, are steps of a print that is on, and
// read as printing.
const (
	runQueued     = "QUEUED"
	runPaused     = "PAUSED"
	runPausing    = "PAUSING"
	runFinished   = "FINISHED"
	runAborting   = "ABORTING"
	runAborted    = "ABORTED"
	runError      = "ERROR"
	runResolution = "WAITING_FOR_RESOLUTION"
)

// active says whether the run is on the printer now.
func (r *dashboardRun) active() bool {
	if r == nil || r.GUID == "" {
		return false
	}

	switch r.Status {
	case runQueued, runFinished, runAborted, runError:
		return false
	}

	return true
}

// paused says whether the run is held.
func (r *dashboardRun) paused() bool {
	return r != nil && (r.Status == runPaused || r.Status == runPausing)
}

// waiting says whether the run is stopped on a question only a person at the
// printer can answer. The print is still on.
func (r *dashboardRun) waiting() bool {
	return r != nil && r.GUID != "" && r.Status == runResolution
}

// finishedAt is when the Web API says the run ended, and whether it said.
func (r *dashboardRun) finishedAt() (time.Time, bool) {
	text, ok := r.PrintFinishedAt.get()
	if !ok {
		return time.Time{}, false
	}

	at, err := time.Parse(time.RFC3339Nano, text)

	return at, err == nil
}

// elapsed is how long the Web API says the run has printed, and whether it
// said so.
func (r *dashboardRun) elapsed() (time.Duration, bool) {
	if r == nil {
		return 0, false
	}

	ms, ok := r.ElapsedMS.get()
	if !ok || ms <= 0 {
		return 0, false
	}

	return time.Duration(ms * float64(time.Millisecond)), true
}

// startedAt is when the run started, zero when the Web API did not say.
func (r *dashboardRun) startedAt() time.Time {
	if r == nil || r.PrintStartedAt == "" {
		return time.Time{}
	}

	started, err := time.Parse(time.RFC3339Nano, r.PrintStartedAt)
	if err != nil {
		return time.Time{}
	}

	return started
}

// dashboard is one Web API account, reached with client credentials. It is
// shared by every session the driver builds, because the token and the rate
// limit belong to the account and not to one printer.
type dashboard struct {
	client       *http.Client
	base         string
	clientID     string
	clientSecret string
	timeout      time.Duration
	// scheme is the word before the token in the Authorization header. Empty
	// is "bearer", which the Web API takes. The website API takes only
	// "Bearer": it refused the lowercase word on 2026-12-21.
	scheme string

	mu         sync.Mutex
	token      string
	expires    time.Time
	retryAfter time.Time
}

// printer reads one printer by its serial name.
func (d *dashboard) printer(ctx context.Context, serial string) (dashboardPrinter, error) {
	var out dashboardPrinter

	if err := d.read(ctx, printerPath+url.PathEscape(serial)+"/", &out); err != nil {
		return dashboardPrinter{}, err
	}

	return out, nil
}

// events reads the events the Web API recorded for one printer after since,
// newest first. The reference names no order, so they are sorted here.
func (d *dashboard) events(ctx context.Context, serial string, since time.Time) ([]dashboardEvent, error) {
	query := url.Values{
		"printer":  {serial},
		"date__gt": {since.UTC().Format(time.RFC3339)},
		"per_page": {strconv.Itoa(eventsPage)},
	}

	var out struct {
		Results []dashboardEvent `json:"results"`
	}

	if err := d.read(ctx, eventsPath+"?"+query.Encode(), &out); err != nil {
		return nil, err
	}

	// The times carry the account's offset, such as -05:00, so they are
	// compared as times and not as text.
	sort.SliceStable(out.Results, func(i, j int) bool {
		return out.Results[i].at().After(out.Results[j].at())
	})

	return out.Results, nil
}

// prints reads a printer's newest print runs, newest first as the Web API
// lists them.
func (d *dashboard) prints(ctx context.Context, serial string, count int) ([]dashboardRun, error) {
	var out struct {
		Results []dashboardRun `json:"results"`
	}

	path := printerPath + url.PathEscape(serial) + "/prints/?" + url.Values{"per_page": {strconv.Itoa(count)}}.Encode()
	if err := d.read(ctx, path, &out); err != nil {
		return nil, err
	}

	return out.Results, nil
}

// picture downloads a run's picture from its signed link. The link is
// Formlabs' own and needs no token, so none is sent: the bearer token goes
// only to the Web API. Only an https link is followed.
func (d *dashboard) picture(ctx context.Context, link string) ([]byte, error) {
	parsed, err := url.Parse(link)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, errors.New("formlabs: the picture link is not an https address")
	}

	callCtx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("formlabs: build the picture request: %w", err)
	}

	resp, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("formlabs: the picture did not download: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("formlabs: the picture link answered %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPictureBytes+1))
	if err != nil {
		return nil, fmt.Errorf("formlabs: read the picture: %w", err)
	}

	if len(body) > maxPictureBytes {
		return nil, fmt.Errorf("formlabs: the picture is over %d bytes", maxPictureBytes)
	}

	return body, nil
}

// read reads one route with a token, and replaces the token once if the Web
// API no longer accepts it.
func (d *dashboard) read(ctx context.Context, path string, into any) error {
	token, err := d.bearer(ctx)
	if err != nil {
		return err
	}

	err = d.get(ctx, token, path, into)
	if errors.Is(err, errUnauthorized) {
		// A token revoked on the Dashboard fails before it expires. One new
		// token is worth a try; a second refusal is the credentials.
		d.forget()

		if token, err = d.bearer(ctx); err != nil {
			return err
		}

		err = d.get(ctx, token, path, into)
	}

	return err
}

var errUnauthorized = fmt.Errorf("%w: the token was not accepted", errDashboardRefused)

// errCredentials is a token request the Web API refused: a client id or
// secret that is wrong, was revoked, or was copied with a character too many.
var errCredentials = fmt.Errorf("%w: dashboard_client_id and dashboard_client_secret were not accepted. "+
	"Copy both again from Developer Tools on the Formlabs Dashboard", errDashboardRefused)

// errUnknownPrinter is a printer the account does not have.
var errUnknownPrinter = fmt.Errorf("%w: the account does not list this printer. "+
	"Register it to the account, or name its Dashboard serial in the endpoint option dashboard_serial",
	errDashboardRefused)

// bearer answers a token that is good for a while, asking for a new one when
// the last is near its end.
func (d *dashboard) bearer(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()
	if now.Before(d.retryAfter) {
		return "", fmt.Errorf("%w: rate limited until %s", errDashboardRefused, d.retryAfter.Format(time.RFC3339))
	}

	if d.token != "" && now.Before(d.expires.Add(-tokenMargin)) {
		return d.token, nil
	}

	callCtx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {d.clientID},
		"client_secret": {d.clientSecret},
	}

	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, d.base+tokenPath,
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("formlabs: build the token request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := d.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("formlabs: the Dashboard did not answer the token request: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	// A token request the Web API refuses for any reason but its rate limit
	// is a refusal of the client id and secret: OAuth answers bad client
	// credentials with 400 or 401.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusTooManyRequests {
		return "", fmt.Errorf("%w: answered %s", errCredentials, resp.Status)
	}

	if err = d.refusal(resp, now); err != nil {
		return "", err
	}

	var reply struct {
		AccessToken string  `json:"access_token"`
		ExpiresIn   float64 `json:"expires_in"`
	}

	if err = json.NewDecoder(io.LimitReader(resp.Body, maxReplyBytes)).Decode(&reply); err != nil {
		return "", fmt.Errorf("formlabs: the token reply is not readable: %w", err)
	}

	if reply.AccessToken == "" {
		return "", fmt.Errorf("%w: the token reply carries no token", errDashboardRefused)
	}

	d.token = reply.AccessToken
	d.expires = now.Add(time.Duration(reply.ExpiresIn * float64(time.Second)))

	return d.token, nil
}

// forget drops the token, so the next call asks for a new one.
func (d *dashboard) forget() {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.token = ""
}

// get reads one route into into.
func (d *dashboard) get(ctx context.Context, token, path string, into any) error {
	callCtx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, d.base+path, nil)
	if err != nil {
		return fmt.Errorf("formlabs: build the request for %s: %w", path, err)
	}

	req.Header.Set("Authorization", cmp.Or(d.scheme, "bearer")+" "+token)

	resp, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("formlabs: the Dashboard did not answer %s: %w", path, err)
	}

	defer func() { _ = resp.Body.Close() }()

	d.mu.Lock()
	err = d.refusal(resp, time.Now())
	d.mu.Unlock()

	if err != nil {
		return err
	}

	if err = json.NewDecoder(io.LimitReader(resp.Body, maxReplyBytes)).Decode(into); err != nil {
		return fmt.Errorf("formlabs: the reply to %s is not readable: %w", path, err)
	}

	return nil
}

// refusal reads a reply's status. It records a rate limit, so no request is
// sent before the Web API said it would take one. The caller holds d.mu.
func (d *dashboard) refusal(resp *http.Response, now time.Time) error {
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusUnauthorized:
		return errUnauthorized
	case resp.StatusCode == http.StatusNotFound:
		return errUnknownPrinter
	case resp.StatusCode == http.StatusTooManyRequests:
		wait := time.Minute

		if seconds, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil && seconds > 0 {
			wait = time.Duration(seconds) * time.Second
		}

		d.retryAfter = now.Add(wait)

		return fmt.Errorf("%w: rate limited for %s", errDashboardRefused, wait)
	}

	return fmt.Errorf("%w: %s", errDashboardRefused, resp.Status)
}
