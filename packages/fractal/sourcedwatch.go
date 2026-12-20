package main

import (
	"path"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
)

// The bounds of the file changes of one session.
const (
	// sessionFileChanges is how many file changes a session holds for a host
	// that has not read them. A change past it is dropped.
	sessionFileChanges = 64
	// maxListedFolders is how many folders a session remembers it listed. A
	// folder listed past it is not read again when its store changes.
	maxListedFolders = 1024
)

// FilesChanged carries a rescan of each folder the host listed, when the
// root hash of its content store changes. It never closes.
func (p *sourced) FilesChanged() <-chan connectorapi.FileChange { return p.files }

// listedFolder remembers that the host listed one folder, so a change of its
// store reads it again.
func (p *sourced) listedFolder(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, held := p.listed[path]; held || len(p.listed) >= maxListedFolders {
		return
	}

	p.listed[path] = struct{}{}
}

// watchStores compares the root hash of each content store in keys with the
// one seen before. For a store whose root hash moved, it sends a rescan of
// every folder of the store the host listed. A store that came after the
// first look changes the list of storages, so it sends a rescan of the root
// when the host listed it.
func (p *sourced) watchStores(keys []shadow.Key) {
	var changes []connectorapi.FileChange

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return
	}

	for _, key := range keys {
		if key.Interface != fractalfiles.InterfaceName {
			continue
		}

		raw, _ := p.live.store.Prop(key, rootHashProp)
		storage := string(key.Instance)

		before, seen := p.roots[storage]
		p.roots[storage] = string(raw)

		switch {
		case !seen && p.watched:
			changes = append(changes, p.rescans("")...)
		case seen && before != string(raw):
			changes = append(changes, p.rescans(storage)...)
		}
	}

	p.watched = true

	for _, change := range changes {
		select {
		case p.files <- change:
		default:
		}
	}
}

// rescans returns a rescan of every folder the host listed in one storage, or
// of the root for an empty storage. The caller holds p.mu.
func (p *sourced) rescans(storage string) []connectorapi.FileChange {
	var out []connectorapi.FileChange

	for folder := range p.listed {
		switch {
		case storage == "" && folder == "":
			out = append(out, connectorapi.FileChange{File: connectorapi.File{Folder: true}, Rescan: true})
		case storage != "" && (folder == storage || strings.HasPrefix(folder, storage+"/")):
			out = append(out, connectorapi.FileChange{
				File:   connectorapi.File{Path: folder, Name: path.Base(folder), Folder: true},
				Rescan: true,
			})
		}
	}

	return out
}
