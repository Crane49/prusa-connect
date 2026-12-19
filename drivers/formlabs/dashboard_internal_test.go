package formlabs

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// fakeDashboard serves the two Web API routes this driver reads, with the
// credentials id and secret.
type fakeDashboard struct {
	tokens   atomic.Int32
	reads    atomic.Int32
	revoke   atomic.Bool // the next printer read answers 401 once
	limited  atomic.Bool // every request answers 429
	lastForm atomic.Pointer[string]
}

func (f *fakeDashboard) start(t *testing.T) *dashboard {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("POST "+tokenPath, func(w http.ResponseWriter, r *http.Request) {
		if f.limited.Load() {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)

			return
		}

		if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "client_credentials" ||
			r.PostForm.Get("client_id") != "id" || r.PostForm.Get("client_secret") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		f.tokens.Add(1)
		_, _ = w.Write([]byte(`{"access_token":"token-` + string(rune('0'+f.tokens.Load())) +
			`","expires_in":86400,"token_type":"Bearer"}`))
	})
	mux.HandleFunc("GET "+printerPath+"{serial}/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		if f.revoke.CompareAndSwap(true, false) {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		f.reads.Add(1)
		_, _ = w.Write([]byte(`{"serial":"` + r.PathValue("serial") + `","alias":"Resin bay",
			"printer_status":{"status":"PRINTING","current_print_run":{"guid":"g-1","name":"bracket_v3",
			"status":"PRINTING","layer_count":1200,"currently_printing_layer":300,
			"estimated_time_remaining_ms":3600000.5,"print_started_at":"2026-12-18T17:58:00Z",
			"material_name":"Clear V5","volume_ml":42.25}},
			"tank_status":{"tank":{"serial":"t-1","material":"FLAPCL01","layers_printed":51234}}}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &dashboard{
		client: server.Client(), base: server.URL, clientID: "id", clientSecret: "secret", timeout: time.Second,
	}
}

func TestTheDashboardReadsAPrinterWithOneToken(t *testing.T) {
	t.Parallel()

	fake := &fakeDashboard{}
	dash := fake.start(t)

	for range 3 {
		printer, err := dash.printer(t.Context(), examplePrinter)
		if err != nil {
			t.Fatal(err)
		}

		run := printer.PrinterStatus.CurrentPrintRun
		if printer.Serial != examplePrinter || run == nil || run.GUID != "g-1" || *run.CurrentlyPrintingLayer != 300 {
			t.Fatalf("the printer read as %+v", printer)
		}

		if !run.startedAt().Equal(time.Date(2026, 12, 18, 17, 58, 0, 0, time.UTC)) {
			t.Fatalf("the start reads as %s", run.startedAt())
		}
	}

	if got := fake.tokens.Load(); got != 1 {
		t.Fatalf("three reads asked for %d tokens, want 1", got)
	}
}

func TestARevokedTokenIsReplacedOnce(t *testing.T) {
	t.Parallel()

	fake := &fakeDashboard{}
	dash := fake.start(t)

	if _, err := dash.printer(t.Context(), examplePrinter); err != nil {
		t.Fatal(err)
	}

	fake.revoke.Store(true)

	if _, err := dash.printer(t.Context(), examplePrinter); err != nil {
		t.Fatalf("a revoked token was not replaced: %v", err)
	}

	if got := fake.tokens.Load(); got != 2 {
		t.Fatalf("asked for %d tokens, want 2", got)
	}
}

func TestWrongCredentialsAreARefusal(t *testing.T) {
	t.Parallel()

	fake := &fakeDashboard{}
	dash := fake.start(t)
	dash.clientSecret = "wrong"

	_, err := dash.printer(t.Context(), examplePrinter)
	if !errors.Is(err, errDashboardRefused) {
		t.Fatalf("wrong credentials answered %v, want a refusal", err)
	}
}

func TestARateLimitIsWaitedOut(t *testing.T) {
	t.Parallel()

	fake := &fakeDashboard{}
	dash := fake.start(t)
	fake.limited.Store(true)

	if _, err := dash.printer(t.Context(), examplePrinter); !errors.Is(err, errDashboardRefused) {
		t.Fatalf("a rate limit answered %v, want a refusal", err)
	}

	fake.limited.Store(false)

	// The Web API said 120 seconds, so the next call sends nothing.
	if _, err := dash.printer(t.Context(), examplePrinter); !errors.Is(err, errDashboardRefused) {
		t.Fatalf("a call inside the wait answered %v, want a refusal", err)
	}

	if fake.tokens.Load() != 0 || fake.reads.Load() != 0 {
		t.Fatal("a request was sent before the Web API said it would take one")
	}
}

// TestWrongCredentialsSayWhatToFix names the two keys to copy again, which is
// what an operator reading the log needs, rather than a token nobody typed.
func TestWrongCredentialsSayWhatToFix(t *testing.T) {
	t.Parallel()

	fake := &fakeDashboard{}
	dash := fake.start(t)
	dash.clientSecret = "copied with a space "

	_, err := dash.printer(t.Context(), examplePrinter)
	if !errors.Is(err, errCredentials) {
		t.Fatalf("wrong credentials answered %v, want the credentials refusal", err)
	}
}
