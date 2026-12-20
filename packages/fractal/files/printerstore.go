package files

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"sync"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
)

// The bounds of one scan of a storage of a printer. An entry takes about
// 100 bytes in a listing, so the listings of one storage stay near one
// megabyte, whatever the printer holds. While a scan replaces them, a storage
// holds two sets.
const (
	// MaxPrinterEntries is how many entries one listing keeps. A folder with
	// more keeps the first ones the printer reported.
	MaxPrinterEntries = 1000
	// MaxPrinterStorageEntries is how many entries the listings of one
	// storage keep together. Past it, a folder is published as empty.
	MaxPrinterStorageEntries = 10000
	// MaxPrinterFolders is how many folders one scan reads, the root
	// included. A folder past the bound is published as empty.
	MaxPrinterFolders = 256
	// MaxPrinterDepth is how deep under the root a scan reads. A deeper
	// folder is published as empty.
	MaxPrinterDepth = 8
)

// PrinterItem is one entry of a folder on a storage of a printer.
type PrinterItem struct {
	// Name is the name the printer addresses the entry by.
	Name string
	// Folder is whether the entry holds other entries.
	Folder bool
	// Size is the length of a file in bytes. Modified is its time of change
	// in seconds since the Unix epoch, zero when the printer has no clock.
	Size     int64
	Modified int64
}

// ReadFolder returns the entries of one folder of a printer, by its path
// under the root of the storage, "" for the root. known is false when the
// entries are not read yet.
type ReadFolder func(ctx context.Context, folder string) (items []PrinterItem, known bool, err error)

// PrinterTree is every listing of one storage of a printer, by identity.
type PrinterTree struct {
	// Root is the identity of the listing of the root folder.
	Root     fractalfiles.Identity
	listings map[fractalfiles.Identity][]byte
	// Partial is true when a folder was not read: it was not known yet, or
	// it was past a bound. It is published as empty.
	Partial bool
}

// FileHash is the identity a file on a printer is published under. A printer
// gives no digest of its files, so it is the SHA-256 of the storage name, the
// path under the root of the storage, the length and the time of change. It
// names no bytes, so no server can fetch the file by it.
//
// Each text is written as its length in eight bytes, big-endian, and then its
// UTF-8 bytes. Each number is written as eight bytes, big-endian.
func FileHash(storage, at string, size, modified int64) fractalfiles.Identity {
	hasher := fractalfiles.NewHasher()

	var number [8]byte

	for _, text := range []string{storage, at} {
		binary.BigEndian.PutUint64(number[:], uint64(len(text)))
		_, _ = hasher.Write(number[:])
		_, _ = hasher.Write([]byte(text))
	}

	for _, value := range []int64{size, modified} {
		binary.BigEndian.PutUint64(number[:], uint64(value)) //nolint:gosec // the bits are hashed, not read.
		_, _ = hasher.Write(number[:])
	}

	return hasher.Identity()
}

// ScanPrinter reads one storage of a printer from its root and builds the
// listing of every folder. It skips an entry whose name breaks the rule for
// names, and a second entry with a name already taken. It fails only when the
// root cannot be read.
func ScanPrinter(ctx context.Context, storage string, read ReadFolder) (*PrinterTree, error) {
	scan := &printerScan{
		storage: storage, read: read,
		tree: &PrinterTree{listings: map[fractalfiles.Identity][]byte{}},
	}

	root, err := scan.folder(ctx, "", 0)
	if err != nil {
		return nil, err
	}

	scan.tree.Root = root.id

	return scan.tree, nil
}

// printerScan is one ScanPrinter in progress.
type printerScan struct {
	storage string
	read    ReadFolder
	tree    *PrinterTree
	folders int
	entries int
}

// built is one listing a scan has built: its identity and its length.
type built struct {
	id   fractalfiles.Identity
	size uint64
}

// folder builds the listing of one folder and of every folder under it.
func (s *printerScan) folder(ctx context.Context, at string, depth int) (built, error) {
	var listing fractalfiles.Listing

	s.folders++
	if s.folders > MaxPrinterFolders || depth > MaxPrinterDepth {
		s.tree.Partial = true

		return s.keep(listing)
	}

	items, known, err := s.read(ctx, at)
	if err != nil {
		if at == "" {
			return built{}, err
		}

		// A folder that cannot be read is published as empty, so one bad
		// folder does not hide the rest of the storage.
		known = false
	}

	if !known {
		s.tree.Partial = true

		return s.keep(listing)
	}

	taken := map[string]bool{}

	for _, item := range items {
		if len(listing.Entries) == MaxPrinterEntries || s.entries == MaxPrinterStorageEntries {
			s.tree.Partial = true

			break
		}

		if fractalfiles.CheckName(item.Name) != nil || taken[item.Name] {
			continue
		}

		taken[item.Name] = true
		s.entries++
		below := path.Join(at, item.Name)

		if !item.Folder {
			listing.Entries = append(listing.Entries, fractalfiles.Entry{
				Name: item.Name, Kind: fractalfiles.KindFile, Size: uint64(max(item.Size, 0)),
				Hash: FileHash(s.storage, below, item.Size, item.Modified),
			})

			continue
		}

		child, childErr := s.folder(ctx, below, depth+1)
		if childErr != nil {
			return built{}, childErr
		}

		listing.Entries = append(listing.Entries, fractalfiles.Entry{
			Name: item.Name, Kind: fractalfiles.KindDirectory, Size: child.size, Hash: child.id,
		})
	}

	return s.keep(listing)
}

// keep encodes one listing and adds it to the tree.
func (s *printerScan) keep(listing fractalfiles.Listing) (built, error) {
	data, err := listing.Encode()
	if err != nil {
		return built{}, fmt.Errorf("encode a listing of %s: %w", s.storage, err)
	}

	id := fractalfiles.Sum(data)
	s.tree.listings[id] = data

	return built{id: id, size: uint64(len(data))}, nil
}

// PrinterStore is the owner of the ContentStore1 instance of one storage of a
// printer. It answers List from the last scan, and nothing else: a file on a
// printer has no content this server serves. It is safe for concurrent use.
type PrinterStore struct {
	mu        sync.RWMutex
	tree      *PrinterTree
	present   bool
	removable bool
	free      *int64
}

var _ fractalnode.Owner = (*PrinterStore)(nil)

// NewPrinterStore returns the store of one storage, with no scan yet.
func NewPrinterStore(removable bool) *PrinterStore {
	return &PrinterStore{present: true, removable: removable}
}

// Update records the storage as present, with its free space, nil when the
// printer reported none. The tree replaces the last scan. A nil tree, of a
// storage whose root could not be read, publishes no listing.
func (s *PrinterStore) Update(tree *PrinterTree, free *int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.present, s.free, s.tree = true, free, tree
}

// Forget drops the listings of the storage and keeps the rest, for a scan
// that may not read it.
func (s *PrinterStore) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.tree = nil
}

// Gone records the storage as no longer reported by the printer, such as a
// USB drive that was pulled out. Its listings are forgotten.
func (s *PrinterStore) Gone() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.present, s.tree, s.free = false, nil, nil
}

// Props returns every property of the instance. A printer reports no
// capacity, and a storage with no scan has a null root hash.
func (s *PrinterStore) Props() fractal.Props {
	s.mu.RLock()
	defer s.mu.RUnlock()

	root := json.RawMessage(`null`)
	if s.tree != nil {
		root = json.RawMessage(strconv.Quote(s.tree.Root.Text()))
	}

	free := json.RawMessage(`null`)
	if s.free != nil {
		free = json.RawMessage(strconv.FormatInt(*s.free, 10))
	}

	return fractal.Props{
		rootHash:       root,
		"mediaPresent": json.RawMessage(strconv.FormatBool(s.present)),
		"removable":    json.RawMessage(strconv.FormatBool(s.removable)),
		"capacity":     json.RawMessage(`null`),
		"free":         free,
	}
}

// Snapshot returns every property as it is now.
func (s *PrinterStore) Snapshot(context.Context) (fractal.Props, fractal.Timestamp, error) {
	return s.Props(), 0, nil
}

// Desire refuses every change, as the definition makes every property
// read-only.
func (s *PrinterStore) Desire(context.Context, fractal.Props) (fractal.Props, error) {
	return nil, &fractal.Error{Code: fractal.CodeDenied}
}

// Invoke answers List from the last scan.
func (s *PrinterStore) Invoke(_ context.Context, call fractalnode.Call) (json.RawMessage, error) {
	return answerList(call, func(id fractalfiles.Identity) ([]byte, bool) {
		s.mu.RLock()
		defer s.mu.RUnlock()

		if s.tree == nil {
			return nil, false
		}

		data, ok := s.tree.listings[id]

		return data, ok
	})
}
