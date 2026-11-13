package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/prusa3d/fractal-link/bridge"
	"github.com/prusa3d/fractal-link/internal/testport"
	"github.com/prusa3d/fractal-link/natsbind"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
)

// printer is the identifier of the printer in these tests, in the form the
// host gives one.
const printer = "5f0c7a2e-6b1d-4c3a-9e8f-2a4b6c8d0e1f"

// ready is an owner whose full state is one property, so a test reads in the
// shadow above what the node of a printer reported.
type ready struct{ quiet }

func (ready) Snapshot(context.Context) (fractal.Props, fractal.Timestamp, error) {
	return fractal.Props{"state": json.RawMessage(`"READY"`)}, 0, nil
}

// TestAPrinterNodeJoinsTheServer: the node of a printer joins the node of its
// server over the real transport, takes the Node Path below it, and its state
// reaches the shadow of the server under that path.
func TestAPrinterNodeJoinsTheServer(t *testing.T) {
	if testing.Short() {
		t.Skip("this test starts two NATS servers and joins one to the other")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	record := settingsAbove(t, t.TempDir(), testport.Free(t), testport.Free(t))
	hq := started(ctx, t, record, noMachines{})

	cfg, err := ParseConfig([]byte(record))
	if err != nil {
		t.Fatalf("read the settings: %v", err)
	}

	nodes := newPrinterNodes(ctx, cfg, hq.binding, slog.New(slog.DiscardHandler))
	t.Cleanup(nodes.Close)

	node, err := nodes.Node(ctx, printer)
	if err != nil {
		t.Fatalf("start the node of the printer: %v", err)
	}

	if _, err = node.Register(fractalnode.Instance{
		Owner: ready{}, Name: "Printer1", Instance: "1",
	}); err != nil {
		t.Fatalf("register the printer on its node: %v", err)
	}

	key := shadow.Key{Node: "hq/" + printer, Interface: "Printer1", Instance: "1"}

	got := awaitShadow(t, hq, key).Props
	if want := (map[string]json.RawMessage{"state": json.RawMessage(`"READY"`)}); !reflect.DeepEqual(got, want) {
		t.Fatalf("the shadow of hq has %v for the printer, want %v", got, want)
	}
}

// awaitStatus waits until the shadow of the node above has key with the
// status want.
func awaitStatus(t *testing.T, above *parts, key shadow.Key, want shadow.Status) {
	t.Helper()

	deadline := time.Now().Add(crossWait)
	for time.Now().Before(deadline) {
		for _, held := range above.shadow.Subtree("hq") {
			if held.Node == key.Node && held.Interface == key.Interface &&
				held.Instance == key.Instance && held.Status == want.String() {
				return
			}
		}

		time.Sleep(crossPoll)
	}

	t.Fatalf("the shadow of the node above never had %s with the status %s", key, want)
}

// TestAPrinterThatIsAwayIsStale: when the node of a printer stops, the server
// marks the printer stale. When the node starts again it keeps its Node ID,
// and the printer is current again.
func TestAPrinterThatIsAwayIsStale(t *testing.T) {
	if testing.Short() {
		t.Skip("this test starts two NATS servers and joins one to the other")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	record := settingsAbove(t, t.TempDir(), testport.Free(t), testport.Free(t))
	hq := started(ctx, t, record, noMachines{})

	cfg, err := ParseConfig([]byte(record))
	if err != nil {
		t.Fatalf("read the settings: %v", err)
	}

	nodes := newPrinterNodes(ctx, cfg, hq.binding, slog.New(slog.DiscardHandler))
	t.Cleanup(nodes.Close)

	key := shadow.Key{Node: "hq/" + printer, Interface: "Printer1", Instance: "1"}

	for _, round := range []string{"the first start", "the return"} {
		node, startErr := nodes.Node(ctx, printer)
		if startErr != nil {
			t.Fatalf("%s: start the node of the printer: %v", round, startErr)
		}

		if _, startErr = node.Register(fractalnode.Instance{
			Owner: ready{}, Name: "Printer1", Instance: "1",
		}); startErr != nil {
			t.Fatalf("%s: register the printer on its node: %v", round, startErr)
		}

		awaitStatus(t, hq, key, shadow.StatusOK)

		nodes.Leave(printer)

		awaitStatus(t, hq, key, shadow.StatusStale)
	}
}

// TestAServerWithNoAcceptBlockTakesItsPrinters: a server whose settings let no
// other server join it still takes the nodes of its own printers. It listens
// for them on the loopback address, on ports the system chooses.
func TestAServerWithNoAcceptBlockTakesItsPrinters(t *testing.T) {
	if testing.Short() {
		t.Skip("this test starts two NATS servers and joins one to the other")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	record := fmt.Sprintf(`{
		"node_id": "hq",
		"data_dir": %q,
		"dedup_window": "1m",
		"heartbeat_interval": "100ms",
		"max_heartbeat_interval": "200ms",
		"poll_interval": "50ms",
		"shadow": {"patterns": ["*"]}
	}`, t.TempDir())
	hq := started(ctx, t, record, noMachines{})

	cfg, err := ParseConfig([]byte(record))
	if err != nil {
		t.Fatalf("read the settings: %v", err)
	}

	nodes := newPrinterNodes(ctx, cfg, hq.binding, slog.New(slog.DiscardHandler))
	t.Cleanup(nodes.Close)

	deadline := time.Now().Add(crossWait)

	var node bridge.Registrar
	for node == nil {
		// The server has no address for its printers before it listens.
		if node, err = nodes.Node(ctx, printer); err != nil && time.Now().After(deadline) {
			t.Fatalf("start the node of the printer: %v", err)
		}

		time.Sleep(crossPoll)
	}

	if _, err = node.Register(fractalnode.Instance{
		Owner: ready{}, Name: "Printer1", Instance: "1",
	}); err != nil {
		t.Fatalf("register the printer on its node: %v", err)
	}

	awaitStatus(t, hq, shadow.Key{Node: "hq/" + printer, Interface: "Printer1", Instance: "1"}, shadow.StatusOK)
}

// TestAServerCommandsItsOwnPrinter: a server calls a method on the node of its
// own printer over the real transport, as it calls any node below it. The
// node of the printer sees that its own server called, and the command runs
// as this module.
func TestAServerCommandsItsOwnPrinter(t *testing.T) {
	if testing.Short() {
		t.Skip("this test starts two NATS servers and joins one to the other")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	machines := newMachine()
	hq := started(ctx, t, settingsAbove(t, t.TempDir(), testport.Free(t), testport.Free(t)), machines)

	awaitShadow(t, hq, shadow.Key{Node: "hq/" + machine, Interface: "Printer1", Instance: "1"})

	answer, err := hq.node.Call(ctx, fractalnode.CallRequest{
		Target: "hq/" + machine, Interface: "Printer1", Instance: "1", Method: "PauseJob",
		Expires: fractal.TimestampOf(time.Now().Add(crossWait)),
	})
	if err != nil || answer.Error != nil {
		t.Fatalf("the PauseJob call ended with %v and the answer %+v", err, answer.Error)
	}

	type ran struct{ Verb, Principal string }

	var got []ran
	for _, one := range machines.sent() {
		got = append(got, ran{Verb: one.Verb, Principal: one.Principal})
	}

	if want := []ran{{Verb: "core.command.pause_print"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the printer received %+v, want %+v", got, want)
	}
}

// TestAPrinterNodeSendsTheTokenOfItsSettings: under accept.verification jwt
// the node of a printer joins with the token the settings hold for its Node
// ID, and a printer with no token has no node. Under tofu it needs none.
func TestAPrinterNodeSendsTheTokenOfItsSettings(t *testing.T) {
	t.Parallel()

	const other = "0a29c74c-4984-4515-8267-d12b993a5373"

	settings := func(verification string) Config {
		cfg, err := ParseConfig([]byte(`{
			"node_id": "hq", "data_dir": "/d", "dedup_window": "5m",
			"accept": {"advertise": "nats://hq.example:7422", ` + verification + `},
			"printers": {"join_credentials": {"` + printer + `": "a.signed.token"}}
		}`))
		if err != nil {
			t.Fatalf("read the settings: %v", err)
		}

		return cfg
	}

	type joined struct {
		Credential fractal.JoinCredential
		Refused    bool
	}

	jwt := settings(`"verification": "jwt", "jwks_url": "https://keys.example/jwks.json"`)
	tofu := settings(`"verification": "tofu"`)

	got := map[string]joined{}

	for name, tc := range map[string]struct {
		cfg Config
		id  string
	}{
		"jwt, a printer with a token": {jwt, printer},
		"jwt, a printer with none":    {jwt, other},
		"tofu, a printer with none":   {tofu, other},
	} {
		binding, err := tc.cfg.printerBinding(tc.id, "")
		got[name] = joined{Credential: binding.JoinCredential, Refused: errors.Is(err, ErrNoJoinToken)}

		if err != nil && !errors.Is(err, ErrNoJoinToken) {
			t.Fatalf("%s: %v", name, err)
		}
	}

	want := map[string]joined{
		"jwt, a printer with a token": {Credential: "a.signed.token"},
		"jwt, a printer with none":    {Refused: true},
		"tofu, a printer with none":   {},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the nodes of the printers join as %+v, want %+v", got, want)
	}
}

// askingFirst returns the settings of hq with accept.ask_first on, so a node
// it has not seen waits for a person.
func askingFirst(t *testing.T) string {
	t.Helper()

	client, leaf := testport.Free(t), testport.Free(t)

	return fmt.Sprintf(`{
		"node_id": "hq",
		"data_dir": %q,
		"dedup_window": "1m",
		"heartbeat_interval": "100ms",
		"max_heartbeat_interval": "200ms",
		"poll_interval": "50ms",
		"accept": {
			"advertise": "nats://127.0.0.1:%d",
			"client_listen": "127.0.0.1:%d",
			"leaf_listen": "127.0.0.1:%d",
			"ask_first": true
		},
		"shadow": {"patterns": ["*"]},
		"flush_interval": "50ms"
	}`, t.TempDir(), leaf, client, leaf)
}

// TestAServerThatAsksFirstTakesItsOwnPrinters: with accept.ask_first a node
// this server has not seen waits for a person. The node of a printer of this
// server does not wait, because a person admitted that printer to this server
// already.
func TestAServerThatAsksFirstTakesItsOwnPrinters(t *testing.T) {
	if testing.Short() {
		t.Skip("this test starts two NATS servers and joins one to the other")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	hq := started(ctx, t, askingFirst(t), newMachine())

	awaitShadow(t, hq, shadow.Key{Node: "hq/" + machine, Interface: "Printer1", Instance: "1"})
}

// TestAStrangerUnderAPrintersNameStillWaits: the server approves the request
// of its own printer's node, which it knows by its key. Another node that
// asks for the Node ID of a printer first keeps waiting for a person.
func TestAStrangerUnderAPrintersNameStillWaits(t *testing.T) {
	if testing.Short() {
		t.Skip("this test starts two NATS servers and joins one to the other")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	record := askingFirst(t)
	hq := started(ctx, t, record, noMachines{})

	cfg, err := ParseConfig([]byte(record))
	if err != nil {
		t.Fatalf("read the settings: %v", err)
	}

	strangerCfg, err := cfg.printerBinding(printer, "")
	if err != nil {
		t.Fatalf("build the settings of the stranger: %v", err)
	}

	strangerCfg.DataDir = t.TempDir()

	stranger, err := natsbind.New(ctx, strangerCfg, &engine{log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatalf("build the stranger: %v", err)
	}

	t.Cleanup(func() { _ = stranger.Close() })

	go func() { _ = stranger.Run(ctx) }()

	waiting := func() bool {
		for _, one := range hq.binding.Status().Nodes {
			if one.ID == printer && one.Admission == natsbind.AdmissionPending {
				return true
			}
		}

		return false
	}
	awaitTrue(t, "the stranger to wait for a person", waiting)

	nodes := newPrinterNodes(ctx, cfg, hq.binding, slog.New(slog.DiscardHandler))
	t.Cleanup(nodes.Close)

	if _, err = nodes.Node(ctx, printer); err != nil {
		t.Fatalf("start the node of the printer: %v", err)
	}

	// Long enough for the module to approve the request, had it approved one
	// that is not its own.
	time.Sleep(40 * crossPoll)

	if !waiting() || stranger.Path() != "" {
		t.Fatalf("the stranger has the path %q and waits %v, want no path and still waiting",
			stranger.Path(), waiting())
	}
}

// connectedBelow returns the Node Path of the node with this Node ID that is
// connected to server, and nothing when no such node is connected.
func connectedBelow(server *parts, id string) fractal.NodePath {
	for _, node := range server.binding.Status().Nodes {
		if string(node.ID) == id && node.Connected {
			return node.Path
		}
	}

	return ""
}
