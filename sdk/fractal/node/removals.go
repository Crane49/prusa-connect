package node

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
)

// maxRemovals is the highest number of removals a node keeps to send again.
// It is linkapi.MaxNodes, the number of nodes below a server that its link
// status reports, and above the printers a server holds from the Fractal
// module of one server below, twice driverwire.MaxAnnounced. When full the
// node forgets the oldest and logs each one it forgot, because a node above
// that missed that removal keeps the removed node.
const maxRemovals = 4096

// removals keeps each LOS that said a node below was removed, whether this
// node sent it or forwarded it. A LOS is best effort, so one sent while the
// link above was down is lost. The node sends each again when it answers an
// RBR, so the nodes above forget the removed node after a full resync too.
type removals struct {
	// store keeps order across a restart. It is nil when the node keeps the
	// removals in memory only.
	store RemovalStore
	log   *slog.Logger
	mu    sync.Mutex
	// order holds the LOS messages from oldest to newest, one per node.
	order []fractal.LOS
	// paths holds the Node Path of each removed node. It is replaced on each
	// change, so a report reads it without the lock.
	paths atomic.Pointer[map[fractal.NodePath]struct{}]
}

// RemovalStore keeps the removals a node sends again, so a node that restarts
// while the link above is down still sends them once it returns.
type RemovalStore interface {
	// LoadRemovals returns the removals SaveRemovals saved last, oldest first.
	LoadRemovals() ([]fractal.LOS, error)
	// SaveRemovals replaces the saved removals with these, oldest first. A
	// store on disk returns only when a restart does not lose them.
	SaveRemovals(removals []fractal.LOS) error
}

// load reads the saved removals of the node at path. It keeps only those
// under path, because each removal names a path under the one the node had.
func (r *removals) load(path fractal.NodePath) {
	if r.store == nil {
		return
	}
	saved, err := r.store.LoadRemovals()
	if err != nil {
		r.log.Error("the saved removals of nodes below cannot be read, so the node sends none of them again",
			"error", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.order = slices.DeleteFunc(saved, func(m fractal.LOS) bool {
		return path == "" || !path.Covers(m.Sender)
	})
	r.trimLocked(context.Background())
	r.publishLocked()
}

// add keeps one removal. A removal of a node it already holds changes nothing
// and saves nothing, as a node below sends each one again on every RBR.
func (r *removals) add(ctx context.Context, los fractal.LOS) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.ContainsFunc(r.order, func(m fractal.LOS) bool {
		return m.Sender == los.Sender && m.Child == los.Child
	}) {
		return
	}
	r.order = append(r.order, los)
	r.trimLocked(ctx)
	r.changedLocked(ctx)
}

// rejoined forgets the removal of the node at path, or of a node above it:
// a node that reports, or connects, is in the tree again.
func (r *removals) rejoined(ctx context.Context, path fractal.NodePath) {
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
	r.changedLocked(ctx)
}

// all returns the kept removals, oldest first.
func (r *removals) all() []fractal.LOS {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.order)
}

// reset forgets every removal. The node calls it when its Node Path changes,
// because each removal names a path under the old one.
func (r *removals) reset(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.order = nil
	r.changedLocked(ctx)
}

// trimLocked forgets the oldest removals past maxRemovals and logs the node
// each one removed. The caller holds mu.
func (r *removals) trimLocked(ctx context.Context) {
	over := len(r.order) - maxRemovals
	if over <= 0 {
		return
	}
	for _, m := range r.order[:over] {
		r.log.WarnContext(ctx, "the node keeps too many removals of nodes below and forgot the oldest, "+
			"so a node above that missed it keeps the removed node",
			"sender", m.Sender, "child", m.Child, "limit", maxRemovals)
	}
	r.order = slices.Delete(r.order, 0, over)
}

// changedLocked publishes order and saves it in the store. The caller holds
// mu, so the store saves each change in order.
func (r *removals) changedLocked(ctx context.Context) {
	r.publishLocked()
	if r.store == nil {
		return
	}
	if err := r.store.SaveRemovals(r.order); err != nil {
		r.log.ErrorContext(ctx, "the removals of nodes below were not saved, so a restart forgets them", "error", err)
	}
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
