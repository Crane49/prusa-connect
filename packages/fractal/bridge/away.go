package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"maps"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/schema"
)

// away records a printer the host reports as offline. A printer whose node
// runs keeps it, with the state it last reported. Presence1 then says it is
// not connected and since when, so the servers above show it as not
// reporting (ADR-20261219-3jt rule 3). A printer with no node gets none. The
// record keeps the device, so a call that still arrives is refused with the
// right code. The switch of control from above can change while the printer
// is away, so it is read again. The caller holds b.coming.
func (b *Bridge) away(ctx context.Context, device deviceapi.Device) {
	b.mu.Lock()

	entry, held := b.devices[device.ID]
	if held && entry.node != nil {
		state := maps.Clone(entry.device.State)
		if _, since := state[lastSeenKey]; !since || entry.device.Connected {
			if state == nil {
				state = make(map[string]json.RawMessage, 1)
			}

			state[lastSeenKey] = schema.RawInt(b.now().UnixMilli())
		}

		b.mu.Unlock()
		state = b.remoteControl(ctx, device.ID, state)
		b.mu.Lock()

		device.State = state
		entry.device = device
		entry.present = true
		entry.changed = fractal.TimestampOf(b.now())
		b.dirty[device.ID] = struct{}{}
		delete(b.scans, device.ID)

		b.mu.Unlock()

		return
	}

	// The host keeps the last state of a printer that is away. With no node
	// the bridge drops it, so nothing reads that state as current.
	device.State = nil

	if !held {
		entry = &deviceEntry{held: make(map[string]*instance), stores: make(map[string]*heldStore)}
		b.devices[device.ID] = entry
	}

	entry.device = device
	entry.present = true
	entry.changed = fractal.TimestampOf(b.now())
	entry.leave()
	delete(b.dirty, device.ID)
	delete(b.scans, device.ID)

	b.mu.Unlock()

	b.nodes.Leave(device.ID)
}

// leave forgets the node of the printer and what was registered on it. A node
// that starts again is a new node, and the instances are registered again.
func (e *deviceEntry) leave() {
	e.node = nil
	e.instances = nil
	e.held = make(map[string]*instance)
	e.stores = make(map[string]*heldStore)
}

// forgetOthers reads again every device that is not in seen, the set of
// identifiers in the last listing. A listing read page by page can miss a
// device, so only the answer for the device itself says it left for good.
func (b *Bridge) forgetOthers(ctx context.Context, seen map[string]struct{}) {
	b.mu.Lock()

	var gone []string

	for id, entry := range b.devices {
		if _, still := seen[id]; !still && (entry.present || !entry.removed) {
			gone = append(gone, id)
		}
	}

	b.mu.Unlock()

	for _, id := range gone {
		device, err := b.fleet.Get(ctx, deviceapi.GetParams{ID: id})
		switch {
		case errors.Is(err, deviceapi.ErrNoDevice):
			b.remove(id)
		case err != nil:
			b.forget(id)
		default:
			b.observe(ctx, device)
		}
	}
}

// remove marks one device as gone for good: the host retired or deleted it.
// It stops the node of the printer and removes it from the tree once.
func (b *Bridge) remove(id string) {
	b.forget(id)

	b.mu.Lock()

	entry, held := b.devices[id]
	if !held {
		entry = &deviceEntry{held: make(map[string]*instance), stores: make(map[string]*heldStore)}
		b.devices[id] = entry
	}

	done := entry.removed
	entry.removed = true

	b.mu.Unlock()

	if !done {
		b.nodes.Remove(id)
	}
}

// forget marks one device as gone and stops its node, so the servers above
// mark the printer stale and do not read the last values it reported.
func (b *Bridge) forget(id string) {
	b.coming.Lock()
	defer b.coming.Unlock()

	b.mu.Lock()

	entry, held := b.devices[id]
	if !held || !entry.present {
		b.mu.Unlock()

		return
	}

	entry.present = false
	entry.device.Connected = false
	entry.device.State = nil
	entry.changed = fractal.TimestampOf(b.now())
	entry.leave()
	delete(b.dirty, id)
	delete(b.scans, id)

	b.mu.Unlock()

	b.nodes.Leave(id)
}
