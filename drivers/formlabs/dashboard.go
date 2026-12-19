package formlabs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The Formlabs Web API routes this driver reads. Its reference is
// https://support.formlabs.com/s/article/Formlabs-Web-API.
const (
	tokenPath   = "/developer/v1/o/token/"
	printerPath = "/developer/v1/printers/"

	// tokenMargin renews a token this long before it expires, so a request
	// never carries one that lapses on the way. Tokens last a day.
	tokenMargin = 5 * time.Minute
)

// errDashboardRefused is a Web API that answered and would not serve the
// request: bad credentials, a printer not on the account, or the rate limit.
var errDashboardRefused = errors.New("formlabs: the Dashboard refused the request")

// dashboardPrinter is one printer as the Web API describes it. Only the
// fields this driver shows are declared.
type dashboardPrinter struct {
	Serial          string `json:"serial"`
	Alias           string `json:"alias"`
	FirmwareVersion string `json:"firmware_version"`
	PrinterStatus   struct {
		Status          string        `json:"status"`
		CurrentPrintRun *dashboardRun `json:"current_print_run"`
	} `json:"printer_status"`
	TankStatus *struct {
		Tank *struct {
			Serial        string `json:"serial"`
			Material      string `json:"material"`
			LayersPrinted *int   `json:"layers_printed"`
		} `json:"tank"`
	} `json:"tank_status"`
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
}

// The print run states of the Web API, verbatim. QUEUED is a run not yet on
// the printer.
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

	mu         sync.Mutex
	token      string
	expires    time.Time
	retryAfter time.Time
}

// printer reads one printer by its serial name.
func (d *dashboard) printer(ctx context.Context, serial string) (dashboardPrinter, error) {
	token, err := d.bearer(ctx)
	if err != nil {
		return dashboardPrinter{}, err
	}

	var out dashboardPrinter

	err = d.get(ctx, token, printerPath+url.PathEscape(serial)+"/", &out)
	if errors.Is(err, errUnauthorized) {
		// A token revoked on the Dashboard fails before it expires. One new
		// token is worth a try; a second refusal is the credentials.
		d.forget()

		if token, err = d.bearer(ctx); err != nil {
			return dashboardPrinter{}, err
		}

		err = d.get(ctx, token, printerPath+url.PathEscape(serial)+"/", &out)
	}

	if err != nil {
		return dashboardPrinter{}, err
	}

	return out, nil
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

	req.Header.Set("Authorization", "bearer "+token)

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
