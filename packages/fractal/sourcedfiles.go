package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	"github.com/prusa3d/prusa-connect/sdk/fractal/schema"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
)

// maxListedSize caps the size of a listed file, so it always fits an int64.
const maxListedSize = uint64(1) << 62

// Storages returns the content stores of the printer node, read-only.
func (p *sourced) Storages(context.Context) ([]connectorapi.Storage, error) {
	var out []connectorapi.Storage

	for key := range p.live.store.Interfaces(p.path) {
		if key.Interface != fractalfiles.InterfaceName {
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

// List returns one directory of a content store of the printer node. It walks
// from the root listing of the store, one List call per folder.
func (p *sourced) List(ctx context.Context, path string) (connectorapi.Listing, error) {
	if err := connectorapi.RefusePathEscape(path); err != nil {
		return connectorapi.Listing{}, err //nolint:wrapcheck // the fault the contract names.
	}

	path = strings.Trim(path, "/")
	if path == "" {
		return p.root(ctx)
	}

	// Also a folder the store does not hold yet: the host keeps the failure
	// until the store changes.
	p.listedFolder(path)

	segments := strings.Split(path, "/")
	key := shadow.Key{Node: p.path, Interface: fractalfiles.InterfaceName, Instance: fractal.InstanceID(segments[0])}

	raw, ok := p.live.store.Prop(key, rootHashProp)
	if !ok || schema.IsNull(raw) {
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

	listing, err := p.listing(ctx, key, id)
	if err != nil {
		return connectorapi.Listing{}, err
	}

	for _, segment := range segments[1:] {
		next := slices.IndexFunc(listing.Entries, func(entry fractalfiles.Entry) bool {
			return entry.Name == segment && entry.Kind == fractalfiles.KindDirectory
		})
		if next < 0 {
			return connectorapi.Listing{}, nothingAt(path)
		}

		if listing, err = p.listing(ctx, key, listing.Entries[next].Hash); err != nil {
			return connectorapi.Listing{}, err
		}
	}

	out := connectorapi.Listing{
		Directory: connectorapi.File{Path: path, Name: segments[len(segments)-1], Folder: true, ReadOnly: true},
	}

	for _, entry := range listing.Entries {
		file := connectorapi.File{Path: path + "/" + entry.Name, Name: entry.Name, ReadOnly: true}
		if entry.Kind == fractalfiles.KindDirectory {
			file.Folder = true
		} else {
			file.Size = int64(min(entry.Size, maxListedSize))
		}

		out.Entries = append(out.Entries, file)
	}

	return out, nil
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

// listing reads one listing of a content store of the printer node.
func (p *sourced) listing(ctx context.Context, key shadow.Key, id fractalfiles.Identity) (fractalfiles.Listing, error) {
	data, err := listStore(ctx, p.live.down, storeAddress{node: key.Node, instance: key.Instance, id: id})
	if err != nil {
		return fractalfiles.Listing{}, fmt.Errorf("%w: %w", connectorapi.ErrListingRefused, err)
	}

	listing, err := fractalfiles.DecodeListing(data)
	if err != nil {
		return fractalfiles.Listing{}, fmt.Errorf("%w: %w", connectorapi.ErrListingRefused, err)
	}

	return listing, nil
}

// nothingAt is the error of a path the printer holds nothing at.
func nothingAt(path string) error {
	return fmt.Errorf("%w: %w: %s", connectorapi.ErrListingRefused, connectorapi.ErrNothingAtPath, path)
}
