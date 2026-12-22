package fractaltest_test

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/fractaltest"
	"github.com/prusa3d/prusa-connect/sdk/fractal/node"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
)

const (
	zabovreskyID = fractal.NodeID("zabovresky")
	retiredID    = fractal.NodeID("printer-1")
	awayID       = fractal.NodeID("printer-2")
)

// chain is hq, brno and zabovresky one under the other, with two printers
// below zabovresky. Every node keeps a shadow of every interface below it.
type chain struct {
	fabric          *fractaltest.Fabric
	hq, brno, zab   *node.Node
	hqLink, zabLink *fractaltest.Link
	retired, away   *fractaltest.Link
	retiredP, awayP fractal.NodePath
	// kept has the removals each server saved, so a server that restarts
	// reads them again.
	kept map[fractal.NodePath]*keptRemovals
}

// keptRemovals is a node.RemovalStore that outlives the node, as a file does.
type keptRemovals struct {
	mu    sync.Mutex
	saved []fractal.LOS
}

// LoadRemovals returns the removals saved last.
func (k *keptRemovals) LoadRemovals() ([]fractal.LOS, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.saved), nil
}

// SaveRemovals replaces the saved removals.
func (k *keptRemovals) SaveRemovals(removals []fractal.LOS) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.saved = slices.Clone(removals)
	return nil
}

// newChain builds and starts the chain, connects every link and waits until
// the shadow of hq holds both printers.
func newChain(t *testing.T) *chain {
	t.Helper()
	fabric := fractaltest.NewFabric(fractaltest.FabricOptions{Clock: newManualClock(tStartup)})
	c := &chain{fabric: fabric, kept: make(map[fractal.NodePath]*keptRemovals)}
	zabPath := brnoPath + "/" + fractal.NodePath(zabovreskyID)
	link := func(parent fractal.NodePath, id fractal.NodeID) *fractaltest.Link {
		l, err := fabric.Link(parent, id)
		if err != nil {
			t.Fatalf("link %s below %s: %v", id, parent, err)
		}
		return l
	}
	c.hqLink, c.zabLink = link(hqPath, brnoID), link(brnoPath, zabovreskyID)
	c.retired, c.away = link(zabPath, retiredID), link(zabPath, awayID)
	c.retiredP, c.awayP = c.retired.ChildPath(), c.away.ChildPath()

	c.hq = c.build(t, hqPath, childSet{brnoID})
	c.brno = c.build(t, brnoPath, childSet{zabovreskyID})
	c.zab = c.build(t, zabPath, childSet{retiredID, awayID})
	for _, path := range []fractal.NodePath{c.retiredP, c.awayP} {
		printer := c.build(t, path, nil)
		register(t, printer, fractaltest.NewStateOwner(fractal.Props{nozzleTemp: json.RawMessage(`25.0`)}))
	}
	fabric.Start(t.Context())
	t.Cleanup(fabric.Close)
	fabric.ConnectAll(t.Context())
	synctest.Wait()
	for _, path := range []fractal.NodePath{c.retiredP, c.awayP} {
		c.wantStatus(t, path, shadow.StatusOK)
	}
	return c
}

// build builds and starts the node at path, which admits children. The node
// saves its removals in c.kept, and a node built again at path reads them.
func (c *chain) build(t *testing.T, path fractal.NodePath, children childSet) *node.Node {
	t.Helper()
	store, err := shadow.New(shadow.Config{Selection: shadow.Selection{Patterns: []fractal.Pattern{"*"}}})
	if err != nil {
		t.Fatalf("build the shadow of %s: %v", path, err)
	}
	if c.kept[path] == nil {
		c.kept[path] = &keptRemovals{}
	}
	n := newNode(t, node.Config{
		Binding:    c.fabric.Transport(path),
		Admissions: children,
		Shadow:     store,
		Removals:   c.kept[path],
		Path:       path,
	})
	c.fabric.Attach(path, n)
	if startErr := n.Start(t.Context()); startErr != nil {
		t.Fatalf("start %s: %v", path, startErr)
	}
	t.Cleanup(func() { _ = n.Close() })
	return n
}

// restart stops the server at the path of old and starts a new node there,
// which admits children. Each link of that server that was up goes down for
// the restart and comes back after it.
func (c *chain) restart(t *testing.T, old *node.Node, children childSet) *node.Node {
	t.Helper()
	path := old.Path()
	var up []*fractaltest.Link
	for _, l := range c.fabric.Links() {
		if (l.Parent() == path || l.ChildPath() == path) && l.Connected() {
			up = append(up, l)
			l.Cut(t.Context())
		}
	}
	synctest.Wait()
	if err := old.Close(); err != nil {
		t.Fatalf("stop %s: %v", path, err)
	}
	restarted := c.build(t, path, children)
	for _, l := range up {
		l.Restore(t.Context())
	}
	synctest.Wait()
	return restarted
}

// wantStatus checks the status of the printer interface of the node at path in
// the shadow of hq. StatusEmpty means hq does not keep the interface at all.
func (c *chain) wantStatus(t *testing.T, path fractal.NodePath, want shadow.Status) {
	t.Helper()
	got, _, ok := c.hq.Shadow().Status(shadow.Key{Node: path, Interface: printerInterface, Instance: printerInstance})
	if !ok {
		got = shadow.StatusEmpty
	}
	if got != want {
		t.Errorf("the shadow of hq holds %s with the status %s, want %s", path, got, want)
	}
}

// TestARemovalWhileTheLinkWasDownReachesTheTop: zabovresky retires a printer
// while the links above it are down, so the LOS that says so is lost. The
// full state report after each link returns carries the removal again, so hq
// forgets the printer. A printer that only lost its link stays, as stale.
func TestARemovalWhileTheLinkWasDownReachesTheTop(t *testing.T) {
	t.Parallel()
	for name, cut := range map[string]func(c *chain) []*fractaltest.Link{
		"the link to hq":                    func(c *chain) []*fractaltest.Link { return []*fractaltest.Link{c.hqLink} },
		"both links, brno comes back first": func(c *chain) []*fractaltest.Link { return []*fractaltest.Link{c.zabLink, c.hqLink} },
		"both links, hq comes back first":   func(c *chain) []*fractaltest.Link { return []*fractaltest.Link{c.hqLink, c.zabLink} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				c := newChain(t)
				links := cut(c)
				for _, l := range links {
					l.Cut(t.Context())
				}
				c.retired.Cut(t.Context())
				c.zab.ChildRevoked(t.Context(), retiredID)
				c.away.Cut(t.Context())
				synctest.Wait()
				c.wantStatus(t, c.retiredP, shadow.StatusStale)

				for _, l := range links {
					l.Restore(t.Context())
					synctest.Wait()
				}

				c.wantStatus(t, c.retiredP, shadow.StatusEmpty)
				c.wantStatus(t, c.awayP, shadow.StatusStale)
			})
		})
	}
}

// TestARemovalOutlivesARestart: zabovresky retires a printer while a link
// above it is down, and the servers that kept the removal restart before the
// link returns. Each reads the removal it saved, so hq still forgets the
// printer once the link returns.
func TestARemovalOutlivesARestart(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cut     func(c *chain) *fractaltest.Link
		restart func(t *testing.T, c *chain)
	}{
		"the link to brno is down, zabovresky restarts": {
			cut: func(c *chain) *fractaltest.Link { return c.zabLink },
			restart: func(t *testing.T, c *chain) {
				c.zab = c.restart(t, c.zab, childSet{retiredID, awayID})
			},
		},
		"the link to hq is down, brno and zabovresky restart": {
			cut: func(c *chain) *fractaltest.Link { return c.hqLink },
			restart: func(t *testing.T, c *chain) {
				c.zab = c.restart(t, c.zab, childSet{retiredID, awayID})
				c.brno = c.restart(t, c.brno, childSet{zabovreskyID})
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				c := newChain(t)
				down := tc.cut(c)
				down.Cut(t.Context())
				c.retired.Cut(t.Context())
				c.zab.ChildRevoked(t.Context(), retiredID)
				synctest.Wait()
				tc.restart(t, c)
				c.wantStatus(t, c.retiredP, shadow.StatusStale)

				down.Restore(t.Context())
				synctest.Wait()

				c.wantStatus(t, c.retiredP, shadow.StatusEmpty)
				c.wantStatus(t, c.awayP, shadow.StatusOK)
			})
		})
	}
}

// TestANodeThatRejoinedIsNotRemovedAgain: zabovresky removes a printer while
// the link to hq is down, and the printer joins again with the same Node ID.
// The full report after the link returns carries no removal of it, so hq never
// drops the printer, not even for a moment.
func TestANodeThatRejoinedIsNotRemovedAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newChain(t)
		c.hqLink.Cut(t.Context())
		c.retired.Cut(t.Context())
		c.zab.ChildRevoked(t.Context(), retiredID)
		synctest.Wait()
		c.retired.Restore(t.Context())
		synctest.Wait()

		hqTrace := c.hqLink.Watch()
		c.hqLink.Restore(t.Context())
		synctest.Wait()

		for _, got := range hqTrace.Up() {
			if got.Kind == fractal.KindLOS {
				t.Errorf("brno sent hq %s, want no loss message for a printer that joined again", got.Payload)
			}
		}
		c.wantStatus(t, c.retiredP, shadow.StatusOK)
	})
}
