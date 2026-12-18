package xbuddy

import (
	"context"
	"slices"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// How a machine shows its storages, where it differs from a Buddy board.
//
// A Buddy board lists each storage it has in its INFO, by mountpoint, and a
// file's path starts with the mountpoint of the storage it is on. A machine
// whose firmware lays its storages out another way is described here, by
// model, and the session puts its storages and paths into that same shape, so
// a caller meets one layout whatever machine it talks to.

// storageLayout is one model's storages as this driver reports them.
type storageLayout struct {
	// always is the storages the machine has whatever its INFO says. A machine
	// that answers an INFO with no storage list, or with none at all after a
	// reconnect, still has them.
	always []connectorapi.Storage
	// folders is the storages the machine shows as a folder of another
	// storage. Each is reported under its own name while the folder lists, and
	// a path on it reaches the machine under the folder's path.
	folders []connectorapi.Storage
}

// storageLayouts is the table, keyed by the model a machine is filed under.
//
// The Prusa Pro HT90 has one internal storage, /local, and shows a USB drive
// as the folder /local/usb of it, never as a storage of its own. It has been
// seen answering an INFO with only /local, with no storage list at all, and,
// after a reconnect, not at all.
//
//nolint:gochecknoglobals // a fixed table, read-only.
var storageLayouts = map[string]storageLayout{
	"HT90": {
		always:  []connectorapi.Storage{{Name: "local", Mountpoint: "/local", Type: "LOCAL"}},
		folders: []connectorapi.Storage{{Name: "usb", Mountpoint: "/local/usb", Type: "USB"}},
	},
}

// storageLayout is this session's machine's layout, and the zero layout for a
// machine that lists its storages as a Buddy board does.
func (s *Session) storageLayout() storageLayout {
	return storageLayouts[profiledModel(s.identity.Model)]
}

// storagesLocked is the storages to report: what the newest INFO listed, with
// the layout's own storages put in. A folder storage is reported while its
// last probe found the folder. The caller holds s.mu.
func (s *Session) storagesLocked() []connectorapi.Storage {
	layout := s.storageLayout()
	if len(layout.always) == 0 && len(layout.folders) == 0 {
		return slices.Clone(s.storages)
	}

	out := make([]connectorapi.Storage, 0, len(s.storages)+len(layout.always)+len(layout.folders))

	for _, reported := range s.storages {
		if !slices.ContainsFunc(layout.folders, sameMountpoint(reported)) {
			out = append(out, reported)
		}
	}

	for _, kept := range layout.always {
		if !slices.ContainsFunc(out, sameMountpoint(kept)) {
			out = append(out, kept)
		}
	}

	for _, folder := range layout.folders {
		if s.folderStorages[folder.Name] {
			out = append(out, folder)
		}
	}

	return out
}

func sameMountpoint(storage connectorapi.Storage) func(connectorapi.Storage) bool {
	return func(other connectorapi.Storage) bool {
		return strings.EqualFold(strings.TrimSuffix(other.Mountpoint, "/"), strings.TrimSuffix(storage.Mountpoint, "/"))
	}
}

// probeFolderStorages asks the machine about each folder its layout reports as
// a storage, and holds whether it lists. A machine with no such folder is
// asked nothing. An unanswered probe leaves the last answer standing, because
// it says nothing about the drive, and so does one refused for a filament
// command the printer took after the SEND_INFO.
func (s *Session) probeFolderStorages(ctx context.Context) {
	for _, folder := range s.storageLayout().folders {
		result, err := s.Do(ctx, connectorapi.Command{
			Verb: connectorapi.VerbSendFileInfo,
			Args: map[string]string{"path": folder.Mountpoint},
		})
		if err != nil || refusedUnasked(result) {
			continue
		}

		_, listed := listingFrom(result.Raw)
		present := result.OK && listed

		s.mu.Lock()
		moved := s.folderStorages[folder.Name] != present
		s.folderStorages[folder.Name] = present
		s.mu.Unlock()

		if moved {
			select {
			case s.storagesChanged <- struct{}{}:
			default:
			}
		}
	}
}

// machinePath is a caller's path in the machine's own namespace: a path on a
// folder storage goes to the machine under the folder's path. Any other path
// is returned as it came.
func (s *Session) machinePath(path string) string {
	trimmed := strings.TrimSpace(path)
	relative := strings.TrimPrefix(trimmed, "/")
	first, rest, _ := strings.Cut(relative, "/")

	for _, folder := range s.storageLayout().folders {
		if first == folder.Name {
			return strings.TrimSuffix(folder.Mountpoint, "/") + strings.TrimSuffix("/"+rest, "/")
		}
	}

	return trimmed
}

// hostPath is a machine's path, absolute or relative, in the namespace a
// caller browses: the storage-prefixed relative path, with a folder storage's
// path reported under the storage's name.
func (s *Session) hostPath(path string) string {
	relative := relativePath(path)

	for _, folder := range s.storageLayout().folders {
		mount := strings.TrimPrefix(strings.TrimSuffix(folder.Mountpoint, "/"), "/")
		if relative == mount {
			return folder.Name
		}

		if rest, under := strings.CutPrefix(relative, mount+"/"); under {
			return folder.Name + "/" + rest
		}
	}

	return relative
}

// hostListing is a listing the machine reported, in the caller's namespace.
func (s *Session) hostListing(listing connectorapi.Listing) connectorapi.Listing {
	if len(s.storageLayout().folders) == 0 {
		return listing
	}

	listing.Directory.Path = s.hostPath(listing.Directory.Path)

	for at := range listing.Entries {
		listing.Entries[at].Path = s.hostPath(listing.Entries[at].Path)
	}

	return listing
}
