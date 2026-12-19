package formlabs

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// switchable is a PreFormServer whose list can be swapped for another
// recorded one, or switched off.
type switchable struct {
	body atomic.Pointer[[]byte]
	down atomic.Bool
	// lost is a PreFormServer that has restarted: it lists only its virtual
	// printers until a search of the network finds the real one again.
	lost     atomic.Bool
	searches atomic.Int32
}

// virtualOnly is a list with no real printer, as a PreFormServer that has just
// started answers.
const virtualOnly = `{"count":1,"devices":[{"id":"Form 4","product_name":"Form 4","connection_type":"VIRTUAL"}]}`

func (s *switchable) serve(t *testing.T, fixture string) preform {
	t.Helper()

	s.use(t, fixture)

	mux := http.NewServeMux()
	mux.HandleFunc("GET "+listPath, func(w http.ResponseWriter, _ *http.Request) {
		if s.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		if s.lost.Load() {
			_, _ = w.Write([]byte(virtualOnly))

			return
		}

		_, _ = w.Write(*s.body.Load())
	})
	mux.HandleFunc("POST "+discoverPath, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["printer"] != nil {
			// PreFormServer 3.66 refuses a search that names a printer.
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		s.searches.Add(1)
		s.lost.Store(false)
		_, _ = w.Write([]byte(`{"count":0,"devices":[]}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return preform{client: server.Client(), base: server.URL, timeout: time.Second}
}

func (s *switchable) use(t *testing.T, fixture string) {
	t.Helper()

	body, err := os.ReadFile("testdata/" + fixture)
	if err != nil {
		t.Fatal(err)
	}

	s.body.Store(&body)
}

func startSession(t *testing.T, local preform, set settings) *Session {
	t.Helper()

	first, err := find(t.Context(), local, examplePrinter)
	if err != nil {
		t.Fatal(err)
	}

	session := newSession(local, nil, first, connectorapi.Identity{Model: Model},
		connectorapi.Set{VerbSendStateInfo: {Flag: true}}, set, nopLogger())
	t.Cleanup(func() { _ = session.Close() })

	return session
}

// until reads patches until one has path, and answers every patch read on the
// way, in order.
func until(t *testing.T, s *Session, path string) []connectorapi.StatePatch {
	t.Helper()

	var got []connectorapi.StatePatch

	deadline := time.After(10 * time.Second)

	for {
		select {
		case patch, ok := <-s.State():
			if !ok {
				t.Fatalf("the state channel closed before %s was written; read %v", path, got)
			}

			got = append(got, patch)
			if patch.Path == path {
				return got
			}
		case <-deadline:
			t.Fatalf("%s was never written; read %v", path, got)
		}
	}
}

func valueOf(t *testing.T, patches []connectorapi.StatePatch, path string) (string, int) {
	t.Helper()

	for index, patch := range patches {
		if patch.Path == path {
			return string(patch.Value), index
		}
	}

	t.Fatalf("%s is not among %v", path, patches)

	return "", -1
}

// TestTheHostReadsAPrintInTheOrderItNeeds drives a session through the
// recorded print with Do, and checks what the host is told and in what order:
// the running state before the new print's id, and the outcome before the
// state that ends it.
func TestTheHostReadsAPrintInTheOrderItNeeds(t *testing.T) {
	t.Parallel()

	server := &switchable{}
	local := server.serve(t, "1-idle.json")
	session := startSession(t, local, settings{
		poll: time.Hour, dashPoll: time.Minute, grace: time.Minute, discoverEvery: time.Minute,
	})

	idle := until(t, session, cartridgesRoot+"0400000000c001/remaining_ml")
	if state, _ := valueOf(t, idle, statePath); state != `"READY"` {
		t.Fatalf("idle reads as %s", state)
	}

	if left, _ := valueOf(t, idle, cartridgesRoot+"0400000000c001/remaining_ml"); left != "500" {
		t.Fatalf("the cartridge has %s mL left, want 500", left)
	}

	refresh := func(fixture string) {
		t.Helper()

		server.use(t, fixture)

		result, err := session.Do(t.Context(), connectorapi.Command{Verb: VerbSendStateInfo})
		if err != nil || !result.OK {
			t.Fatalf("Do: %v %+v", err, result)
		}
	}

	refresh("2-printing-88min.json")

	started := until(t, session, connectorapi.JobTimeRemainingPath)
	state, stateAt := valueOf(t, started, statePath)
	_, idAt := valueOf(t, started, connectorapi.JobIDPath)

	if state != `"PRINTING"` || stateAt > idAt {
		t.Fatalf("the print opened as %s at %d with its id at %d; the host needs the state first", state, stateAt, idAt)
	}

	if left, _ := valueOf(t, started, connectorapi.JobTimeRemainingPath); left != "5269" {
		t.Fatalf("the time left is %s s, want 5269", left)
	}

	refresh("6-done.json")

	ended := until(t, session, statePath)
	state, stateAt = valueOf(t, ended, statePath)
	outcome, outcomeAt := valueOf(t, ended, connectorapi.JobOutcomePath)

	if state != `"FINISHED"` || outcome != `"finished"` || outcomeAt > stateAt {
		t.Fatalf("the print ended as %s %s, outcome at %d and state at %d; the host needs the outcome first",
			state, outcome, outcomeAt, stateAt)
	}

	refresh("1-idle.json")

	cleared := until(t, session, statePath)
	if gone, _ := valueOf(t, cleared, connectorapi.JobIDPath); gone != "null" {
		t.Fatalf("the print id is %s after the printer was cleared, want it removed", gone)
	}

	if state, _ = valueOf(t, cleared, statePath); state != `"READY"` {
		t.Fatalf("the cleared printer reads as %s", state)
	}

}

// TestAPrinterGoneLongerThanTheGraceEndsTheSession is how the host learns a
// printer is offline: the state channel closes. A failure inside the grace
// changes nothing.
func TestAPrinterGoneLongerThanTheGraceEndsTheSession(t *testing.T) {
	t.Parallel()

	server := &switchable{}
	local := server.serve(t, "2-printing-88min.json")
	session := startSession(t, local, settings{
		poll: 20 * time.Millisecond, dashPoll: time.Minute, grace: 200 * time.Millisecond,
		discoverEvery: time.Minute,
	})

	until(t, session, connectorapi.JobIDPath)
	server.down.Store(true)

	deadline := time.After(10 * time.Second)

	for {
		select {
		case patch, ok := <-session.State():
			if !ok {
				return
			}

			if patch.Path == statePath {
				t.Fatalf("a printer out of reach changed the state to %s inside the grace", patch.Value)
			}
		case <-deadline:
			t.Fatal("the session outlived the grace period by seconds")
		}
	}
}

func nopLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// TestAPrinterPreFormServerForgotIsFoundAgain is a PreFormServer that
// restarted mid-session, seen on 2026-12-19: it lists no real printer until a
// search of the network, and it refuses a search that names one. The session
// searches once and goes on, with no state change in between.
func TestAPrinterPreFormServerForgotIsFoundAgain(t *testing.T) {
	t.Parallel()

	server := &switchable{}
	local := server.serve(t, "1-idle.json")
	session := startSession(t, local, settings{
		poll: 20 * time.Millisecond, dashPoll: time.Minute, grace: time.Minute,
		discoverEvery: 0,
	})

	until(t, session, cartridgesRoot+"0400000000c001/remaining_ml")

	server.use(t, "2-printing-88min.json")
	server.lost.Store(true)

	until(t, session, connectorapi.JobIDPath)

	if got := server.searches.Load(); got < 1 {
		t.Fatalf("the session found the printer again after %d searches; it should have searched", got)
	}
}
