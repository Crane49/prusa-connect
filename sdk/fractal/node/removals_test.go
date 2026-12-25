package node_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/node"
)

// savedRemovals is a node.RemovalStore in memory.
type savedRemovals struct {
	mu    sync.Mutex
	saved []fractal.LOS
	saves int
}

// LoadRemovals returns the removals saved last.
func (s *savedRemovals) LoadRemovals() ([]fractal.LOS, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.saved), nil
}

// SaveRemovals replaces the saved removals.
func (s *savedRemovals) SaveRemovals(removals []fractal.LOS) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = slices.Clone(removals)
	s.saves++
	return nil
}

// TestANodeSendsTheSavedRemovalsAgain: a node starts with removals saved
// before. It sends again the one under its own Node Path when it answers an
// RBR, and drops the one under another path. A node that connects again is
// no longer removed, and the store saves that.
func TestANodeSendsTheSavedRemovalsAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ours := fractal.LOS{Version: fractal.Version, Sender: brnoPath, Child: printerID, Removed: true}
		theirs := fractal.LOS{Version: fractal.Version, Sender: "hq/praha", Child: printerID, Removed: true}
		store := &savedRemovals{saved: []fractal.LOS{theirs, ours}}
		binding := &recordBinding{}
		n, err := node.New(node.Config{
			Binding:    binding,
			Admissions: children{printerID},
			Removals:   store,
			Path:       brnoPath,
		})
		if err != nil {
			t.Fatalf("build the node: %v", err)
		}
		if err = n.Start(t.Context()); err != nil {
			t.Fatalf("start the node: %v", err)
		}
		t.Cleanup(func() { _ = n.Close() })

		n.Deliver(t.Context(), node.Inbound{
			Kind:    fractal.KindRBR,
			Payload: encode(t, fractal.RBR{Version: fractal.Version}),
		})
		synctest.Wait()

		sent := binding.OfKind(fractal.KindLOS)
		if len(sent) != 1 {
			t.Fatalf("the node sent %d LOS, want the one saved under its own path", len(sent))
		}
		var got fractal.LOS
		if err = json.Unmarshal(sent[0].dispatch.Payload, &got); err != nil {
			t.Fatalf("decode the LOS: %v", err)
		}
		if got != ours {
			t.Errorf("the node sent %+v, want %+v", got, ours)
		}

		n.ChildConnected(t.Context(), printerID)
		synctest.Wait()
		if saved, _ := store.LoadRemovals(); len(saved) != 0 {
			t.Errorf("the store holds %+v after the node connected again, want nothing", saved)
		}
	})
}

// TestANodeSendsAgainEveryRemovalOfALongOutage: more removals than a few
// hundred happen while the link above is down. The node sends each again when
// it answers an RBR, so no removed node stays above.
func TestANodeSendsAgainEveryRemovalOfALongOutage(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, brnoPath)
		const removed = 1000
		for i := range removed {
			h.node.ChildRevoked(t.Context(), fractal.NodeID(fmt.Sprintf("printer-%d", i)))
		}
		synctest.Wait()
		h.binding.Reset()

		h.node.Deliver(t.Context(), node.Inbound{
			Kind:    fractal.KindRBR,
			Payload: encode(t, fractal.RBR{Version: fractal.Version}),
		})
		synctest.Wait()

		if sent := len(h.binding.OfKind(fractal.KindLOS)); sent != removed {
			t.Errorf("the node sent %d LOS again, want all %d removals", sent, removed)
		}
	})
}

// TestARemovalPastTheBoundIsForgottenWithAWarning: one removal more than the
// node keeps. The node forgets the oldest, says so at warn, and sends the rest
// again.
func TestARemovalPastTheBoundIsForgottenWithAWarning(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, brnoPath)
		for i := range node.MaxRemovals + 1 {
			h.node.ChildRevoked(t.Context(), fractal.NodeID(fmt.Sprintf("printer-%d", i)))
		}
		synctest.Wait()
		h.binding.Reset()

		h.node.Deliver(t.Context(), node.Inbound{
			Kind:    fractal.KindRBR,
			Payload: encode(t, fractal.RBR{Version: fractal.Version}),
		})
		synctest.Wait()

		sent := h.binding.OfKind(fractal.KindLOS)
		if len(sent) != node.MaxRemovals {
			t.Fatalf("the node sent %d LOS again, want %d", len(sent), node.MaxRemovals)
		}
		var first fractal.LOS
		if err := json.Unmarshal(sent[0].dispatch.Payload, &first); err != nil {
			t.Fatalf("decode the LOS: %v", err)
		}
		if first.Child != "printer-1" {
			t.Errorf("the oldest LOS sent again removes %s, want printer-1", first.Child)
		}
		warned := h.log.Levels("the node keeps too many removals of nodes below and forgot the oldest, " +
			"so a node above that missed it keeps the removed node")
		if !slices.Equal(warned, []slog.Level{slog.LevelWarn}) {
			t.Errorf("the node logged the forgotten removal at %v, want one warning", warned)
		}
	})
}

// Saves returns how many times the removals were saved.
func (s *savedRemovals) Saves() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saves
}

// TestARemovalHeldAlreadyIsNotSavedAgain: a node below sends again a removal
// this node holds, as it does on every RBR. The node forwards it and writes
// nothing to its store.
func TestARemovalHeldAlreadyIsNotSavedAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		store := &savedRemovals{}
		binding := &recordBinding{}
		n, err := node.New(node.Config{
			Binding:    binding,
			Admissions: children{printerID},
			Removals:   store,
			Path:       brnoPath,
		})
		if err != nil {
			t.Fatalf("build the node: %v", err)
		}
		if err = n.Start(t.Context()); err != nil {
			t.Fatalf("start the node: %v", err)
		}
		t.Cleanup(func() { _ = n.Close() })

		removal := encode(t, fractal.LOS{
			Version: fractal.Version, Sender: printerPath, Child: "extruder-1", Removed: true,
		})
		for range 2 {
			n.Deliver(t.Context(), node.Inbound{Kind: fractal.KindLOS, Payload: removal, From: printerID})
		}
		synctest.Wait()

		if forwarded := len(binding.OfKind(fractal.KindLOS)); forwarded != 2 {
			t.Errorf("the node forwarded %d LOS, want both", forwarded)
		}
		if saves := store.Saves(); saves != 1 {
			t.Errorf("the node saved the removals %d times, want once", saves)
		}
	})
}
