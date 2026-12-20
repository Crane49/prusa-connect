package formlabs_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime/debug"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi/connectorapitest"
	"github.com/prusa3d/prusa-connect/sdk/extension"
	"github.com/prusa3d/prusa-connect/sdk/fault"

	formlabs "github.com/crane49/prusa-driver-formlabs"
)

// Qualified is how an operator selects this driver when another module has
// registered the same bare name.
const Qualified = "com.github.aux.crane49.prusa-driver-formlabs/formlabs"

// examplePrinter is the serial name the recorded fixtures carry, in place of
// the real printer's.
const examplePrinter = "FormStudio1-ExampleDevice"

// TestContract runs the published conformance suite against a PreFormServer
// that answers with a list recorded from a real one.
func TestContract(t *testing.T) {
	connectorapitest.RunDriverContract(t, func(t *testing.T) connectorapitest.Subject {
		return connectorapitest.Subject{
			Driver:      formlabs.NewDriver(formlabs.Options{}),
			Endpoint:    connectorapi.Endpoint{Address: startPreFormServer(t, "1-idle.json")},
			Connectable: true,
			SafeVerb:    formlabs.VerbSendStateInfo,
		}
	})
}

// TestTheDriverIsRegistered proves init ran and the descriptor was accepted.
func TestTheDriverIsRegistered(t *testing.T) {
	for _, descriptor := range connectorapi.Descriptors() {
		if descriptor.Name() == formlabs.Type.String() {
			return
		}
	}

	t.Fatalf("%s registered nothing, so no host can build it", formlabs.Type)
}

// TestTheNameAnOperatorWrites pins the qualified name the README documents.
func TestTheNameAnOperatorWrites(t *testing.T) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		t.Fatal("this binary carries no build info, so the module path cannot be read")
	}

	namespace, err := extension.NamespaceOf(info.Main.Path)
	if err != nil {
		t.Fatalf("no host can give %s a namespace: %v", info.Main.Path, err)
	}

	if got := namespace.String() + "/" + formlabs.Type.String(); got != Qualified {
		t.Fatalf("module %s registers as %q, and this driver documents %q", info.Main.Path, got, Qualified)
	}
}

// TestTheDeclaredDefaultsAreTheOnesTheCodeUses holds the settings table and
// the code to the same numbers.
func TestTheDeclaredDefaultsAreTheOnesTheCodeUses(t *testing.T) {
	t.Parallel()

	want := map[string]string{
		"timeout":                   formlabs.DefaultTimeout.String(),
		"poll_interval":             formlabs.DefaultPollInterval.String(),
		"dashboard_interval":        formlabs.DefaultDashboardInterval.String(),
		"dashboard_events_interval": formlabs.DefaultEventsInterval.String(),
		"dashboard_url":             formlabs.DefaultDashboardURL,
	}

	for _, option := range formlabs.Doc().Options {
		if option.Summary == "" || len(option.Summary) > 120 {
			t.Errorf("%s: the summary is %d characters. Write one sentence of at most 120",
				option.Key, len(option.Summary))
		}

		if expected, ok := want[option.Key]; ok {
			if option.Default != expected {
				t.Errorf("%s: the table declares %q and the code uses %q", option.Key, option.Default, expected)
			}

			delete(want, option.Key)
		}
	}

	for key := range want {
		t.Errorf("%s is not declared, so an operator cannot find it", key)
	}
}

// TestTheSecretIsDeclaredAsOne keeps the client secret masked in forms and out
// of logs.
func TestTheSecretIsDeclaredAsOne(t *testing.T) {
	t.Parallel()

	for _, option := range formlabs.Doc().Options {
		if option.Key == "dashboard_client_secret" {
			if option.Type != extension.OptionSecret {
				t.Fatalf("dashboard_client_secret is declared as %s, want %s", option.Type, extension.OptionSecret)
			}

			return
		}
	}

	t.Fatal("dashboard_client_secret is not declared")
}

// TestConfigBlocks is both halves of New: what it accepts and what it refuses,
// by code.
func TestConfigBlocks(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		config string
		ok     bool
	}{
		"empty":                       {`{}`, true},
		"every key":                   {`{"timeout":"3s","poll_interval":"5s","dashboard_client_id":"a","dashboard_client_secret":"b","dashboard_interval":"2m","dashboard_events_interval":"5m","dashboard_url":"https://api.formlabs.com"}`, true},
		"a loopback test dashboard":   {`{"dashboard_url":"http://127.0.0.1:9999"}`, true},
		"a timeout that is not one":   {`{"timeout":"soon"}`, false},
		"a poll faster than 2s":       {`{"poll_interval":"1s"}`, false},
		"a dashboard faster than 30s": {`{"dashboard_interval":"10s"}`, false},
		"events faster than 30s":      {`{"dashboard_events_interval":"10s"}`, false},
		"an id with no secret":        {`{"dashboard_client_id":"a"}`, false},
		"a secret with no id":         {`{"dashboard_client_secret":"b"}`, false},
		"a dashboard over plain http": {`{"dashboard_url":"http://api.formlabs.com"}`, false},
		"a dashboard that is no url":  {`{"dashboard_url":"::"}`, false},
		"a block that is not json":    {`[`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := formlabs.New(connectorapi.Spec{Config: json.RawMessage(test.config)})
			if test.ok && err != nil {
				t.Fatalf("refused: %v", err)
			}

			if !test.ok && !fault.HasCode(err, formlabs.InvalidConfig.Code()) {
				t.Fatalf("the refusal is %v, want %s", err, formlabs.InvalidConfig.Code())
			}
		})
	}
}

// TestAPreFormServerThatDoesNotAnswerIsReportedByCode names the address an
// operator has to check.
func TestAPreFormServerThatDoesNotAnswerIsReportedByCode(t *testing.T) {
	t.Parallel()

	dead := httptest.NewServer(http.NewServeMux())
	dead.Close()

	_, err := formlabs.NewDriver(formlabs.Options{Timeout: time.Second}).
		Connect(t.Context(), connectorapi.Endpoint{Address: dead.URL}, connectorapi.Set{})
	if !fault.HasCode(err, formlabs.PreFormServerUnreachable.Code()) {
		t.Fatalf("the failure is %v, want %s", err, formlabs.PreFormServerUnreachable.Code())
	}
}

// TestFindingThePrinter covers the endpoint option printer: by serial name, by
// address, left out, and naming a printer that is not there.
func TestFindingThePrinter(t *testing.T) {
	t.Parallel()

	address := startPreFormServer(t, "1-idle.json")

	for name, test := range map[string]struct {
		printer string
		ok      bool
	}{
		"left out, with one real printer": {"", true},
		"by serial name":                  {examplePrinter, true},
		"by serial name in another case":  {"formstudio1-exampledevice", true},
		"by address":                      {"198.51.100.20", true},
		"a virtual printer":               {"Form Studio 1", false},
		"a printer that is not there":     {"Form4-Nowhere", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			endpoint := connectorapi.Endpoint{Address: address, Options: map[string]string{
				formlabs.OptionPrinter: test.printer,
			}}

			session, err := formlabs.NewDriver(formlabs.Options{Timeout: time.Second}).
				Connect(t.Context(), endpoint, connectorapi.Set{formlabs.VerbSendStateInfo: {Flag: true}})
			if !test.ok {
				if !fault.HasCode(err, formlabs.PrinterNotFound.Code()) {
					t.Fatalf("the failure is %v, want %s", err, formlabs.PrinterNotFound.Code())
				}

				return
			}

			if err != nil {
				t.Fatalf("Connect: %v", err)
			}

			t.Cleanup(func() { _ = session.Close() })

			want := connectorapi.Identity{
				Vendor: formlabs.Vendor, Model: formlabs.Model, Serial: examplePrinter,
				Firmware: connectorapi.NewFirmwareLabel("1.1.0-3210"),
				UnitUID:  "formlabs:" + examplePrinter,
			}
			if got := session.Identity(); got != want {
				t.Fatalf("the identity is %+v, want %+v", got, want)
			}
		})
	}
}

// startPreFormServer serves a recorded device list and answers a discovery
// request the way PreFormServer does, with an empty body.
func startPreFormServer(t *testing.T, fixture string) string {
	t.Helper()

	body, err := os.ReadFile("testdata/" + fixture)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/device/list/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
	mux.HandleFunc("POST /v1/device/discover/", func(w http.ResponseWriter, r *http.Request) {
		refuseANamedSearch(w, r)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server.URL
}

// TestTheProfileFileCoversTheDeclaredModel holds the profile file to the
// dialect: it names the model the driver declares, and offers nothing the
// baseline does not hold, since a profile can only narrow. The host's own
// loader checks the rest when the connector mounts.
func TestTheProfileFileCoversTheDeclaredModel(t *testing.T) {
	t.Parallel()

	var file struct {
		Schema   int `json:"schema"`
		Profiles []struct {
			Model    string `json:"model"`
			Firmware struct {
				From string `json:"from"`
			} `json:"firmware"`
			Capabilities connectorapi.Set `json:"capabilities"`
		} `json:"profiles"`
	}

	driver := formlabs.NewDriver(formlabs.Options{})
	if err := json.Unmarshal(driver.ProfileFile(), &file); err != nil {
		t.Fatalf("the profile file is not readable: %v", err)
	}

	if file.Schema != 1 || len(file.Profiles) == 0 {
		t.Fatalf("the profile file has schema %d and %d profiles", file.Schema, len(file.Profiles))
	}

	baseline := driver.Baseline()

	for _, profile := range file.Profiles {
		if profile.Model != formlabs.Model {
			t.Errorf("a profile names %q, and the driver declares %q", profile.Model, formlabs.Model)
		}

		if profile.Firmware.From == "" {
			t.Errorf("the profile for %s has no lowest firmware", profile.Model)
		}

		for verb := range profile.Capabilities {
			if !baseline.Has(verb) {
				t.Errorf("the profile for %s offers %s, which the baseline does not hold", profile.Model, verb)
			}
		}
	}
}

// refuseANamedSearch answers a discovery request the way PreFormServer 3.66
// does: 400 for one that names a printer, seen on 2026-12-19, and an empty
// list for a search of the whole network.
func refuseANamedSearch(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["printer"] != nil {
		w.WriteHeader(http.StatusBadRequest)

		return
	}

	_, _ = w.Write([]byte(`{"count":0,"devices":[]}`))
}
