package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prusa3d/fractal-link/bridge"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi/connectorapitest"
	"github.com/prusa3d/prusa-connect/sdk/driverwire"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// The nodes of these tests: this server, a server below it, a printer of that
// server, and a printer of this server.
const (
	hereNode       = "hq"
	belowPrinter   = "hq/brno/01K3Q7X8N4B2VJ5R0YH6M9CDEF"
	ownPrinterID   = "01K3Q7XA26D0WM4T1ZJ8P5GHIJ"
	ownPrinterNode = "hq/" + ownPrinterID
)

// downCalls records what the source sends down the tree and answers every
// call as run.
type downCalls struct {
	mu      sync.Mutex
	calls   []fractalnode.CallRequest
	desires []fractalnode.DesireRequest
	// answers are the results of calls by method. A method with none is
	// answered with null.
	answers map[fractal.MethodName]json.RawMessage
	// errors are the errors of calls by method.
	errors map[fractal.MethodName]*fractal.Error
}

func (d *downCalls) Call(_ context.Context, req fractalnode.CallRequest) (fractal.RES, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.calls = append(d.calls, req)

	if refusal, ok := d.errors[req.Method]; ok {
		return fractal.RES{Error: refusal}, nil
	}

	if answer, ok := d.answers[req.Method]; ok {
		return fractal.RES{Result: answer}, nil
	}

	return fractal.RES{Result: json.RawMessage(`null`)}, nil
}

func (d *downCalls) Desire(_ context.Context, req fractalnode.DesireRequest) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.desires = append(d.desires, req)

	return nil
}

// hostCalls records the announcements and withdrawals the source makes.
type hostCalls struct {
	mu   sync.Mutex
	seen []string
}

func (h *hostCalls) Call(_ context.Context, method wirerpc.Method, params any) (json.RawMessage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	switch held := params.(type) {
	case driverwire.AnnounceParams:
		h.seen = append(h.seen, string(method)+" "+held.Key+" "+held.Here)
	case driverwire.WithdrawParams:
		h.seen = append(h.seen, string(method)+" "+held.Key+" "+string(held.Reason))
	}

	return json.RawMessage(`{}`), nil
}

func (h *hostCalls) calls() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return slices.Clone(h.seen)
}

// printerBelow writes the interfaces of one printer node into the shadow.
func printerBelow(t *testing.T, store *shadow.Store, path string) {
	t.Helper()

	report(t, store, path, "Device1", "1",
		`{"vendor":"Prusa Research","type":"printer","model":"MK4","serialNumber":"SN0001","uuid":null}`)
	report(t, store, path, "UpgradableDevice1", "1", `{"firmwareVersion":"6.1.3"}`)
	report(t, store, path, "Printer1", "1", `{"state":"PRINTING","speed":100}`)
	report(t, store, path, "PrintJob1", "1",
		`{"currentJobID":417,"progress":37,"timePrinting":1800,"timeRemaining":2400}`)
	report(t, store, path, "DeviceName1", "1", `{"name":"Workshop MK4"}`)
	report(t, store, path, "RemoteControl1", "1", `{"allowed":true}`)
}

// newTestSource returns a source over a shadow with one printer below, with
// its node set as running.
func newTestSource(t *testing.T) (*source, *shadow.Store, *downCalls, *hostCalls) {
	t.Helper()

	reverse, err := mappingReverse()
	if err != nil {
		t.Fatalf("read the mapping table the other way: %v", err)
	}

	store := newShadow(t)
	printerBelow(t, store, belowPrinter)

	down, host := &downCalls{}, &hostCalls{}
	made := newSource(host, reverse, slog.New(slog.DiscardHandler))
	made.live = &sourceLive{
		store: store, down: down, here: func() fractal.NodePath { return hereNode },
		own: func(id string) bool { return id == ownPrinterID },
	}

	return made, store, down, host
}

// mappingReverse reads the mapping table the module ships the other way.
func mappingReverse() (*bridge.Reverse, error) {
	made, err := newPrintersBelow(&hostCalls{}, slog.New(slog.DiscardHandler))
	if err != nil {
		return nil, err
	}

	return made.reverse, nil
}

// TestThePrintersBelowPassTheDriverContract: the source is a driver like any
// other, and a printer node below is a session that passes the suite every
// driver passes.
func TestThePrintersBelowPassTheDriverContract(t *testing.T) {
	t.Parallel()

	connectorapitest.RunDriverContract(t, func(t *testing.T) connectorapitest.Subject {
		made, _, _, _ := newTestSource(t)

		return connectorapitest.Subject{
			Driver:      made,
			Endpoint:    connectorapi.Endpoint{Address: belowPrinter},
			Connectable: true,
			SafeVerb:    "core.command.beep",
		}
	})
}

// drain reads every patch the session has sent so far, by path.
func drain(session connectorapi.Session) map[string]string {
	out := make(map[string]string)

	for {
		select {
		case patch, open := <-session.State():
			if !open {
				return out
			}

			out[patch.Path] = string(patch.Value)
		case <-time.After(50 * time.Millisecond):
			return out
		}
	}
}

// TestAPrinterBelowReportsItsStateAndItsLink: a session sends the state of
// the printer node read back through the mapping table, and the link to it.
// A stale node reports not connected and keeps its session.
func TestAPrinterBelowReportsItsStateAndItsLink(t *testing.T) {
	t.Parallel()

	made, store, _, _ := newTestSource(t)

	session, err := made.Connect(t.Context(), connectorapi.Endpoint{Address: belowPrinter}, made.Baseline())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	got := drain(session)
	for path, want := range map[string]string{
		"/state": `"PRINTING"`, "/speed": `100`, "/job/id": `417`, "/name": `"Workshop MK4"`,
		remoteConnectedPath: `true`, remoteControlPath: `true`, remoteLastSeenPath: `1`,
	} {
		if got[path] != want {
			t.Errorf("%s is %s, want %s", path, got[path], want)
		}
	}

	if identity := session.Identity(); identity.Model != "MK4" || identity.Serial != "SN0001" ||
		identity.Firmware != connectorapi.NewFirmwareLabel("6.1.3") || identity.UnitUID != belowPrinter {
		t.Errorf("the identity is %+v", identity)
	}

	for _, key := range store.MarkStale(fractal.NodePath(belowPrinter)) {
		made.session(belowPrinter).changed(key)
	}

	if stale := drain(session); stale[remoteConnectedPath] != `false` {
		t.Errorf("a stale node reports %s at %s, want false", stale[remoteConnectedPath], remoteConnectedPath)
	}
}

// TestACommandToAPrinterBelowGoesDownTheTree: a method verb becomes a call on
// the printer node, a property verb a change, and a rename a change of
// DeviceName1.name.
func TestACommandToAPrinterBelowGoesDownTheTree(t *testing.T) {
	t.Parallel()

	made, _, down, _ := newTestSource(t)

	session, err := made.Connect(t.Context(), connectorapi.Endpoint{Address: belowPrinter}, made.Baseline())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	if result, doErr := session.Do(t.Context(), connectorapi.Command{Verb: "core.command.pause_print"}); doErr != nil ||
		!result.OK {
		t.Fatalf("pause: %+v, %v", result, doErr)
	}

	speed := connectorapi.Command{Verb: "core.command.set_speed", Args: map[string]string{"speed": "120"}}
	if result, doErr := session.Do(t.Context(), speed); doErr != nil || !result.OK {
		t.Fatalf("speed: %+v, %v", result, doErr)
	}

	renamer, ok := connectorapi.Renames(session)
	if !ok {
		t.Fatal("the session takes no rename")
	}

	if renameErr := renamer.Rename(t.Context(), "Lab MK4"); renameErr != nil {
		t.Fatalf("rename: %v", renameErr)
	}

	if len(down.calls) != 1 || down.calls[0].Method != "PauseJob" || down.calls[0].Target != belowPrinter {
		t.Errorf("the calls down are %+v", down.calls)
	}

	want := []string{"Printer1 speed 120", `DeviceName1 name "Lab MK4"`}

	var got []string
	for _, one := range down.desires {
		for name, value := range one.Props {
			got = append(got, string(one.Interface)+" "+string(name)+" "+string(value))
		}
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("the changes down are %v, want %v", got, want)
	}
}

// TestThePrintersBelowAreAnnouncedAndWithdrawn: the source announces a
// printer below once and not a printer of this server, withdraws it as lost
// when the link to its child ends, announces it again when it reports, and
// withdraws it as gone when the node leaves the shadow.
func TestThePrintersBelowAreAnnouncedAndWithdrawn(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		made, store, _, host := newTestSource(t)
		printerBelow(t, store, ownPrinterNode)

		ctx, cancel := context.WithCancel(t.Context())
		ran := make(chan error, 1)

		go func() { ran <- made.run(ctx, made.live) }()

		announce := "device.announce " + belowPrinter + " " + hereNode
		lost := "device.withdraw " + belowPrinter + " lost"
		want := []string{announce}

		check := func(step string) {
			t.Helper()
			synctest.Wait()

			if got := host.calls(); !reflect.DeepEqual(got, want) {
				t.Fatalf("after %s the host saw %v, want %v", step, got, want)
			}
		}

		check("the start")

		made.childLost(ctx, hereNode, "brno")
		want = append(want, lost)
		check("the link to brno ended")

		report(t, store, belowPrinter, "Printer1", "1", `{"state":"READY","speed":100}`)
		want = append(want, announce)
		check("the printer reported again")

		store.RemoveNode(fractal.NodePath(belowPrinter))
		want = append(want, "device.withdraw "+belowPrinter+" gone")
		check("the node left the shadow")

		cancel()

		if err := <-ran; err != nil {
			t.Fatalf("run: %v", err)
		}
	})
}

// TestTheFilesOfAPrinterBelowAreListed: a printer node with ContentStore1
// offers the verbs the host checks before a listing, lists the store as a
// read-only storage, and prints a file already there through PrintFile with
// the path on the printer.
func TestTheFilesOfAPrinterBelowAreListed(t *testing.T) {
	t.Parallel()

	made, store, down, _ := newTestSource(t)

	session, err := made.Connect(t.Context(), connectorapi.Endpoint{Address: belowPrinter}, made.Baseline())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	caps, _ := session.Capabilities()
	if caps.Has(connectorapi.VerbSendInfo) || caps.Has(connectorapi.VerbSendFileInfo) {
		t.Fatalf("a printer with no content store offers the file verbs: %v", caps)
	}

	listing, err := fractalfiles.Listing{Entries: []fractalfiles.Entry{{
		Name: "box.bgcode", Kind: fractalfiles.KindFile, Size: 2048, Hash: fractalfiles.Sum([]byte("box")),
	}}}.Encode()
	if err != nil {
		t.Fatalf("encode the listing: %v", err)
	}

	root := fractalfiles.Sum(listing)
	report(t, store, belowPrinter, "ContentStore1", "usb", `{"rootHash":"`+root.Text()+
		`","mediaPresent":true,"removable":true,"capacity":null,"free":1000}`)
	made.session(belowPrinter).changed(shadow.Key{
		Node: belowPrinter, Interface: fractalfiles.InterfaceName, Instance: "usb",
	})

	caps, _ = session.Capabilities()
	if !caps.Has(connectorapi.VerbSendInfo) || !caps.Has(connectorapi.VerbSendFileInfo) {
		t.Fatalf("a printer with a content store does not offer the file verbs: %v", caps)
	}

	files, ok := session.(connectorapi.Filesystem)
	if !ok {
		t.Fatal("the session has no file half")
	}

	storages, err := files.Storages(t.Context())
	if err != nil || len(storages) != 1 || storages[0].Name != "usb" || !storages[0].ReadOnly ||
		storages[0].FreeSpace != 1000 {
		t.Fatalf("the storages are %+v, %v", storages, err)
	}

	down.answers = map[fractal.MethodName]json.RawMessage{
		"List": json.RawMessage(strconv.Quote(base64.RawURLEncoding.EncodeToString(listing))),
	}

	got, err := files.List(t.Context(), "usb")
	if err != nil || len(got.Entries) != 1 || got.Entries[0].Path != "usb/box.bgcode" || got.Entries[0].Size != 2048 {
		t.Fatalf("the listing of usb is %+v, %v", got, err)
	}

	start := connectorapi.Command{Verb: "core.command.start_print", Args: map[string]string{"path": "usb/box.bgcode"}}
	if result, doErr := session.Do(t.Context(), start); doErr != nil || !result.OK {
		t.Fatalf("print: %+v, %v", result, doErr)
	}

	last := down.calls[len(down.calls)-1]
	if last.Method != "PrintFile" || len(last.Params) != 1 || string(last.Params[0]) != `"file:///usb/box.bgcode"` {
		t.Errorf("the print went down as %+v", last)
	}
}

// TestTheHistoryOfAPrinterBelowIsReadPageByPage: History calls
// PrintHistory1.List on the printer node and reads the page it returns. A
// node with no history answers an empty page.
func TestTheHistoryOfAPrinterBelowIsReadPageByPage(t *testing.T) {
	t.Parallel()

	made, _, down, _ := newTestSource(t)

	session, err := made.Connect(t.Context(), connectorapi.Endpoint{Address: belowPrinter}, made.Baseline())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	source, ok := connectorapi.Histories(session)
	if !ok {
		t.Fatal("the session has no history")
	}

	text := `{"jobs":[{"id":"box","jobNumber":"417","path":"/usb/box.bgcode","displayName":null,"size":2048,` +
		`"state":"FINISHED","progress":100,"started":1766130000000,"ended":1766133600000,"outcome":"FINISHED"}],` +
		`"next":"cursor"}`
	down.answers = map[fractal.MethodName]json.RawMessage{"List": json.RawMessage(strconv.Quote(text))}

	page, err := source.History(t.Context(), "after-this")
	if err != nil {
		t.Fatalf("history: %v", err)
	}

	want := connectorapi.HistoryPage{
		Jobs: []connectorapi.EndedJob{{
			ID: "box", DeviceJobID: "417", Path: "/usb/box.bgcode", Size: 2048, State: "FINISHED", Progress: 100,
			Started: time.UnixMilli(1_766_130_000_000).UTC(), Ended: time.UnixMilli(1_766_133_600_000).UTC(),
			Outcome: "finished",
		}},
		Next: "cursor",
	}
	if !reflect.DeepEqual(page, want) {
		t.Errorf("the page is %+v, want %+v", page, want)
	}

	last := down.calls[len(down.calls)-1]
	if last.Interface != "PrintHistory1" || last.Method != "List" || len(last.Params) != 1 ||
		string(last.Params[0]) != `"after-this"` {
		t.Errorf("the history was asked as %+v", last)
	}

	down.answers = nil
	down.errors = map[fractal.MethodName]*fractal.Error{"List": {Code: fractal.CodeObjectNotFound}}

	if page, err = source.History(t.Context(), ""); err != nil || len(page.Jobs) != 0 || page.Next != "" {
		t.Errorf("a node with no history answered %+v, %v", page, err)
	}
}

// TestAChangedStoreBelowRescansTheListedFolders: when the root hash of a
// content store of a printer below moves, the session sends a rescan of each
// folder of that store the host listed, and of no other folder.
func TestAChangedStoreBelowRescansTheListedFolders(t *testing.T) {
	t.Parallel()

	made, store, down, _ := newTestSource(t)

	listing, err := fractalfiles.Listing{Entries: []fractalfiles.Entry{{
		Name: "box.bgcode", Kind: fractalfiles.KindFile, Size: 2048, Hash: fractalfiles.Sum([]byte("box")),
	}}}.Encode()
	if err != nil {
		t.Fatalf("encode the listing: %v", err)
	}

	key := shadow.Key{Node: belowPrinter, Interface: fractalfiles.InterfaceName, Instance: "usb"}
	reportRoot := func(root fractalfiles.Identity) {
		report(t, store, belowPrinter, "ContentStore1", "usb", `{"rootHash":"`+root.Text()+
			`","mediaPresent":true,"removable":true,"capacity":null,"free":null}`)
	}

	reportRoot(fractalfiles.Sum(listing))

	session, err := made.Connect(t.Context(), connectorapi.Endpoint{Address: belowPrinter}, made.Baseline())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	down.answers = map[fractal.MethodName]json.RawMessage{
		"List": json.RawMessage(strconv.Quote(base64.RawURLEncoding.EncodeToString(listing))),
	}

	files, _ := session.(connectorapi.Filesystem)
	if _, err = files.List(t.Context(), "usb"); err != nil {
		t.Fatalf("list usb: %v", err)
	}

	// A folder the store does not hold is read again too, so the host does
	// not keep the failure.
	if _, err = files.List(t.Context(), "usb/later"); err == nil {
		t.Fatal("a folder the store does not hold was listed")
	}

	watch, ok := session.(interface {
		FilesChanged() <-chan connectorapi.FileChange
	})
	if !ok {
		t.Fatal("the session has no FilesChanged")
	}

	// A report that leaves the root hash as it was rescans nothing.
	made.session(belowPrinter).changed(key)

	reportRoot(fractalfiles.Sum([]byte("another listing")))
	made.session(belowPrinter).changed(key)

	rescanned := map[string]bool{}

	for range 2 {
		select {
		case change := <-watch.FilesChanged():
			rescanned[change.File.Path] = change.File.Folder && change.Rescan
		default:
			t.Fatalf("a moved root hash sent only %v", rescanned)
		}
	}

	if !rescanned["usb"] || !rescanned["usb/later"] {
		t.Errorf("the rescans are %v, want usb and usb/later", rescanned)
	}

	select {
	case change := <-watch.FilesChanged():
		t.Errorf("the session sent another change %+v", change)
	default:
	}
}
