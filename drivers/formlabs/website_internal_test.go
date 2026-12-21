package formlabs

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// The client and login the fake website takes. They are made up.
const (
	fakeWebClientID     = "exampleWebsiteClientId0001"
	fakeWebClientSecret = "exampleWebsiteClientSecret01"
	fakeWebEmail        = "operator@example.com"
	fakeWebPassword     = "example-password"
)

// fakeWebsite is the Dashboard page, its script, the sign-in and the printer
// answer, on one server like api.formlabs.com and its page in a test.
type fakeWebsite struct {
	// running is the printer's current run as JSON, or null.
	running string
	// expires is when the tokens the sign-in gives end.
	expires time.Time

	signIns atomic.Int32
	reads   atomic.Int32
	// refuseNext makes the next printer read answer 401.
	refuseNext atomic.Bool
	// lastToken is the token the sign-in gave last.
	lastToken atomic.Value
}

// jwtEnding is a token shaped like a JWT whose middle part ends at end. The
// signature is made up: the driver does not check it.
func jwtEnding(end time.Time, n int32) string {
	enc := base64.RawURLEncoding

	return enc.EncodeToString([]byte(`{"alg":"RS512","typ":"JWT"}`)) + "." +
		enc.EncodeToString([]byte(`{"token_type":"access","exp":`+strconv.FormatInt(end.Unix(), 10)+
			`,"jti":"`+strconv.Itoa(int(n))+`"}`)) + ".signature"
}

func (f *fakeWebsite) start(t *testing.T) *website {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		// The page writes the script's address with HTML escapes, as the
		// real page did on 2026-12-21.
		_, _ = w.Write([]byte(`<!doctype html><html><head>` +
			`<script src="&#x2F;static&#x2F;js&#x2F;main.js?version&#x3D;abc"></script>` +
			`</head><body></body></html>`))
	})
	mux.HandleFunc("GET /static/js/main.js", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`var a={clientId:"otherClientIdThatIsRefused1"};` +
			`var b={client_id:"` + fakeWebClientID + `",client_secret:"` + fakeWebClientSecret + `"};`))
	})
	mux.HandleFunc("POST "+websiteTokenPath, func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("grant_type") != "password" || r.FormValue("client_id") != fakeWebClientID ||
			r.FormValue("client_secret") != fakeWebClientSecret || r.FormValue("username") != fakeWebEmail ||
			r.FormValue("password") != fakeWebPassword {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		n := f.signIns.Add(1)
		token := jwtEnding(f.expires, n)
		f.lastToken.Store(token)

		_, _ = w.Write([]byte(`{"refresh":"` + jwtEnding(f.expires, -n) + `","access":"` + token + `"}`))
	})
	mux.HandleFunc("GET "+websitePrinterPath+"{serial}/", func(w http.ResponseWriter, r *http.Request) {
		f.reads.Add(1)

		token, _ := f.lastToken.Load().(string)
		// The website takes only "Bearer", with a capital B, as it did on
		// 2026-12-21.
		if f.refuseNext.Swap(false) || r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		_, _ = w.Write([]byte(`{"serial": "` + r.PathValue("serial") + `", "printer_status": ` +
			`{"status": "PRINTING", "current_print_run": ` + f.running + `}}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	if f.expires.IsZero() {
		f.expires = time.Now().Add(90 * 24 * time.Hour)
	}

	return &website{
		api:      &dashboard{client: server.Client(), base: server.URL, timeout: time.Second, scheme: "Bearer"},
		site:     server.URL,
		email:    fakeWebEmail,
		password: fakeWebPassword,
	}
}

const websiteRunJSON = `{"guid": "run-live", "name": "Example Part", "status": "PRINTING",
	"layer_count": 980, "currently_printing_layer": 13,
	"print_thumbnail": {"thumbnail": "https://pictures.example.com/run-live.png"}}`

// TestTheWebsiteSignsInWithThePagesClientAndReadsTheRunningRun holds the
// whole path: the client comes from the page's script, the sign-in takes the
// password, and two reads share one sign-in.
func TestTheWebsiteSignsInWithThePagesClientAndReadsTheRunningRun(t *testing.T) {
	t.Parallel()

	fake := &fakeWebsite{running: websiteRunJSON}
	web := fake.start(t)

	for range 2 {
		printer, err := web.printer(t.Context(), examplePrinter)
		if err != nil {
			t.Fatal(err)
		}

		run := printer.PrinterStatus.CurrentPrintRun
		if run == nil || run.GUID != "run-live" || run.Name != "Example Part" || *run.CurrentlyPrintingLayer != 13 {
			t.Fatalf("the running run is %+v", run)
		}
	}

	if got := fake.signIns.Load(); got != 1 {
		t.Fatalf("two reads signed in %d times, want 1", got)
	}

	if end := web.expires; end.Unix() != fake.expires.Unix() {
		t.Fatalf("the login ends at %s, want the token's own end %s", end, fake.expires)
	}
}

// TestAWrongPasswordIsNotSentAgainAtOnce keeps a refused login from being
// tried every Dashboard interval.
func TestAWrongPasswordIsNotSentAgainAtOnce(t *testing.T) {
	t.Parallel()

	fake := &fakeWebsite{running: websiteRunJSON}
	web := fake.start(t)
	web.password = "not-the-password"

	_, err := web.printer(t.Context(), examplePrinter)
	if !errors.Is(err, errWebsiteLogin) {
		t.Fatalf("a wrong password answered %v, want errWebsiteLogin", err)
	}

	web.password = fakeWebPassword

	if _, err = web.printer(t.Context(), examplePrinter); err == nil {
		t.Fatal("a sign-in ran again before signInWait passed")
	}

	if fake.signIns.Load() != 0 {
		t.Fatalf("the fake took %d sign-ins, want none", fake.signIns.Load())
	}
}

// TestAWebsiteTokenRefusedEarlySignsInAgainOnce covers a login that ended
// before its time, for example after the password changed.
func TestAWebsiteTokenRefusedEarlySignsInAgainOnce(t *testing.T) {
	t.Parallel()

	fake := &fakeWebsite{running: websiteRunJSON}
	web := fake.start(t)

	if _, err := web.printer(t.Context(), examplePrinter); err != nil {
		t.Fatal(err)
	}

	fake.refuseNext.Store(true)

	if _, err := web.printer(t.Context(), examplePrinter); err != nil {
		t.Fatalf("a refused token was not replaced: %v", err)
	}

	if got := fake.signIns.Load(); got != 2 {
		t.Fatalf("signed in %d times, want 2", got)
	}
}

// TestALoginNearItsEndIsRenewed signs in again inside websiteRenew of the end.
func TestALoginNearItsEndIsRenewed(t *testing.T) {
	t.Parallel()

	fake := &fakeWebsite{running: websiteRunJSON, expires: time.Now().Add(time.Hour)}
	web := fake.start(t)

	for range 2 {
		if _, err := web.printer(t.Context(), examplePrinter); err != nil {
			t.Fatal(err)
		}
	}

	if got := fake.signIns.Load(); got != 2 {
		t.Fatalf("a login an hour from its end was used %d times without renewing", 3-got)
	}
}

func TestTokenEndReadsAJWTAndRefusesAnythingElse(t *testing.T) {
	t.Parallel()

	end := time.Date(2027, 3, 21, 19, 49, 5, 0, time.UTC)
	if got, ok := tokenEnd(jwtEnding(end, 1)); !ok || !got.Equal(end) {
		t.Fatalf("tokenEnd = %s, %v; want %s", got, ok, end)
	}

	for _, token := range []string{"", "opaque", "a.b", "a.!!!.c", "a." + base64.RawURLEncoding.EncodeToString([]byte(`{}`)) + ".c"} {
		if _, ok := tokenEnd(token); ok {
			t.Fatalf("tokenEnd read an end from %q", token)
		}
	}
}

// TestAScriptOnAnotherHostIsNotRead keeps the client search on Formlabs' own
// hosts.
func TestAScriptOnAnotherHostIsNotRead(t *testing.T) {
	t.Parallel()

	web := &website{}
	page := mustURL(t, "https://dashboard.formlabs.com/")

	for address, want := range map[string]bool{
		"https://dashboard.formlabs.com/static/main.js":       true,
		"https://dashboardstatic.formlabs.com/static/main.js": true,
		"https://cdn.example.com/main.js":                     false,
		"http://dashboardstatic.formlabs.com/static/main.js":  false,
		"https://formlabs.com.example.com/main.js":            false,
		"https://dashboardstatic.formlabs.com.evil.test/x.js": false,
	} {
		if got := web.ownScript(page, mustURL(t, address)); got != want {
			t.Errorf("ownScript(%s) = %v, want %v", address, got, want)
		}
	}
}

// TestTheWebsiteKeysAreCheckedTogether covers the config rules: off reads no
// login, and on needs the Dashboard client and the login.
func TestTheWebsiteKeysAreCheckedTogether(t *testing.T) {
	t.Parallel()

	client := `"dashboard_client_id": "id", "dashboard_client_secret": "secret"`

	for name, tc := range map[string]struct {
		config  string
		wantErr bool
		wantWeb bool
	}{
		"off with a login":     {config: `{` + client + `, "website_email": "a@example.com", "website_password": "p"}`},
		"on with everything":   {config: `{` + client + `, "website_api": true, "website_email": "a@example.com", "website_password": "p"}`, wantWeb: true},
		"on with no password":  {config: `{` + client + `, "website_api": true, "website_email": "a@example.com"}`, wantErr: true},
		"on with no Dashboard": {config: `{"website_api": true, "website_email": "a@example.com", "website_password": "p"}`, wantErr: true},
	} {
		driver, err := New(connectorapi.Spec{Ref: "formlabs", Type: Type, Config: []byte(tc.config)})
		if (err != nil) != tc.wantErr {
			t.Fatalf("%s: New answered %v", name, err)
		}

		if err != nil {
			if !fault.HasCode(err, InvalidConfig.Code()) {
				t.Fatalf("%s: the refusal is %v, want INVALID_CONFIG", name, err)
			}

			continue
		}

		if got := driver.(*Driver).web != nil; got != tc.wantWeb {
			t.Fatalf("%s: the driver reads the website: %v, want %v", name, got, tc.wantWeb)
		}

		// The website API refuses "bearer" in lower case.
		if web := driver.(*Driver).web; web != nil && web.api.scheme != "Bearer" {
			t.Fatalf("%s: the website token is sent after %q, want Bearer", name, web.api.scheme)
		}
	}
}

// TestASessionNamesARunningPrintFromTheWebsite runs the whole loop with a
// Dashboard that leaves the running run out, as a Form Studio 1 does: the
// website names the print, gives it the run's id and points it at its picture.
func TestASessionNamesARunningPrintFromTheWebsite(t *testing.T) {
	t.Parallel()

	fake := &fakeWebsite{running: websiteRunJSON}
	web := fake.start(t)

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+tokenPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"token","expires_in":86400}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"serial": "s", "printer_status": {"status": "UNKNOWN", "current_print_run": null}}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/prints/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"results": []}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	dash := &dashboard{client: server.Client(), base: server.URL, clientID: "id", clientSecret: "secret", timeout: time.Second}

	local := &switchable{}
	preform := local.serve(t, "2-printing-88min.json")

	first, err := find(t.Context(), preform, examplePrinter)
	if err != nil {
		t.Fatal(err)
	}

	session := newSession(preform, dash, web, first, connectorapi.Identity{Model: Model},
		connectorapi.Set{VerbSendStateInfo: {Flag: true}}, settings{
			poll: 20 * time.Millisecond, dashPoll: 20 * time.Millisecond, grace: time.Minute,
			dashSerial: examplePrinter, discoverEvery: time.Minute,
		}, nopLogger())
	t.Cleanup(func() { _ = session.Close() })

	// The host is told the job paths in the order of their names, so the
	// path comes after the name and the id.
	named := until(t, session, connectorapi.JobPathPath)
	if name, _ := valueOf(t, named, connectorapi.JobDisplayPath); name != `"Example Part"` {
		t.Fatalf("the running print is named %s, want Example Part", name)
	}

	if id, _ := valueOf(t, named, connectorapi.JobIDPath); id != `"run-live"` {
		t.Fatalf("the running print's id is %s, want the website run's", id)
	}

	if path, _ := valueOf(t, named, connectorapi.JobPathPath); path != `"dashboard/run-live"` {
		t.Fatalf("the running print's path is %s, want its run on the Dashboard storage", path)
	}

	reach := until(t, session, websiteReachablePath)
	if value, _ := valueOf(t, reach, websiteReachablePath); value != "true" {
		t.Fatalf("%s = %s, want true", websiteReachablePath, value)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()

	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}

	return parsed
}
