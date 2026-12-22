package resource

import (
	"context"

	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
)

// DeviceSourceWatcher receives every link instance the document declares with
// a devices block, switched on or off, every time the document changes
// (ADR-20261219-5m2 rule 13). An instance that leaves the list was uninstalled.
// It is called with the store's lock held, so it must not call the store.
type DeviceSourceWatcher interface {
	SyncDeviceSources(ctx context.Context, declared []ref.Ref)
}

// WatchDeviceSources sets the watcher and passes it the current list.
func (s *Store) WatchDeviceSources(ctx context.Context, watcher DeviceSourceWatcher) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sources = watcher
	s.syncDeviceSources(ctx)
}

// syncDeviceSources hands the watcher the device sources of the document
// the store holds. The caller holds the lock.
func (s *Store) syncDeviceSources(ctx context.Context) {
	if s.sources == nil {
		return
	}

	var declared []ref.Ref

	for _, instance := range s.current.Instances {
		if instance.Ref.Kind() == ref.KindLink && instance.Spec.Module != nil && instance.Spec.Module.Devices != nil {
			declared = append(declared, instance.Ref)
		}
	}

	s.sources.SyncDeviceSources(ctx, declared)
}
