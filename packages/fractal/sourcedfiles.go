package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/prusa3d/fractal-link/bridge"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	"github.com/prusa3d/prusa-connect/sdk/fractal/schema"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
)

// maxListedSize caps the size of a listed file, so it always fits an int64.
const maxListedSize = uint64(1) << 62

// Storages returns the storages of the printer node, read-only.
func (p *sourced) Storages(context.Context) ([]connectorapi.Storage, error) {
	var out []connectorapi.Storage

	for key := range p.live.store.Interfaces(p.path) {
		if key.Interface != bridge.StorageInterface {
			continue
		}

		storage := connectorapi.Storage{
			Mountpoint: "/" + string(key.Instance), Name: string(key.Instance), ReadOnly: true,
		}

		if raw, ok := p.live.store.Prop(key, freeProp); ok {
			if free, err := schema.ReadInt(raw); err == nil {
				storage.FreeSpace, storage.FreeSpaceKnown = free, true
			}
		}

		out = append(out, storage)
	}

	slices.SortFunc(out, func(a, b connectorapi.Storage) int { return strings.Compare(a.Name, b.Name) })

	return out, nil
}

// List returns one directory of a storage of the printer node, or one file
// when the path ends in a file. It walks from the root listing of the
// storage, one List call per folder. A file carries no picture:
// PrinterStorage1 does not report one.
func (p *sourced) List(ctx context.Context, path string) (connectorapi.Listing, error) {
	if err := connectorapi.RefusePathEscape(path); err != nil {
		return connectorapi.Listing{}, err //nolint:wrapcheck // the fault the contract names.
	}

	path = strings.Trim(path, "/")
	if path == "" {
		p.listedFolder("")

		return p.root(ctx)
	}

	segments := strings.Split(path, "/")
	key := shadow.Key{Node: p.path, Interface: bridge.StorageInterface, Instance: fractal.InstanceID(segments[0])}

	raw, ok := p.live.store.Prop(key, rootHashProp)
	if !ok || schema.IsNull(raw) {
		p.listedFolder(path)

		return connectorapi.Listing{}, nothingAt(path)
	}

	text, err := schema.ReadString(raw)
	if err != nil {
		return connectorapi.Listing{}, nothingAt(path)
	}

	id, err := fractalfiles.ParseText(text)
	if err != nil {
		return connectorapi.Listing{}, nothingAt(path)
	}

	listing, err := p.listing(ctx, key, id, path)
	if err != nil {
		return connectorapi.Listing{}, err
	}

	for i, segment := range segments[1:] {
		next := slices.IndexFunc(listing.Entries, func(entry fractalfiles.Entry) bool { return entry.Name == segment })
		if next < 0 {
			// Also a folder the store does not hold yet: the host keeps the
			// failure until the store changes.
			p.listedFolder(path)

			return connectorapi.Listing{}, nothingAt(path)
		}

		entry := listing.Entries[next]
		if entry.Kind != fractalfiles.KindDirectory {
			if i != len(segments)-2 {
				return connectorapi.Listing{}, nothingAt(path)
			}

			return connectorapi.Listing{Directory: listedFile(path, entry)}, nil
		}

		if listing, err = p.listing(ctx, key, entry.Hash, path); err != nil {
			return connectorapi.Listing{}, err
		}
	}

	p.listedFolder(path)

	out := connectorapi.Listing{
		Directory: connectorapi.File{Path: path, Name: segments[len(segments)-1], Folder: true, ReadOnly: true},
	}

	for _, entry := range listing.Entries {
		out.Entries = append(out.Entries, listedFile(path+"/"+entry.Name, entry))
	}

	return out, nil
}

// listedFile is one entry of a listing as the file at path.
func listedFile(path string, entry fractalfiles.Entry) connectorapi.File {
	file := connectorapi.File{Path: path, Name: entry.Name, ReadOnly: true}
	if entry.Kind == fractalfiles.KindDirectory {
		file.Folder = true
	} else {
		file.Size = int64(min(entry.Size, maxListedSize))
	}

	return file
}

// root lists the storages as the folders of the root.
func (p *sourced) root(ctx context.Context) (connectorapi.Listing, error) {
	storages, err := p.Storages(ctx)
	if err != nil {
		return connectorapi.Listing{}, err
	}

	out := connectorapi.Listing{Directory: connectorapi.File{Folder: true, ReadOnly: true}}
	for _, storage := range storages {
		out.Entries = append(
			out.Entries,
			connectorapi.File{Path: storage.Name, Name: storage.Name, Folder: true, ReadOnly: true},
		)
	}

	return out, nil
}

// listing reads one listing of a content store of the printer node. A
// listing read lately comes from the cache: its identity names its bytes.
// path is the path the caller asked for, which a refusal names.
func (p *sourced) listing(
	ctx context.Context, key shadow.Key, id fractalfiles.Identity, path string,
) (fractalfiles.Listing, error) {
	data, cached := p.src.listings.get(id)
	if !cached {
		read, err := listStore(ctx, p.live.down, key.Interface,
			storeAddress{node: key.Node, instance: key.Instance, id: id})
		if err != nil {
			return fractalfiles.Listing{}, refused(path, "the server below did not list that folder", err)
		}

		p.src.listings.put(id, read)
		data = read
	}

	listing, err := fractalfiles.DecodeListing(data)
	if err != nil {
		return fractalfiles.Listing{}, refused(path, "the server below sent a listing that does not decode", err)
	}

	return listing, nil
}

// maxCachedListings is how many bytes of listings the cache of a source holds.
// Past it the oldest listing goes first.
const maxCachedListings = 4 << 20

// listingCache holds the listings of content stores read lately, by identity.
// listStore checked that each one has the identity it is kept under, so one
// printer node cannot change what another one lists. It is safe for
// concurrent use.
type listingCache struct {
	mu    sync.Mutex
	held  map[fractalfiles.Identity][]byte
	order []fractalfiles.Identity
	size  int
}

// newListingCache returns an empty cache.
func newListingCache() *listingCache {
	return &listingCache{held: make(map[fractalfiles.Identity][]byte)}
}

// get returns the listing with one identity, if the cache holds it.
func (c *listingCache) get(id fractalfiles.Identity) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	data, ok := c.held[id]

	return data, ok
}

// put keeps one listing, and drops the oldest ones past maxCachedListings. A
// listing larger than the whole budget is not kept.
func (c *listingCache) put(id fractalfiles.Identity, data []byte) {
	if len(data) > maxCachedListings {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, held := c.held[id]; held {
		return
	}

	c.held[id] = data
	c.order = append(c.order, id)
	c.size += len(data)

	for c.size > maxCachedListings {
		oldest := c.order[0]
		c.order = c.order[1:]
		c.size -= len(c.held[oldest])
		delete(c.held, oldest)
	}
}

// nothingAt is the error of a path the printer holds nothing at.
func nothingAt(path string) error {
	return refused(path, "nothing is at that path", connectorapi.ErrNothingAtPath)
}

// refused is the ListingRefused fault the contract names for a listing of path
// that did not happen, for cause.
func refused(path string, message string, cause error) error {
	return connectorapi.ListingRefused.
		New(message).
		With(fault.StringParam("path", path)).
		Wrap(errors.Join(connectorapi.ErrListingRefused, cause))
}
