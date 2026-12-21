package natsbind_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/prusa3d/fractal-link/natsbind"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/fractaltest"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
)

// TestANodeInTheMiddleComesBackWithWhatItHeld restarts brno, a node between hq
// and printer-1, while printer-1 is disconnected. After the restart brno still
// has printer-1 as admitted, its Node Path, and the stream with the method
// invocations for printer-1. printer-1 then receives them in order
// (fractal-nats.md, Provisioning the Link).
func TestANodeInTheMiddleComesBackWithWhatItHeld(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	hqCfg, hqLeaf := baseConfig(t, nodeOptions{id: "hq", accepts: true})
	toBrno := newProxy(t, fmt.Sprintf("127.0.0.1:%d", hqLeaf))
	hqCfg.AdvertisedLeafRemote = "nats://" + toBrno.Addr()
	toBrno.Open()
	startNode(ctx, t, hqCfg)

	brnoCfg, brnoLeaf := baseConfig(t, nodeOptions{
		id: "brno", accepts: true, parent: hqCfg.ClientListen, dataDir: t.TempDir(),
	})
	toPrinter := newProxy(t, fmt.Sprintf("127.0.0.1:%d", brnoLeaf))
	brnoCfg.AdvertisedLeafRemote = "nats://" + toPrinter.Addr()
	toPrinter.Open()
	brno := startNode(ctx, t, brnoCfg)

	printerCfg, _ := baseConfig(t, nodeOptions{id: "printer-1", parent: brnoCfg.ClientListen})
	printer := startNode(ctx, t, printerCfg)
	waitUntil(t, "brno to see printer-1 as connected", func() bool { return len(brno.engine.Connected()) >= 1 })

	toPrinter.Cut()
	waitUntil(t, "brno to see printer-1 as lost", func() bool { return len(brno.engine.Lost()) == 1 })

	ids := []fractal.RPCID{"one", "two", "three"}
	for _, id := range ids {
		send(t, brno, fractalnode.Dispatch{
			Kind: fractal.KindRPC, Payload: rpcPayload(t, id), Child: "printer-1", ID: id,
		})
	}

	if err := brno.binding.Close(); err != nil {
		t.Fatalf("close brno: %v", err)
	}
	again := startNode(ctx, t, brnoCfg)
	if !again.binding.Admitted("printer-1") {
		t.Fatal("after the restart brno does not have printer-1 as admitted")
	}
	if got := again.binding.Path(); got != "hq/brno" {
		t.Errorf("the Path of brno after the restart is %q, want hq/brno", got)
	}

	toPrinter.Open()
	awaitKind(t, printer, fractal.KindRPC, len(ids))
	for i, m := range onlyKind(printer, fractal.KindRPC) {
		if want := string(rpcPayload(t, ids[i])); string(m) != want {
			t.Errorf("invocation %d is %s, want %s", i, m, want)
		}
	}
}

// TestTheRemovalsOutliveARestart: the removals brno saved are in its data
// directory, so brno built again on it reads them, oldest first.
func TestTheRemovalsOutliveARestart(t *testing.T) {
	t.Parallel()
	cfg, _ := baseConfig(t, nodeOptions{id: "brno", accepts: true})
	first, err := natsbind.New(t.Context(), cfg, fractaltest.NewRecorder(true))
	if err != nil {
		t.Fatalf("build brno: %v", err)
	}
	if saved, loadErr := first.LoadRemovals(); loadErr != nil || len(saved) != 0 {
		t.Fatalf("a new brno read %v, %v, want no removal", saved, loadErr)
	}
	kept := []fractal.LOS{
		{Version: fractal.Version, Sender: "hq/brno", Child: "printer-1", Removed: true},
		{Version: fractal.Version, Sender: "hq/brno/zabovresky", Child: "printer-2", Removed: true},
	}
	if err = first.SaveRemovals(kept); err != nil {
		t.Fatalf("save the removals: %v", err)
	}
	_ = first.Close() // brno never ran, so closing it has nothing to report

	again, err := natsbind.New(t.Context(), cfg, fractaltest.NewRecorder(true))
	if err != nil {
		t.Fatalf("build brno again: %v", err)
	}
	t.Cleanup(func() { _ = again.Close() })
	got, err := again.LoadRemovals()
	if err != nil || !slices.Equal(got, kept) {
		t.Errorf("brno read %v, %v after the restart, want %v", got, err, kept)
	}
}

// TestAnUnreadableRemovalsFileIsMovedAside: brno cannot decode its removals,
// so it reads none and keeps the file aside, where the next save does not
// write over it.
func TestAnUnreadableRemovalsFileIsMovedAside(t *testing.T) {
	t.Parallel()
	cfg, _ := baseConfig(t, nodeOptions{id: "brno", accepts: true})
	broken := []byte(`[{"version":`)
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "removals.json"), broken, 0o600); err != nil {
		t.Fatalf("write the removals: %v", err)
	}
	brno, err := natsbind.New(t.Context(), cfg, fractaltest.NewRecorder(true))
	if err != nil {
		t.Fatalf("build brno: %v", err)
	}
	t.Cleanup(func() { _ = brno.Close() })
	if saved, loadErr := brno.LoadRemovals(); loadErr == nil || len(saved) != 0 {
		t.Fatalf("brno read %v, %v, want no removal and an error", saved, loadErr)
	}
	if err = brno.SaveRemovals(nil); err != nil {
		t.Fatalf("save the removals: %v", err)
	}
	aside, err := os.ReadFile(filepath.Join(cfg.DataDir, "removals.json.unreadable"))
	if err != nil || !bytes.Equal(aside, broken) {
		t.Errorf("the file aside holds %q, %v, want %q", aside, err, broken)
	}
}
