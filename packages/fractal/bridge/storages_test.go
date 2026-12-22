package bridge_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/prusa3d/fractal-link/bridge"
	pfiles "github.com/prusa3d/fractal-link/files"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	sdkfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
)

// filesFleet is a fake host that also answers device.files from what it
// holds. A folder not in folders is one the host has not read yet.
type filesFleet struct {
	*fakeFleet

	filesMu  sync.Mutex
	storages []deviceapi.Storage
	folders  map[string][]deviceapi.File
	asked    []deviceapi.FilesParams
}

func (f *filesFleet) Files(_ context.Context, params deviceapi.FilesParams) (deviceapi.Listing, error) {
	f.filesMu.Lock()
	defer f.filesMu.Unlock()

	f.asked = append(f.asked, params)

	if params.Path == "" {
		return deviceapi.Listing{Storages: f.storages, Total: len(f.storages)}, nil
	}

	items, ok := f.folders[params.Path]
	if !ok {
		return deviceapi.Listing{}, nil
	}

	entry := deviceapi.File{Path: params.Path, Folder: true}

	return deviceapi.Listing{Entry: &entry, Items: items, Total: len(items)}, nil
}

// storageFleet returns a host whose printerOne has a USB drive with one file
// and one folder. The printer names each entry by its FAT short name, and the
// host keeps it under its long name, as for a Prusa printer.
func storageFleet() *filesFleet {
	free := int64(1000)

	return &filesFleet{
		fakeFleet: newFleet(printer(printerOne, telemetry())),
		storages:  []deviceapi.Storage{{Mountpoint: "/usb", Name: "usb", Type: "USB", FreeSpace: &free}},
		folders: map[string][]deviceapi.File{
			"usb": {
				{Path: "usb/box.bgcode", Name: "BOX~1.BGC", Size: 2048, Modified: 1766200000},
				{Path: "usb/models", Name: "MODELS", Folder: true},
			},
			"usb/models": {{Path: "usb/models/cup.bgcode", Name: "CUP~1.BGC", Size: 512, Modified: 1766200100}},
		},
	}
}

// scannedBridge builds a bridge on fleet, reads the devices and scans their
// storages once.
func scannedBridge(t *testing.T, fleet *filesFleet) (*bridge.Bridge, *fakeNode) {
	t.Helper()

	node := newNode()

	made, err := bridge.New(bridge.Config{
		Fleet: fleet, Nodes: node, Mapping: mapping(t), Now: fixed(at()),
		Principal: func(fractal.NodePath) string { return "node:hq" },
	})
	if err != nil {
		t.Fatalf("build the bridge: %v", err)
	}

	if err = made.Sync(t.Context()); err != nil {
		t.Fatalf("read the devices: %v", err)
	}

	made.ScanStorages(t.Context())

	return made, node
}

// listOn calls List on the content store of one storage of printerOne.
func listOn(t *testing.T, node *fakeNode, storage fractal.InstanceID, id string) sdkfiles.Listing {
	t.Helper()

	result, err := node.owner(t, bridge.StorageInterface, storage).Invoke(t.Context(), fractalnode.Call{
		Method: "List", Caller: "hq", Params: []json.RawMessage{json.RawMessage(strconv.Quote(id))},
	})
	if err != nil {
		t.Fatalf("List %s: %v", id, err)
	}

	var text string
	if err = json.Unmarshal(result, &text); err != nil {
		t.Fatalf("List returned no text: %s", result)
	}

	data, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		t.Fatalf("List returned no base64url: %v", err)
	}

	listing, err := sdkfiles.DecodeListing(data)
	if err != nil {
		t.Fatalf("List returned no listing: %v", err)
	}

	return listing
}

// lastStoreReport returns the props of the last report of PrinterStorage1 usb
// on printerOne.
func lastStoreReport(t *testing.T, node *fakeNode) fractal.Props {
	t.Helper()

	reports := node.seenOf(bridge.StorageInterface, "usb")
	if len(reports) == 0 {
		t.Fatal("the content store of usb sent no report")
	}

	return reports[len(reports)-1].props
}

// TestTheStorageOfAPrinterIsPublished: each storage of a printer is a
// PrinterStorage1 instance on the node of the printer, named as the storage,
// and never a ContentStore1, which a server above reads as a shared folder.
// List answers every folder under the long names, and each file carries its
// synthetic identity.
// The bridge reads only what the host holds, as the server above, and sends
// no command.
func TestTheStorageOfAPrinterIsPublished(t *testing.T) {
	t.Parallel()

	fleet := storageFleet()
	_, node := scannedBridge(t, fleet)

	if definition := node.definition(t, bridge.StorageInterface, "usb"); definition == nil {
		t.Fatal("no content store is registered for usb")
	}

	node.mu.Lock()
	for _, one := range node.instances {
		if one.Name == sdkfiles.InterfaceName {
			t.Errorf("the printer node has %s %s, which a server above lists as a shared folder",
				one.Name, one.Instance)
		}
	}
	node.mu.Unlock()

	props := lastStoreReport(t, node)
	if string(props["mediaPresent"]) != "true" || string(props["removable"]) != "true" ||
		string(props["free"]) != "1000" || props["capacity"] != nil {
		t.Errorf("the store reported %v", props)
	}

	var root string
	if err := json.Unmarshal(props["rootHash"], &root); err != nil {
		t.Fatalf("the root hash is %s", props["rootHash"])
	}

	listing := listOn(t, node, "usb", root)
	if len(listing.Entries) != 2 || listing.Entries[0].Name != "box.bgcode" || listing.Entries[1].Name != "models" {
		t.Fatalf("the root holds %+v", listing.Entries)
	}

	if listing.Entries[0].Hash != pfiles.FileHash("usb", "box.bgcode", 2048, 1766200000) {
		t.Errorf("the file has the identity %s", listing.Entries[0].Hash.Text())
	}

	inner := listOn(t, node, "usb", listing.Entries[1].Hash.Text())
	if len(inner.Entries) != 1 || inner.Entries[0].Name != "cup.bgcode" {
		t.Errorf("the folder holds %+v", inner.Entries)
	}

	for _, asked := range fleet.asked {
		if asked.Path != "" && !asked.Cached {
			t.Errorf("the bridge asked the printer for %s, want what the host holds", asked.Path)
		}

		if asked.Principal != "node:hq" {
			t.Errorf("the bridge read %q as %q, want the server above", asked.Path, asked.Principal)
		}
	}

	if len(fleet.sent()) != 0 {
		t.Errorf("a scan became the commands %+v", fleet.sent())
	}
}

// TestAStorageIsScannedAgainWhenItsFilesChange: the event of a folder read
// marks the printer, and the next scan reports the new root hash. A scan with
// no change reports nothing, and a storage the printer no longer reports has
// no media.
func TestAStorageIsScannedAgainWhenItsFilesChange(t *testing.T) {
	t.Parallel()

	fleet := storageFleet()
	made, node := scannedBridge(t, fleet)
	before := lastStoreReport(t, node)
	count := len(node.seenOf(bridge.StorageInterface, "usb"))

	made.ScanStorages(t.Context())

	if again := len(node.seenOf(bridge.StorageInterface, "usb")); again != count {
		t.Fatalf("a scan nobody asked for sent %d reports", again-count)
	}

	fleet.filesMu.Lock()
	fleet.folders["usb"][0].Modified++
	fleet.filesMu.Unlock()

	window := busapi.Window{Events: []json.RawMessage{
		envelope(t, "com.prusa.connect.device.files.changed", printerOne,
			`{"device_id":"`+printerOne+`","path":"usb","reading":false,"failed":false}`, at()),
	}}
	if err := made.Window(t.Context(), window); err != nil {
		t.Fatalf("take one window: %v", err)
	}

	made.ScanStorages(t.Context())

	after := lastStoreReport(t, node)
	if string(after["rootHash"]) == string(before["rootHash"]) {
		t.Errorf("the root hash stayed %s after the file changed", after["rootHash"])
	}

	fleet.filesMu.Lock()
	fleet.storages = nil
	fleet.filesMu.Unlock()

	window = busapi.Window{Events: []json.RawMessage{
		envelope(t, "com.prusa.connect.device.storages.changed", printerOne, `{}`, at()),
	}}
	if err := made.Window(t.Context(), window); err != nil {
		t.Fatalf("take one window: %v", err)
	}

	made.ScanStorages(t.Context())

	gone := lastStoreReport(t, node)
	if string(gone["mediaPresent"]) != "false" || string(gone["rootHash"]) != "null" {
		t.Errorf("a storage that went away reported %v", gone)
	}
}

// TestAStorageWithNoInstanceNameIsNotPublished: a storage whose name is no
// instance id gets no content store, and the others still do.
func TestAStorageWithNoInstanceNameIsNotPublished(t *testing.T) {
	t.Parallel()

	fleet := storageFleet()
	fleet.storages = append(fleet.storages, deviceapi.Storage{Mountpoint: "/bad name", Name: "bad name"})

	_, node := scannedBridge(t, fleet)

	node.mu.Lock()
	defer node.mu.Unlock()

	var stores []string

	for _, one := range node.instances {
		if one.Name == bridge.StorageInterface {
			stores = append(stores, string(one.Instance))
		}
	}

	if strings.Join(stores, ",") != "usb" {
		t.Errorf("the content stores are %v, want usb", stores)
	}
}

// TestAGrantToTheServerAboveScansTheStoragesAgain: the host lists a folder
// to the server above only when it may operate the printer. So a printer
// whose server does not allow control from above is not read, a listing that
// finds the answer changed marks the printer for a scan, and a grant taken
// back takes back the listings published before.
func TestAGrantToTheServerAboveScansTheStoragesAgain(t *testing.T) {
	t.Parallel()

	fleet := storageFleet()
	access := &fakeAccess{allow: map[string]bool{}}
	node := newNode()

	made, err := bridge.New(bridge.Config{
		Fleet: fleet, Nodes: node, Mapping: mapping(t), Now: fixed(at()), Access: access,
		Principal: func(fractal.NodePath) string { return "node:hq" },
	})
	if err != nil {
		t.Fatalf("build the bridge: %v", err)
	}

	scans := func() int {
		if err = made.Sync(t.Context()); err != nil {
			t.Fatalf("read the devices: %v", err)
		}

		fleet.filesMu.Lock()
		before := len(fleet.asked)
		fleet.filesMu.Unlock()

		made.ScanStorages(t.Context())

		fleet.filesMu.Lock()
		defer fleet.filesMu.Unlock()

		return len(fleet.asked) - before
	}
	allow := func(allowed bool) {
		access.mu.Lock()
		defer access.mu.Unlock()

		access.allow["operate"] = allowed
	}
	root := func() string {
		reports := node.seenOf(bridge.StorageInterface, "usb")
		if len(reports) == 0 {
			return "none"
		}

		return string(reports[len(reports)-1].props["rootHash"])
	}

	if asked := scans(); asked != 0 {
		t.Fatalf("a printer whose server does not allow control from above was read with %d reads", asked)
	}

	allow(true)

	if scans() == 0 {
		t.Fatal("a listing that found a grant to the server above did not scan the printer")
	}

	if asked := scans(); asked != 0 {
		t.Fatalf("a listing with no change scanned the printer with %d reads", asked)
	}

	if got := root(); got == "null" || got == "none" {
		t.Fatalf("the scanned storage has the root hash %s", got)
	}

	allow(false)

	if asked := scans(); asked != 0 {
		t.Fatalf("a printer whose grant was taken back was read with %d reads", asked)
	}

	if got := root(); got != "null" {
		t.Errorf("after the grant was taken back the root hash is %s, want null", got)
	}
}

// TestARootServerReadsNoStorages: a server with no node above reads no
// storage of its printers, as nobody would read the listings.
func TestARootServerReadsNoStorages(t *testing.T) {
	t.Parallel()

	fleet := storageFleet()

	made, err := bridge.New(bridge.Config{
		Fleet: fleet, Nodes: newNode(), Mapping: mapping(t), Now: fixed(at()),
		Above: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("build the bridge: %v", err)
	}

	if err = made.Sync(t.Context()); err != nil {
		t.Fatalf("read the devices: %v", err)
	}

	made.ScanStorages(t.Context())

	fleet.filesMu.Lock()
	defer fleet.filesMu.Unlock()

	if len(fleet.asked) != 0 {
		t.Errorf("a root server read the storages %d times", len(fleet.asked))
	}
}
