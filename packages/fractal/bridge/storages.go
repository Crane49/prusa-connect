package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	pfiles "github.com/prusa3d/fractal-link/files"
	"github.com/prusa3d/fractal-link/interfaces"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
	"github.com/prusa3d/prusa-connect/sdk/fractal/schema"
)

// The intervals of the scans of the storages of the printers.
const (
	// DefaultStorageScan is how often the bridge scans the storages of the
	// printers whose files changed since the last scan.
	DefaultStorageScan = 2 * time.Second
	// DefaultStorageRescan is how often the bridge scans the storages of
	// every printer, to find a change it received no event for.
	DefaultStorageRescan = 5 * time.Minute
)

// StorageInterface is the interface each storage of a printer is published
// as. It is not ContentStore1: the identity of a file on a printer names no
// bytes, and a reader of ContentStore1 takes every one as a shared file.
const StorageInterface fractal.InterfaceName = "PrinterStorage1"

// filer is the half of a Fleet that reads the files of a device. The Client
// of sdk/deviceapi implements it.
type filer interface {
	Files(ctx context.Context, params deviceapi.FilesParams) (deviceapi.Listing, error)
}

// heldStore is the PrinterStorage1 instance of one storage of a printer.
type heldStore struct {
	store  *pfiles.PrinterStore
	handle Reporter
	// sent has the properties the bridge last reported.
	sent fractal.Props
}

// storageDefinition reads the definition of PrinterStorage1.
func storageDefinition() (*schema.Definition, error) {
	registry, err := interfaces.Registry()
	if err != nil {
		return nil, fmt.Errorf("load the definition of %s: %w", StorageInterface, err)
	}

	definition, ok := registry.Definition(StorageInterface)
	if !ok {
		return nil, fmt.Errorf("the definitions hold no %s", StorageInterface)
	}

	return definition, nil
}

// scanLoop scans the storages of the printers marked for a scan, and marks
// every printer on a longer interval, until ctx ends.
func (b *Bridge) scanLoop(ctx context.Context) {
	scanning := time.NewTicker(DefaultStorageScan)
	defer scanning.Stop()

	rescanning := time.NewTicker(DefaultStorageRescan)
	defer rescanning.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-rescanning.C:
			b.mu.Lock()
			for id, entry := range b.devices {
				if entry.node != nil {
					b.scans[id] = struct{}{}
				}
			}
			b.mu.Unlock()
		case <-scanning.C:
			b.ScanStorages(ctx)
		}
	}
}

// markScan marks the storages of one printer for the next scan.
func (b *Bridge) markScan(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.scans[id] = struct{}{}
}

// filesEvent reports whether an event says the files of a device changed: a
// storage came or went, or a read of a folder landed.
func filesEvent(envelope event.Envelope) bool {
	switch envelope.Type {
	case event.TypeDeviceStoragesChanged:
		return true
	case event.TypeDeviceFilesChanged:
		var change struct {
			Reading bool `json:"reading"`
		}

		return json.Unmarshal(envelope.Data, &change) == nil && !change.Reading
	}

	return false
}

// ScanStorages publishes the storages of every printer marked for a scan, one
// PrinterStorage1 instance per storage on the node of the printer. A host
// without device.files publishes none.
func (b *Bridge) ScanStorages(ctx context.Context) {
	reader, ok := b.fleet.(filer)
	if !ok {
		return
	}

	b.mu.Lock()
	marked := slices.Collect(maps.Keys(b.scans))
	clear(b.scans)
	b.mu.Unlock()

	for _, id := range marked {
		b.scanStorages(ctx, reader, id)
	}
}

// scanned is one storage of a printer as a scan read it.
type scanned struct {
	storage deviceapi.Storage
	// tree is nil when the storage could not be read.
	tree *pfiles.PrinterTree
}

// scanStorages reads the storages of one printer and every folder on them,
// then registers and reports their instances. It reads nothing for a printer
// that is away, or on a server with no node above. For a printer whose server
// does not allow control from above, and when the storages cannot be read,
// it takes back the listings published before.
func (b *Bridge) scanStorages(ctx context.Context, reader filer, id string) {
	b.mu.Lock()

	entry, held := b.devices[id]
	if !held || entry.node == nil || !entry.device.Connected || !b.above() {
		b.mu.Unlock()

		return
	}

	node := entry.node
	allowed := string(entry.device.State[remoteControlKey]) != "false"

	b.mu.Unlock()

	if !allowed {
		b.send(ctx, id, b.forgetListings(id, node))

		return
	}

	storages, err := b.storagesOf(ctx, reader, id)
	if err != nil {
		b.log.WarnContext(ctx, "the storages of a printer could not be read", "device", id, "error", err.Error())
		b.send(ctx, id, b.forgetListings(id, node))

		return
	}

	var found []scanned

	for _, storage := range storages {
		if fractal.InstanceID(storage.Name).Validate() != nil {
			b.log.DebugContext(ctx, "a storage is not published because its name is no instance id",
				"device", id, "storage", storage.Name)

			continue
		}

		tree, scanErr := pfiles.ScanPrinter(ctx, storage.Name, folderReader(reader, b.principal(""), id, storage.Name))
		if scanErr != nil {
			b.log.WarnContext(ctx, "a storage of a printer could not be read", "device", id,
				"storage", storage.Name, "error", scanErr.Error())
		}

		found = append(found, scanned{storage: storage, tree: tree})
	}

	b.send(ctx, id, b.placeStores(ctx, id, node, found))
}

// send sends the reports of one printer, and logs a report the node did not
// send.
func (b *Bridge) send(ctx context.Context, id string, changes []change) {
	for _, change := range changes {
		if err := change.handle.Report(ctx, change.props, change.at); err != nil {
			b.notSent(ctx, id, change.iface, err)
		}
	}
}

// forgetListings drops the listings of every storage of one printer, and
// returns the reports to send. It does nothing when the node of the printer
// changed.
func (b *Bridge) forgetListings(id string, node Registrar) []change {
	b.mu.Lock()
	defer b.mu.Unlock()

	entry, held := b.devices[id]
	if !held || entry.node != node {
		return nil
	}

	for _, store := range entry.stores {
		store.store.Forget()
	}

	return b.storeChanges(entry)
}

// placeStores registers an instance for each storage the node of the printer
// does not have yet, records each scan, and returns the reports to send. A
// storage the printer no longer reports keeps its instance, with no media. It
// does nothing when the node of the printer changed during the scan.
func (b *Bridge) placeStores(ctx context.Context, id string, node Registrar, found []scanned) []change {
	b.mu.Lock()
	defer b.mu.Unlock()

	entry, held := b.devices[id]
	if !held || entry.node != node {
		return nil
	}

	seen := map[string]bool{}

	for _, one := range found {
		name := one.storage.Name
		seen[name] = true

		store, ok := entry.stores[name]
		if !ok {
			made := pfiles.NewPrinterStore(removable(one.storage.Type))

			handle, err := node.Register(fractalnode.Instance{
				Definition: b.storeDefinition,
				Owner:      made,
				Name:       StorageInterface,
				Instance:   fractal.InstanceID(name),
			})
			if err != nil {
				b.log.WarnContext(ctx, "an interface instance was refused", "device", id,
					"interface", StorageInterface, "storage", name, "error", err.Error())

				continue
			}

			store = &heldStore{store: made, handle: handle}
			entry.stores[name] = store
		}

		store.store.Update(one.tree, one.storage.FreeSpace)
	}

	for name, store := range entry.stores {
		if !seen[name] {
			store.store.Gone()
		}
	}

	return b.storeChanges(entry)
}

// storeChanges returns the reports of the storages of one printer whose
// properties changed since the last report. The caller holds b.mu.
func (b *Bridge) storeChanges(entry *deviceEntry) []change {
	var out []change

	for _, name := range slices.Sorted(maps.Keys(entry.stores)) {
		store := entry.stores[name]

		props := store.store.Props()
		if maps.EqualFunc(props, store.sent, func(a, b json.RawMessage) bool { return string(a) == string(b) }) {
			continue
		}

		store.sent = props
		out = append(out, change{
			handle: store.handle, props: props, iface: StorageInterface,
			at: fractal.TimestampOf(b.now()),
		})
	}

	return out
}

// removable reports whether a storage of the type the printer named can be
// taken out of the printer.
func removable(kind string) bool {
	return strings.EqualFold(kind, "usb") || strings.EqualFold(kind, "sdcard")
}

// storagesOf returns every storage the printer reported, read as the
// principal of a command from the server above.
func (b *Bridge) storagesOf(ctx context.Context, reader filer, id string) ([]deviceapi.Storage, error) {
	var out []deviceapi.Storage

	for {
		page, err := reader.Files(ctx, deviceapi.FilesParams{
			Principal: b.principal(""), ID: id, Limit: deviceapi.MaxPageLimit, Offset: len(out),
		})
		if err != nil {
			return nil, fmt.Errorf("list the storages: %w", err)
		}

		out = append(out, page.Storages...)
		if len(page.Storages) == 0 || len(out) >= page.Total {
			return out, nil
		}
	}
}

// folderReader reads the folders of one storage of a printer from what the
// host holds of them, without a command to the printer. A folder the host
// holds nothing of is not known yet, and the host starts a read of it. The
// event of that read marks the printer for the next scan.
//
// The host takes operate for a folder. The read runs as principal, the one a
// command from the server above runs as, because the listing is published to
// that server.
func folderReader(reader filer, principal, id, storage string) pfiles.ReadFolder {
	return func(ctx context.Context, folder string) ([]pfiles.PrinterItem, bool, error) {
		at := storage
		if folder != "" {
			at += "/" + folder
		}

		var out []pfiles.PrinterItem

		for len(out) < pfiles.MaxPrinterEntries {
			page, err := reader.Files(ctx, deviceapi.FilesParams{
				Principal: principal, ID: id, Path: at, Cached: true, Limit: deviceapi.MaxPageLimit, Offset: len(out),
			})
			if err != nil {
				return nil, false, fmt.Errorf("list %s: %w", at, err)
			}

			if page.Entry == nil {
				return nil, false, nil
			}

			for _, item := range page.Items {
				out = append(out, pfiles.PrinterItem{
					Name: entryName(item), Folder: item.Folder, Size: item.Size, Modified: item.Modified,
				})
			}

			if len(page.Items) == 0 || len(out) >= page.Total {
				break
			}
		}

		return out, true, nil
	}
}

// entryName is the name of an entry as the last segment of its path. On a FAT
// storage the printer names it by its short name, and the host keeps its rows
// and takes its paths under the long name, which the path carries.
func entryName(item deviceapi.File) string {
	if item.Path == "" {
		return item.Name
	}

	return path.Base(item.Path)
}
