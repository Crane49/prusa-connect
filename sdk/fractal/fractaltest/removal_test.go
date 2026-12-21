package fractaltest_test

import (
	"encoding/json"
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
}

// newChain builds and starts the chain, connects every link and waits until
// the shadow of hq holds both printers.
func newChain(t *testing.T) *chain {
	t.Helper()
	fabric := fractaltest.NewFabric(fractaltest.FabricOptions{Clock: newManualClock(tStartup)})
	c := &chain{fabric: fabric}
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

	build := func(path fractal.NodePath, children childSet) *node.Node {
		store, err := shadow.New(shadow.Config{Selection: shadow.Selection{Patterns: []fractal.Pattern{"*"}}})
		if err != nil {
			t.Fatalf("build the shadow of %s: %v", path, err)
		}
		n := newNode(t, node.Config{
			Binding:    fabric.Transport(path),
			Admissions: children,
			Shadow:     store,
			Path:       path,
		})
		fabric.Attach(path, n)
		if startErr := n.Start(t.Context()); startErr != nil {
			t.Fatalf("start %s: %v", path, startErr)
		}
		t.Cleanup(func() { _ = n.Close() })
		return n
	}
	c.hq = build(hqPath, childSet{brnoID})
	c.brno = build(brnoPath, childSet{zabovreskyID})
	c.zab = build(zabPath, childSet{retiredID, awayID})
	for _, path := range []fractal.NodePath{c.retiredP, c.awayP} {
		printer := build(path, nil)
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
