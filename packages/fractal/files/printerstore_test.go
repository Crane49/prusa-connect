package files_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/prusa3d/fractal-link/files"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
	"github.com/prusa3d/prusa-connect/sdk/fractal/schema"
)

// TestFileHashIsStable: the same storage, path, length and time give the same
// identity, and a change of any of them gives another.
func TestFileHashIsStable(t *testing.T) {
	t.Parallel()

	base := files.FileHash("usb", "models/box.bgcode", 2048, 1766200000)
	if again := files.FileHash("usb", "models/box.bgcode", 2048, 1766200000); again != base {
		t.Fatalf("the same file hashes to %s and %s", base.Text(), again.Text())
	}

	for name, other := range map[string]fractalfiles.Identity{
		"time":    files.FileHash("usb", "models/box.bgcode", 2048, 1766200001),
		"length":  files.FileHash("usb", "models/box.bgcode", 2049, 1766200000),
		"path":    files.FileHash("usb", "models/cup.bgcode", 2048, 1766200000),
		"storage": files.FileHash("local", "models/box.bgcode", 2048, 1766200000),
		// The length of each text is hashed, so moving a slash from one text
		// to the other changes the identity.
		"split": files.FileHash("usb/models", "box.bgcode", 2048, 1766200000),
	} {
		if other == base {
			t.Errorf("a changed %s gives the same identity %s", name, base.Text())
		}
	}
}

// folders is a printer storage held in memory, by the path under its root. A
// path not in it is not read yet.
type folders map[string][]files.PrinterItem

func (f folders) read(_ context.Context, folder string) ([]files.PrinterItem, bool, error) {
	items, ok := f[folder]

	return items, ok, nil
}

// storeOf scans f into a new store and returns the store.
func storeOf(t *testing.T, f folders) (*files.PrinterStore, *files.PrinterTree) {
	t.Helper()

	tree, err := files.ScanPrinter(t.Context(), "usb", f.read)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}

	store := files.NewPrinterStore(true)
	store.Update(tree, nil)

	return store, tree
}

// list calls List on store as the Fractal node does and decodes the listing.
func list(t *testing.T, store *files.PrinterStore, id fractalfiles.Identity) (fractalfiles.Listing, error) {
	t.Helper()

	result, err := store.Invoke(t.Context(), fractalnode.Call{
		Method: "List", Params: []json.RawMessage{json.RawMessage(strconv.Quote(id.Text()))},
	})
	if err != nil {
		return fractalfiles.Listing{}, err
	}

	var text string
	if err = json.Unmarshal(result, &text); err != nil {
		t.Fatalf("the answer is not text: %v", err)
	}

	data, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		t.Fatalf("the answer is not base64url: %v", err)
	}

	listing, err := fractalfiles.DecodeListing(data)
	if err != nil {
		t.Fatalf("the answer is no listing: %v", err)
	}

	return listing, nil
}

// TestAPrinterStorageIsPublished: a scan builds a listing for each folder,
// with each file under its synthetic identity, and List answers every one of
// them from the root down.
func TestAPrinterStorageIsPublished(t *testing.T) {
	t.Parallel()

	store, tree := storeOf(t, folders{
		"": {
			{Name: "box.bgcode", Size: 2048, Modified: 1766200000},
			{Name: "models", Folder: true},
			{Name: "box.bgcode", Size: 1, Modified: 1},
			{Name: "bad/name", Size: 1},
		},
		"models": {{Name: "cup.bgcode", Size: 512, Modified: 1766200100}},
	})

	if tree.Partial {
		t.Error("a scan that read every folder is partial")
	}

	root, err := list(t, store, tree.Root)
	if err != nil {
		t.Fatalf("list the root: %v", err)
	}

	if len(root.Entries) != 2 {
		t.Fatalf("the root has %+v, want box.bgcode and models", root.Entries)
	}

	box, models := root.Entries[0], root.Entries[1]
	if box.Name != "box.bgcode" || box.Kind != fractalfiles.KindFile || box.Size != 2048 ||
		box.Hash != files.FileHash("usb", "box.bgcode", 2048, 1766200000) {
		t.Errorf("the file is %+v", box)
	}

	if models.Name != "models" || models.Kind != fractalfiles.KindDirectory {
		t.Fatalf("the folder is %+v", models)
	}

	inner, err := list(t, store, models.Hash)
	if err != nil {
		t.Fatalf("list the folder: %v", err)
	}

	if len(inner.Entries) != 1 || inner.Entries[0].Hash != files.FileHash("usb", "models/cup.bgcode", 512, 1766200100) {
		t.Errorf("the folder holds %+v", inner.Entries)
	}

	// A file has no content here, so its identity names nothing List answers.
	if _, err = list(t, store, box.Hash); !hasCode(err, fractal.CodeObjectNotFound) {
		t.Errorf("List of a file answered %v, want ERR_OBJECT_NOT_FOUND", err)
	}
}

// TestAPrinterStorageReportsItsProperties: the properties fit ContentStore1,
// the root hash is null before the first scan, and a storage that went away
// has no media and no root hash.
func TestAPrinterStorageReportsItsProperties(t *testing.T) {
	t.Parallel()

	registry, err := schema.Load(fractalfiles.Definitions)
	if err != nil {
		t.Fatalf("load the definitions: %v", err)
	}

	definition, _ := registry.Definition(fractalfiles.InterfaceName)
	free := int64(4096)

	store := files.NewPrinterStore(true)
	check := func(want map[string]string) {
		t.Helper()

		props := store.Props()
		if err = definition.ValidateREP(props); err != nil {
			t.Fatalf("the properties do not fit %s: %v", fractalfiles.InterfaceName, err)
		}

		for name, value := range want {
			if got := string(props[fractal.PropertyName(name)]); got != value {
				t.Errorf("%s is %s, want %s", name, got, value)
			}
		}
	}

	check(map[string]string{"rootHash": "null", "mediaPresent": "true", "removable": "true", "free": "null"})

	tree, err := files.ScanPrinter(t.Context(), "usb", folders{"": nil}.read)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}

	store.Update(tree, &free)
	check(map[string]string{
		"rootHash": strconv.Quote(fractalfiles.EmptyListing.Text()), "free": "4096", "capacity": "null",
	})

	store.Forget()
	check(map[string]string{"rootHash": "null", "mediaPresent": "true", "free": "4096"})

	store.Update(tree, &free)
	store.Update(nil, &free)
	check(map[string]string{"rootHash": "null", "mediaPresent": "true", "free": "4096"})

	store.Gone()
	check(map[string]string{"rootHash": "null", "mediaPresent": "false", "free": "null"})
}

// TestAPrinterStorageKeepsAtMostItsEntries: the listings of one storage keep
// at most MaxPrinterStorageEntries entries together, and the scan is then
// partial.
func TestAPrinterStorageKeepsAtMostItsEntries(t *testing.T) {
	t.Parallel()

	held := folders{}

	var root []files.PrinterItem

	for folder := range 20 {
		name := "f" + strconv.Itoa(folder)
		root = append(root, files.PrinterItem{Name: name, Folder: true})

		var items []files.PrinterItem
		for file := range files.MaxPrinterEntries {
			items = append(items, files.PrinterItem{Name: "p" + strconv.Itoa(file) + ".bgcode", Size: 1})
		}

		held[name] = items
	}

	held[""] = root

	tree, err := files.ScanPrinter(t.Context(), "usb", held.read)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}

	if !tree.Partial {
		t.Error("a storage with more entries than the bound is not partial")
	}

	if got := files.EntriesOf(tree); got < 0 || got > files.MaxPrinterStorageEntries {
		t.Errorf("the listings keep %d entries, want at most %d", got, files.MaxPrinterStorageEntries)
	}
}

// TestAPrinterFolderNotReadYetIsEmpty: a folder the host has not read is
// published as empty and marks the scan partial, and a later scan with the
// folder read changes the root hash.
func TestAPrinterFolderNotReadYetIsEmpty(t *testing.T) {
	t.Parallel()

	held := folders{"": {{Name: "models", Folder: true}}}

	_, before := storeOf(t, held)
	if !before.Partial {
		t.Error("a scan with a folder not read is not partial")
	}

	held["models"] = []files.PrinterItem{{Name: "cup.bgcode", Size: 512}}

	_, after := storeOf(t, held)
	if after.Partial || after.Root == before.Root {
		t.Errorf("the scan after the read is partial %v with root %s, before %s",
			after.Partial, after.Root.Text(), before.Root.Text())
	}
}

// TestAPrinterStorageWithNoRootFails: a root that cannot be read fails the
// scan, and the store then publishes no listing.
func TestAPrinterStorageWithNoRootFails(t *testing.T) {
	t.Parallel()

	refused := errors.New("refused")

	_, err := files.ScanPrinter(t.Context(), "usb", func(context.Context, string) ([]files.PrinterItem, bool, error) {
		return nil, false, refused
	})
	if !errors.Is(err, refused) {
		t.Errorf("the scan returned %v, want the error of the read", err)
	}
}

// hasCode reports whether err is a Fractal error with code.
func hasCode(err error, code fractal.Code) bool {
	coded, ok := errors.AsType[*fractal.Error](err)

	return ok && coded.Code == code
}
