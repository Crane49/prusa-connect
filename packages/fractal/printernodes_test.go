package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/prusa3d/fractal-link/bridge"
	"github.com/prusa3d/fractal-link/internal/testport"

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
