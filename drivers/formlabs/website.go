package formlabs

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The Formlabs website's own API, which the Dashboard page in a browser reads.
// It is not documented. During a print it answers the printer with the
// running run filled in, where the developer Web API leaves it out on a Form
// Studio 1. It takes a person's website login and nothing else, so the driver
// reads it only when an operator switches it on. See ADR-20261221-pyw.
const (
	// DefaultWebsiteURL is the Dashboard page. Its scripts name the client
	// the website signs in with.
	DefaultWebsiteURL = "https://dashboard.formlabs.com"

	websiteTokenPath   = "/o/token/"
	websitePrinterPath = "/printernet/v1/my/printers/"

	// maxPageBytes bounds the Dashboard page, which is a few kilobytes.
	maxPageBytes = 1 << 20
	// maxScriptBytes bounds one of its scripts. The main one was 11 MB on
	// 2026-12-21.
	maxScriptBytes = 32 << 20
	// maxScripts bounds how many scripts the page may name.
	maxScripts = 8
	// scriptTimeout is how long one script may take to download. It is far
	// more than timeout, because the script is large and read rarely.
	scriptTimeout = 2 * time.Minute

	// signInWait is how long a failed sign-in waits before the next. A wrong
	// password is not sent to Formlabs again and again.
	signInWait = 30 * time.Minute
	// websiteRenew signs in again this long before the login ends. A login
	// lasted 90 days on 2026-12-21.
	websiteRenew = 24 * time.Hour
	// websiteFallbackLife is how long a login is used when its answer says
	// nothing about its end.
	websiteFallbackLife = 12 * time.Hour
)

// errWebsiteRefused is every failure of the website API. The message after it
// says which.
var errWebsiteRefused = errors.New("formlabs: the Formlabs website did not answer the request")

// errWebsiteLogin is a sign-in Formlabs refused with every client the page
// named: a wrong email or password, or a website that signs in another way now.
var errWebsiteLogin = fmt.Errorf("%w: website_email and website_password were not accepted. "+
	"Check both by signing in to dashboard.formlabs.com", errWebsiteRefused)

// The patterns that find the website's client in its scripts. They match a
// key and a quoted value of at least 16 letters and digits.
var (
	clientIDPattern     = regexp.MustCompile(`(?i)client_?id["']?\s*[:=]\s*["']([A-Za-z0-9_\-]{16,})["']`)
	clientSecretPattern = regexp.MustCompile(`(?i)client_?secret["']?\s*[:=]\s*["']([A-Za-z0-9_\-]{16,})["']`)
	scriptPattern       = regexp.MustCompile(`(?i)<(?:script|link)[^>]+(?:src|href)\s*=\s*["']?([^"' >]+)`)
)

// websiteClient is one client id with its secret, which may be empty.
type websiteClient struct {
	id, secret string
}

// website is one person's login on the Formlabs website. Like dashboard, it is
// shared by every session the driver builds, because the login belongs to the
// account.
type website struct {
	// api reads and refuses the way the Web API does, with this login's
	// token in place of the API client's.
	api      *dashboard
	site     string
	email    string
	password string

	mu          sync.Mutex
	client      *websiteClient
	token       string
	expires     time.Time
	signInAfter time.Time
}

// printer reads one printer by its serial name.
func (w *website) printer(ctx context.Context, serial string) (dashboardPrinter, error) {
	var out dashboardPrinter

	path := websitePrinterPath + url.PathEscape(serial) + "/"

	token, err := w.bearer(ctx)
	if err != nil {
		return dashboardPrinter{}, err
	}

	err = w.api.get(ctx, token, path, &out)
	if errors.Is(err, errUnauthorized) {
		// A login that ended early, for example because the password
		// changed, is signed in again once.
		w.forget()

		if token, err = w.bearer(ctx); err != nil {
			return dashboardPrinter{}, err
		}

		err = w.api.get(ctx, token, path, &out)
	}

	if err != nil {
		return dashboardPrinter{}, fmt.Errorf("%w: %w", errWebsiteRefused, err)
	}

	return out, nil
}

// forget drops the token, so the next read signs in.
func (w *website) forget() {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.token = ""
}

// bearer answers a token that is good for a while, signing in when there is
// none or the last is near its end.
func (w *website) bearer(ctx context.Context) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := time.Now()
	if w.token != "" && now.Before(w.expires.Add(-websiteRenew)) {
		return w.token, nil
	}

	if now.Before(w.signInAfter) {
		return "", fmt.Errorf("%w: the last sign-in failed; the next is at %s",
			errWebsiteRefused, w.signInAfter.Format(time.RFC3339))
	}

	token, expires, err := w.signIn(ctx, now)
	if err != nil {
		w.signInAfter = now.Add(signInWait)

		return "", err
	}

	w.token, w.expires = token, expires

	return token, nil
}

// signIn signs in with the client found last time, or with each client the
// Dashboard page names until one is taken. The caller holds w.mu.
func (w *website) signIn(ctx context.Context, now time.Time) (string, time.Time, error) {
	clients := []websiteClient{}
	if w.client != nil {
		clients = append(clients, *w.client)
	} else {
		found, err := w.clients(ctx)
		if err != nil {
			return "", time.Time{}, err
		}

		clients = found
	}

	for _, client := range clients {
		token, expires, err := w.tokenFor(ctx, client, now)
		if err == nil {
			w.client = &client

			return token, expires, nil
		}

		if !errors.Is(err, errWebsiteLogin) {
			return "", time.Time{}, err
		}
	}

	// No client was taken: the page may name another one now, so it is read
	// again next time.
	w.client = nil

	return "", time.Time{}, errWebsiteLogin
}

// tokenFor asks for a token with one client. A refusal is errWebsiteLogin.
func (w *website) tokenFor(ctx context.Context, client websiteClient, now time.Time) (string, time.Time, error) {
	callCtx, cancel := context.WithTimeout(ctx, w.api.timeout)
	defer cancel()

	form := url.Values{
		"grant_type": {"password"},
		"username":   {w.email},
		"password":   {w.password},
		"client_id":  {client.id},
	}

	if client.secret != "" {
		form.Set("client_secret", client.secret)
	}

	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, w.api.base+websiteTokenPath,
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("formlabs: build the website sign-in: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := w.api.client.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: the sign-in did not get an answer: %w", errWebsiteRefused, err)
	}

	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized:
		return "", time.Time{}, errWebsiteLogin
	case resp.StatusCode != http.StatusOK:
		return "", time.Time{}, fmt.Errorf("%w: the sign-in answered %s", errWebsiteRefused, resp.Status)
	}

	// The website answered {access, refresh} on 2026-12-21. An OAuth
	// answer, {access_token, expires_in}, is read too.
	var reply struct {
		Access      string  `json:"access"`
		AccessToken string  `json:"access_token"`
		ExpiresIn   float64 `json:"expires_in"`
	}

	if err = json.NewDecoder(io.LimitReader(resp.Body, maxReplyBytes)).Decode(&reply); err != nil {
		return "", time.Time{}, fmt.Errorf("%w: the sign-in answer is not readable", errWebsiteRefused)
	}

	token := cmp.Or(reply.Access, reply.AccessToken)
	if token == "" {
		return "", time.Time{}, fmt.Errorf("%w: the sign-in answer carries no token", errWebsiteRefused)
	}

	expires := now.Add(websiteFallbackLife)

	switch {
	case reply.ExpiresIn > 0:
		expires = now.Add(time.Duration(reply.ExpiresIn * float64(time.Second)))
	default:
		if end, ok := tokenEnd(token); ok {
			expires = end
		}
	}

	return token, expires, nil
}

// tokenEnd reads when a JWT ends from its middle part, which is not secret.
// The signature is not checked: the time only decides when to sign in again,
// and Formlabs checks the token on every request.
func tokenEnd(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}

	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return time.Time{}, false
	}

	var claims struct {
		Exp float64 `json:"exp"`
	}

	if json.Unmarshal(raw, &claims) != nil || claims.Exp <= 0 {
		return time.Time{}, false
	}

	return time.Unix(int64(claims.Exp), 0), true
}

// clients reads the Dashboard page and its scripts, and answers every client
// id they name, each with every secret they name and with none.
func (w *website) clients(ctx context.Context) ([]websiteClient, error) {
	page, err := w.download(ctx, w.site+"/", maxPageBytes, w.api.timeout)
	if err != nil {
		return nil, err
	}

	base, err := url.Parse(w.site + "/")
	if err != nil {
		return nil, fmt.Errorf("%w: the website address is not readable", errWebsiteRefused)
	}

	code := string(page)
	read := 0

	for _, match := range scriptPattern.FindAllStringSubmatch(string(page), -1) {
		// The page writes the address with HTML escapes, such as &#x2F;.
		src := html.UnescapeString(match[1])
		if !strings.Contains(strings.ToLower(src), ".js") || read >= maxScripts {
			continue
		}

		script, err := base.Parse(src)
		if err != nil || !w.ownScript(base, script) {
			continue
		}

		body, err := w.download(ctx, script.String(), maxScriptBytes, scriptTimeout)
		if err != nil {
			return nil, err
		}

		code += "\n" + string(body)
		read++
	}

	ids := unique(clientIDPattern.FindAllStringSubmatch(code, -1))
	secrets := unique(clientSecretPattern.FindAllStringSubmatch(code, -1))

	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: the Dashboard page names no client; Formlabs may sign in another way now",
			errWebsiteRefused)
	}

	out := make([]websiteClient, 0, len(ids)*(len(secrets)+1))
	for _, id := range ids {
		for _, secret := range secrets {
			out = append(out, websiteClient{id: id, secret: secret})
		}

		out = append(out, websiteClient{id: id})
	}

	return out, nil
}

// ownScript keeps the scripts of the site itself and of Formlabs' own hosts,
// fetched the same way as the page.
func (w *website) ownScript(page, script *url.URL) bool {
	if script.Scheme != page.Scheme {
		return false
	}

	host := strings.ToLower(script.Hostname())

	return host == strings.ToLower(page.Hostname()) || strings.HasSuffix(host, ".formlabs.com")
}

// download reads one address, refusing a body over limit.
func (w *website) download(ctx context.Context, address string, limit int64, timeout time.Duration) ([]byte, error) {
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("formlabs: build the request for %s: %w", address, err)
	}

	resp, err := w.api.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %s did not answer: %w", errWebsiteRefused, address, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s answered %s", errWebsiteRefused, address, resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read %s: %w", errWebsiteRefused, address, err)
	}

	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%w: %s is over %d bytes", errWebsiteRefused, address, limit)
	}

	return body, nil
}

// unique is the first group of each match, each value once, in the order
// found.
func unique(matches [][]string) []string {
	seen := map[string]bool{}
	out := []string{}

	for _, match := range matches {
		if !seen[match[1]] {
			seen[match[1]] = true
			out = append(out, match[1])
		}
	}

	return out
}

// webState is how the website API last answered a session.
type webState int32

const (
	webUnknown webState = iota
	webAnswered
	webFailed
)

// withWebsiteRun fills in the running run from the website API when the
// Dashboard answer left it out or gave it no picture. It runs only while
// PreFormServer says a print is on, so the website is asked once a Dashboard
// interval while a printer prints, and never while it is idle.
func (s *Session) withWebsiteRun(ctx context.Context, printer dashboardPrinter) dashboardPrinter {
	if s.web == nil {
		return printer
	}

	current := printer.PrinterStatus.CurrentPrintRun
	if current != nil && current.GUID != "" {
		if thumb, ok := current.Thumbnail.get(); ok && thumb.URL != "" {
			return printer
		}
	}

	answer, err := s.web.printer(ctx, s.settings.dashSerial)
	if err != nil {
		if ctx.Err() == nil && webState(s.webState.Swap(int32(webFailed))) != webFailed {
			s.log.WarnContext(ctx, "the Formlabs website API did not answer", "error", err.Error())
		}

		return printer
	}

	s.webState.Store(int32(webAnswered))

	running := answer.PrinterStatus.CurrentPrintRun
	if !running.active() {
		return printer
	}

	switch {
	case current == nil || current.GUID == "":
		run := *running
		printer.PrinterStatus.CurrentPrintRun = &run
	case current.GUID == running.GUID:
		run := *current
		run.Thumbnail = running.Thumbnail
		printer.PrinterStatus.CurrentPrintRun = &run
	}

	return printer
}
