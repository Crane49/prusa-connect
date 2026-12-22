package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/fractal-link/bridge"
	"github.com/prusa3d/fractal-link/internal/testport"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
)

// This file runs two servers of this module in one process. The node "workshop"
// joins the node "hq" over the real transport, and the node of the printer of
// workshop joins workshop, each with its own embedded NATS server. The test
// checks that hq reads the interfaces of that printer under its own node, and
// that a method hq calls on that node becomes a command for the printer.

// machine is the identifier of the printer in these tests.
const machine = "01K3Q7X8N4B2VJ5R0YH6M9CDEF"

// crossWait is the longest a test waits for the join or for a message, and
// crossPoll is how often it checks.
const (
	crossWait = 60 * time.Second
	crossPoll = 25 * time.Millisecond
)

// oneMachine is a host with one printer. It records every command it receives.
type oneMachine struct {
	mu       sync.Mutex
	device   deviceapi.Device
	commands []deviceapi.CommandParams
}

func newMachine() *oneMachine {
	return &oneMachine{device: deviceapi.Device{
		Kind: "printer", ID: machine, Vendor: "Prusa Research", Model: "MK4",
		Firmware: "6.1.3", Serial: "SN0001", Driver: "xbuddy", Connected: true,
		State: map[string]json.RawMessage{
			"/state":               json.RawMessage(`"PRINTING"`),
			"/speed":               json.RawMessage(`100`),
			"/tools/0/nozzle_temp": json.RawMessage(`214.8`),
		},
	}}
}

func (m *oneMachine) List(context.Context, deviceapi.ListParams) (deviceapi.Page, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return deviceapi.Page{Items: []deviceapi.Device{m.device}, Total: 1, Limit: 1}, nil
}

func (m *oneMachine) Get(_ context.Context, params deviceapi.GetParams) (deviceapi.Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if params.ID != m.device.ID {
		return deviceapi.Device{}, deviceapi.ErrNoDevice
	}

	return m.device, nil
}

func (m *oneMachine) Command(
	_ context.Context, params deviceapi.CommandParams,
) (deviceapi.Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.commands = append(m.commands, params)

	return deviceapi.Result{OK: true}, nil
}

func (m *oneMachine) Print(context.Context, deviceapi.PrintParams) (deviceapi.Started, error) {
	return deviceapi.Started{}, deviceapi.ErrNoDevice
}

func (m *oneMachine) sent() []deviceapi.CommandParams {
	m.mu.Lock()
	defer m.mu.Unlock()

	return append([]deviceapi.CommandParams(nil), m.commands...)
}

// noMachines is a host with no printer, for the node at the top of the tree.
type noMachines struct{}

func (noMachines) List(context.Context, deviceapi.ListParams) (deviceapi.Page, error) {
	return deviceapi.Page{}, nil
}

func (noMachines) Get(context.Context, deviceapi.GetParams) (deviceapi.Device, error) {
	return deviceapi.Device{}, deviceapi.ErrNoDevice
}

func (noMachines) Command(context.Context, deviceapi.CommandParams) (deviceapi.Result, error) {
	return deviceapi.Result{}, deviceapi.ErrNoDevice
}

func (noMachines) Print(context.Context, deviceapi.PrintParams) (deviceapi.Started, error) {
	return deviceapi.Started{}, deviceapi.ErrNoDevice
}

// started builds one node from the settings in record and runs its goroutines
// until ctx ends.
func started(
	ctx context.Context, t *testing.T, record string, fleet bridge.Fleet,
) *parts {
	t.Helper()

	cfg, err := ParseConfig([]byte(record))
	if err != nil {
		t.Fatalf("read the settings: %v", err)
	}

	state := newLink()
	host := session{fleet: fleet}

	built, err := build(ctx, cfg, state, &tree{}, host, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("build the node: %v", err)
	}

	var group sync.WaitGroup

	failed := make(chan error, runners)

	built.start(ctx, &group, failed)

	t.Cleanup(func() {
		group.Wait()
		built.printers.Close()
		_ = built.node.Close()
		_ = built.binding.Close()
	})

	// The nodes of the printers of a server join it once it listens.
	listening(t, built.binding)

	return built
}

// listening waits until the node of a server listens for the nodes of its
// printers. A node that joins nobody listens soon after it starts.
func listening(t *testing.T, binding interface{ JoinAddress() string }) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for binding.JoinAddress() == "" {
		if time.Now().After(deadline) {
			t.Fatal("the node of the server does not listen")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// settingsAbove returns the settings of the node at the top, "hq". It joins no
// server, accepts servers under it, and keeps a shadow of every interface they
// report.
func settingsAbove(t *testing.T, dir string, client, leaf int) string {
	t.Helper()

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
			"leaf_listen": "127.0.0.1:%d"
		},
		"shadow": {"patterns": ["*"]},
		"flush_interval": "50ms"
	}`, dir, leaf, client, leaf)
}

// settingsBelow returns the settings of the node "workshop", which joins hq and
// has the printer.
func settingsBelow(t *testing.T, dir string, client, leaf, above int) string {
	t.Helper()

	return fmt.Sprintf(`{
		"node_id": "workshop",
		"data_dir": %q,
		"command_principal": "node",
		"dedup_window": "1m",
		"heartbeat_interval": "100ms",
		"max_heartbeat_interval": "200ms",
		"poll_interval": "50ms",
		"join": {"address": "127.0.0.1:%d"},
		"accept": {
			"advertise": "nats://127.0.0.1:%d",
			"client_listen": "127.0.0.1:%d",
			"leaf_listen": "127.0.0.1:%d"
		},
		"flush_interval": "50ms"
	}`, dir, above, leaf, client, leaf)
}

// TestTwoServersOneUnderTheOther: over the real transport, the shadow of hq
// receives the state of the printer of workshop. A PauseJob call from hq
// becomes one pause_print command for that printer, with the principal
// "node:hq".
func TestTwoServersOneUnderTheOther(t *testing.T) {
	if testing.Short() {
		t.Skip("this test starts two NATS servers and joins one to the other")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	aboveClient, aboveLeaf := testport.Free(t), testport.Free(t)
	belowClient, belowLeaf := testport.Free(t), testport.Free(t)

	above := started(ctx, t, settingsAbove(t, t.TempDir(), aboveClient, aboveLeaf), noMachines{})

	machines := newMachine()
	below := started(ctx, t,
		settingsBelow(t, t.TempDir(), belowClient, belowLeaf, aboveClient), machines)

	joined(t, below)

	key := shadow.Key{
		Node:      "hq/workshop/" + machine,
		Interface: "Printer1",
		Instance:  "1",
	}

	printing := awaitShadow(t, above, key)
	if string(printing.Props["state"]) != `"PRINTING"` {
		t.Fatalf("the state in the shadow of hq is %s, want \"PRINTING\"", printing.Props["state"])
	}

	answer, err := above.node.Call(ctx, fractalnode.CallRequest{
		Target:    "hq/workshop/" + machine,
		Interface: "Printer1",
		Instance:  "1",
		Method:    "PauseJob",
		Expires:   fractal.TimestampOf(time.Now().Add(crossWait)),
	})
	if err != nil {
		t.Fatalf("the PauseJob call got no result: %v", err)
	}

	if answer.Error != nil {
		t.Fatalf("the PauseJob call returned the error %s", answer.Error)
	}

	sent := machines.sent()
	if len(sent) != 1 || sent[0].Verb != "core.command.pause_print" {
		t.Fatalf("the printer received %v, want one core.command.pause_print", sent)
	}

	if sent[0].Principal != "node:hq" {
		t.Fatalf("the principal of the command is %q, want node:hq", sent[0].Principal)
	}
}

// joined waits until the node below has the Node Path "hq/workshop".
func joined(t *testing.T, below *parts) {
	t.Helper()

	deadline := time.Now().Add(crossWait)
	for time.Now().Before(deadline) {
		if below.binding.Path() == "hq/workshop" {
			return
		}

		time.Sleep(crossPoll)
	}

	t.Fatalf("the node below never joined, and its status is %+v", below.binding.Status())
}

// awaitShadow waits until the shadow of the node above has the interface key
// with the status OK, and returns it.
func awaitShadow(t *testing.T, above *parts, key shadow.Key) bridge.ShadowInterface {
	t.Helper()

	deadline := time.Now().Add(crossWait)
	for time.Now().Before(deadline) {
		for _, held := range above.shadow.Subtree("hq") {
			if held.Node == key.Node && held.Interface == key.Interface &&
				held.Instance == key.Instance && held.Status == shadow.StatusOK.String() {
				return held
			}
		}

		time.Sleep(crossPoll)
	}

	t.Fatalf("the shadow of the node above never had %s with the status OK", key)

	return bridge.ShadowInterface{}
}

// machineWithFiles is a host with one printer that is ready and holds one USB
// drive, and answers device.files from what it holds.
type machineWithFiles struct {
	*oneMachine
}

func (m machineWithFiles) Files(_ context.Context, params deviceapi.FilesParams) (deviceapi.Listing, error) {
	free := int64(1000)
	held := map[string][]deviceapi.File{
		"usb": {{Path: "usb/models", Name: "MODELS", Folder: true}},
		"usb/models": {
			{Path: "usb/models/box.bgcode", Name: "BOX~1.BGC", Size: 2048, Modified: 1766200000},
		},
	}

	if params.Path == "" {
		return deviceapi.Listing{
			Storages: []deviceapi.Storage{{Mountpoint: "/usb", Name: "usb", Type: "USB", FreeSpace: &free}},
			Total:    1,
		}, nil
	}

	items, ok := held[params.Path]
	if !ok {
		return deviceapi.Listing{}, deviceapi.ErrInvalidQuery
	}

	entry := deviceapi.File{Path: params.Path, Folder: true}

	return deviceapi.Listing{Entry: &entry, Items: items, Total: len(items)}, nil
}

// TestTheFilesOfAPrinterReachTheServerAbove: workshop publishes the USB drive
// of its printer as PrinterStorage1 on the node of the printer, and no
// ContentStore1, which hq would list as a shared folder. The session of
// that printer on hq lists the drive and its folders from it, and a print of
// a file there reaches the printer as start_print with the path on the
// printer.
func TestTheFilesOfAPrinterReachTheServerAbove(t *testing.T) {
	if testing.Short() {
		t.Skip("this test starts two NATS servers and joins one to the other")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	aboveClient, aboveLeaf := testport.Free(t), testport.Free(t)
	belowClient, belowLeaf := testport.Free(t), testport.Free(t)

	above := started(ctx, t, settingsAbove(t, t.TempDir(), aboveClient, aboveLeaf), noMachines{})

	machines := newMachine()
	machines.device.State["/state"] = json.RawMessage(`"READY"`)
	below := started(ctx, t,
		settingsBelow(t, t.TempDir(), belowClient, belowLeaf, aboveClient), machineWithFiles{machines})

	joined(t, below)

	printerPath := "hq/workshop/" + machine
	key := shadow.Key{Node: fractal.NodePath(printerPath), Interface: bridge.StorageInterface, Instance: "usb"}
	awaitShadow(t, above, key)

	for _, held := range above.shadow.Subtree(fractal.NodePath(printerPath)) {
		if held.Interface == fractalfiles.InterfaceName {
			t.Errorf("hq holds %s %s of the printer, which it lists as a shared folder", held.Interface, held.Instance)
		}
	}

	reverse, err := mappingReverse()
	if err != nil {
		t.Fatalf("read the mapping table the other way: %v", err)
	}

	made := newSource(&hostCalls{}, reverse, slog.New(slog.DiscardHandler))
	made.live = &sourceLive{
		store: above.node.Shadow(), down: above.node, here: above.binding.Path,
	}

	session, err := made.Connect(ctx, connectorapi.Endpoint{Address: printerPath}, made.Baseline())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	made.session(printerPath).changed(key)

	caps, _ := session.Capabilities()
	if !caps.Has(connectorapi.VerbSendInfo) || !caps.Has(connectorapi.VerbSendFileInfo) {
		t.Fatalf("the printer does not offer the file verbs: %v", caps)
	}

	files, ok := session.(connectorapi.Filesystem)
	if !ok {
		t.Fatal("the session has no file half")
	}

	storages, err := files.Storages(ctx)
	if err != nil || len(storages) != 1 || storages[0].Name != "usb" || storages[0].FreeSpace != 1000 {
		t.Fatalf("the storages are %+v, %v", storages, err)
	}

	listed, err := files.List(ctx, "usb/models")
	if err != nil || len(listed.Entries) != 1 || listed.Entries[0].Path != "usb/models/box.bgcode" ||
		listed.Entries[0].Size != 2048 {
		t.Fatalf("the listing of usb/models is %+v, %v", listed, err)
	}

	start := connectorapi.Command{
		Verb: "core.command.start_print", Args: map[string]string{"path": listed.Entries[0].Path},
	}
	result, err := session.Do(ctx, start)
	if err != nil || !result.OK {
		t.Fatalf("print: %+v, %v", result, err)
	}

	sent := machines.sent()
	if len(sent) != 1 || sent[0].Verb != "core.command.start_print" || sent[0].Args["path"] != "usb/models/box.bgcode" {
		t.Errorf("the printer received %+v, want start_print of usb/models/box.bgcode", sent)
	}
}
