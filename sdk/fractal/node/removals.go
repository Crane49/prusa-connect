package node

import (
	"slices"
	"sync"
	"sync/atomic"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
)

// maxRemovals is the highest number of removals a node keeps to send again.
// When full it forgets the oldest.
const maxRemovals = 256

// removals keeps each LOS that said a node below was removed, whether this
// node sent it or forwarded it. A LOS is best effort, so one sent while the
// link above was down is lost. The node sends each again when it answers an
// RBR, so the nodes above forget the removed node after a full resync too.
type removals struct {
	mu sync.Mutex
	// order holds the LOS messages from oldest to newest, one per node.
	order []fractal.LOS
	// paths holds the Node Path of each removed node. It is replaced on each
	// change, so a report reads it without the lock.
	paths atomic.Pointer[map[fractal.NodePath]struct{}]
}

// add keeps one removal. A removal of the same node replaces the older one.
func (r *removals) add(los fractal.LOS) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.order = slices.DeleteFunc(r.order, func(m fractal.LOS) bool {
		return m.Sender == los.Sender && m.Child == los.Child
	})
	r.order = append(r.order, los)
	if len(r.order) > maxRemovals {
		r.order = slices.Delete(r.order, 0, len(r.order)-maxRemovals)
	}
	r.publishLocked()
}

// rejoined forgets the removal of the node at path, or of a node above it:
// a node that reports, or connects, is in the tree again.
func (r *removals) rejoined(path fractal.NodePath) {
	held := r.paths.Load()
	if held == nil || len(*held) == 0 {
		return
	}
	hit := false
	for at, ok := path, true; ok; at, ok = at.Parent() {
		if _, found := (*held)[at]; found {
			hit = true
			break
		}
	}
	if !hit {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.order = slices.DeleteFunc(r.order, func(m fractal.LOS) bool {
		gone, err := m.Affected()
		return err == nil && gone.Covers(path)
	})
	r.publishLocked()
}

// all returns the kept removals, oldest first.
func (r *removals) all() []fractal.LOS {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.order)
}

// reset forgets every removal. The node calls it when its Node Path changes,
// because each removal names a path under the old one.
func (r *removals) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.order = nil
	r.publishLocked()
}

// publishLocked replaces paths with the paths in order. The caller holds mu.
func (r *removals) publishLocked() {
	paths := make(map[fractal.NodePath]struct{}, len(r.order))
	for _, m := range r.order {
		if gone, err := m.Affected(); err == nil {
			paths[gone] = struct{}{}
		}
	}
	r.paths.Store(&paths)
}
