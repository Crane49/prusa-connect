package natsbind_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/prusa3d/fractal-link/natsbind"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/join"
)

// The files of the data directory the core keeps when a server leaves its
// network (ADR-20261222-34r rule 20).
var keptByALeave = map[string]bool{"identity.nk": true, "files-shares.json": true, "revocations.json": true}

// TestARevocationOutlivesALeave clears the data directory as the core does and
// starts the node again. The revoked node asks to join with the key it had, and
// so does another machine under its name. Both are denied as revoked, though
// this node admits every new one.
func TestARevocationOutlivesALeave(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	aboveCfg, _ := baseConfig(t, nodeOptions{id: "hq", accepts: true, dataDir: t.TempDir()})
	hq := startNode(ctx, t, aboveCfg)
	belowCfg, _ := baseConfig(t, nodeOptions{id: "printer-1", parent: aboveCfg.ClientListen, dataDir: t.TempDir()})
	below := startNode(ctx, t, belowCfg)
	waitUntil(t, "hq to see printer-1", func() bool { return len(hq.engine.Connected()) == 1 })
	if err := hq.binding.Revoke(ctx, "printer-1"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	for name, one := range map[string]*node{"printer-1": below, "hq": hq} {
		if err := one.binding.Close(); err != nil {
			t.Fatalf("close %s: %v", name, err)
		}
	}

	clearAsALeave(t, aboveCfg.DataDir)
	// printer-1 leaves too, so it asks with a new join and its old key.
	clearAsALeave(t, belowCfg.DataDir)

	hq = startNode(ctx, t, aboveCfg)
	nodes := hq.binding.Status().Nodes
	if len(nodes) != 1 || nodes[0].ID != "printer-1" || nodes[0].Admission != natsbind.AdmissionRevoked {
		t.Fatalf("Status.Nodes is %v after the leave, want printer-1 revoked", nodes)
	}

	strangerCfg, _ := baseConfig(t, nodeOptions{id: "printer-1", parent: aboveCfg.ClientListen})
	for name, cfg := range map[string]natsbind.Config{"with its key": belowCfg, "with another key": strangerCfg} {
		asking := buildNode(ctx, t, cfg)
		if err := asking.binding.Join(ctx); codeOf(err) != fractal.CodeJoinRevoked {
			t.Errorf("printer-1 %s: the join answered %v, want %s", name, err, fractal.CodeJoinRevoked)
		}
		up := asking.binding.Status().Uplink
		if up.State != natsbind.UplinkDenied || up.Code != fractal.CodeJoinRevoked {
			t.Errorf("printer-1 %s: the uplink is %+v, want a denial as revoked", name, up)
		}
	}
	if linked := hq.engine.Connected(); len(linked) != 0 {
		t.Errorf("hq is linked to %v, want nobody", linked)
	}
}

// TestRevocationsOfAnEarlierReleaseAreKept starts a node over an admissions
// file with a revoked record and no file of revocations, which is what a
// release without that file wrote.
func TestRevocationsOfAnEarlierReleaseAreKept(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	written, err := json.Marshal(map[string]any{"format": 1, "admissions": []join.Admission{
		{NodeID: "printer-1", Identity: "UOLD", Revoked: true},
	}})
	if err != nil {
		t.Fatalf("encode the admissions: %v", err)
	}
	if err = os.WriteFile(filepath.Join(dir, "admissions.json"), written, 0o600); err != nil {
		t.Fatalf("write the admissions: %v", err)
	}

	cfg, _ := baseConfig(t, nodeOptions{id: "hq", accepts: true, dataDir: dir})
	if err = startNode(ctx, t, cfg).binding.Close(); err != nil {
		t.Fatalf("close hq: %v", err)
	}
	clearAsALeave(t, dir)

	nodes := startNode(ctx, t, cfg).binding.Status().Nodes
	if len(nodes) != 1 || nodes[0].Admission != natsbind.AdmissionRevoked {
		t.Fatalf("Status.Nodes is %v, want printer-1 revoked", nodes)
	}
}

// clearAsALeave deletes what the core deletes when a server leaves.
func clearAsALeave(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read the data directory: %v", err)
	}
	for _, entry := range entries {
		if keptByALeave[entry.Name()] {
			continue
		}
		if err = os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			t.Fatalf("clear the data directory: %v", err)
		}
	}
}
