package app

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/config"
	"github.com/prusa3d/prusa-connect/internal/app/moduledeps"
	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/linkapi"
)

// controlled is a server that joined hq, where hq controls the printer p-1.
func controlled(t *testing.T) (*linkBench, string) {
	t.Helper()

	bench := aLinkBench(t, "")
	bench.printer(t, "p-1")

	above := bench.joined(t, func(r *httpapi.LinkJoin) { r.ParentAccess = httpapi.LinkParentAll })
	bench.answers(t, below(above, "hq/brno"))
	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-1"))

	return bench, above
}

// recorded reports whether the overlay holds a record of a join.
func (b *linkBench) recorded(t *testing.T) bool {
	t.Helper()

	_, held, err := b.deployment.store.LinkParent()
	require.NoError(t, err)

	return held
}

// TestAnotherServerAboveGetsNoControl holds ADR-20261222-34r rule 26: the
// grants stand for one address and one name, and put-resource can change both
// under them.
func TestAnotherServerAboveGetsNoControl(t *testing.T) {
	t.Parallel()

	for name, moved := range map[string]func(above string) linkapi.Status{
		"another address with the same name": func(string) linkapi.Status { return below("tls://elsewhere:4222", "hq/brno") },
		"the same address with another name": func(above string) linkapi.Status { return below(above, "centre/brno") },
		"another address before it connects": func(string) linkapi.Status {
			return linkapi.Status{NodeID: "brno", NodePath: "hq/brno", PublicKey: "UKEY", Uplink: &linkapi.Uplink{
				Address: "tls://elsewhere:4222", State: linkapi.UplinkJoining,
			}}
		},
		"no server above": func(string) linkapi.Status {
			return linkapi.Status{NodeID: "brno", NodePath: "brno", PublicKey: "UKEY"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench, above := controlled(t)
			parents := bench.links.setup.parents

			bench.answers(t, moved(above))
			require.NoError(t, parents.settle(t.Context()))
			require.False(t, bench.mayControl(t, "hq", "p-1"), "the grant outlived the join")

			bench.printer(t, "p-later")
			require.NoError(t, parents.settle(t.Context()))

			for _, node := range []string{"hq", "centre"} {
				require.False(t, bench.mayControl(t, node, "p-later"), "a server nobody chose controls a printer")
			}

			bench.answers(t, below(above, "hq/brno"))
			require.NoError(t, parents.settle(t.Context()))
			require.False(t, bench.mayControl(t, "hq", "p-1"), "control came back without a person")
		})
	}
}

// TestALinkThatDoesNotAnswerKeepsItsGrants: a restart of the module says
// nothing about the server above.
func TestALinkThatDoesNotAnswerKeepsItsGrants(t *testing.T) {
	t.Parallel()

	bench, above := controlled(t)

	bench.plane.links.mu.Lock()
	clear(bench.plane.links.running)
	bench.plane.links.mu.Unlock()

	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-1"))

	bench.answers(t, linkapi.Status{NodeID: "brno", NodePath: "hq/brno", PublicKey: "UKEY", Uplink: &linkapi.Uplink{
		Address: above, State: linkapi.UplinkLost,
	}})
	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-1"))

	// A module answers with an empty status until its transport reports.
	bench.answers(t, linkapi.Status{})
	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-1"), "a module that just started took the control back")

	held, _, err := bench.deployment.store.LinkParent()
	require.NoError(t, err)
	require.Equal(t, above, held.Address, "the choice of the join is forgotten")
}

// TestALinkThatJustStartedIsNotChanged holds rules 16, 19 and 22 before the
// first report of the module: its empty status names no server below, and one
// can be there.
func TestALinkThatJustStartedIsNotChanged(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal

	_, err := bench.links.AcceptLinks(t.Context(), who, "fractal",
		httpapi.LinkAccept{Address: "hq.example", AskFirst: new(false)}, false)
	require.NoError(t, err)

	above := bench.joined(t, nil)
	bench.answers(t, below(above, "hq/brno"))

	admissions := filepath.Join(bench.dataDir(), "admissions.json")
	require.NoError(t, os.MkdirAll(bench.dataDir(), 0o750))
	require.NoError(t, os.WriteFile(admissions, []byte("{}"), 0o600))

	bench.answers(t, linkapi.Status{})

	before := bench.settings(t)
	address, signer := aParent(t)
	cleartext := httpapi.LinkAccept{Address: "hq.example"}
	cleartext.TLS, cleartext.AcceptCleartext = httpapi.LinkTLSOff, true

	for _, dryRun := range []bool{true, false} {
		_, err = bench.links.LeaveLink(t.Context(), who, "fractal", dryRun)
		requireCode(t, err, httpfault.CodeLinkNotAnswering())

		_, err = bench.links.JoinLink(t.Context(), who, "fractal", httpapi.LinkJoin{
			Address: address, Name: "praha", ReplacePlace: true, Fingerprint: certificateFingerprint(signer),
		}, dryRun)
		requireCode(t, err, httpfault.CodeLinkNotAnswering())
	}

	bench.put(t, func(settings map[string]any) { delete(settings, linkSettingJoin) })
	bench.answers(t, linkapi.Status{})

	for _, dryRun := range []bool{true, false} {
		_, err = bench.links.AcceptLinks(t.Context(), who, "fractal", cleartext, dryRun)
		requireCode(t, err, httpfault.CodeLinkNotAnswering())
	}

	delete(before, linkSettingJoin)
	require.Equal(t, before, bench.settings(t))
	require.FileExists(t, admissions, "the admissions of the servers below are gone")
}

// TestALeaveTakesControlBackWithoutAJoin: a person can remove the join block or
// the module without a leave, and the leave that follows still ends the
// control.
func TestALeaveTakesControlBackWithoutAJoin(t *testing.T) {
	t.Parallel()

	for name, removed := range map[string]func(*testing.T, *linkBench){
		"no join block": func(t *testing.T, b *linkBench) {
			t.Helper()
			b.put(t, func(settings map[string]any) { delete(settings, linkSettingJoin) })
			b.answers(t, linkapi.Status{NodeID: "brno", NodePath: "brno", PublicKey: "UKEY"})
		},
		"no module": func(t *testing.T, b *linkBench) {
			t.Helper()
			require.NoError(t, b.deployment.store.Delete(t.Context(), b.deployment.principal, fractalLink(t),
				httpapi.Precondition{IfMatchAny: true}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench, _ := controlled(t)
			removed(t, bench)

			_, err := bench.links.LeaveLink(t.Context(), bench.deployment.principal, "fractal", true)
			require.NoError(t, err)
			require.True(t, bench.mayControl(t, "hq", "p-1"), "a dry run took a grant back")
			require.True(t, bench.recorded(t))

			_, err = bench.links.LeaveLink(t.Context(), bench.deployment.principal, "fractal", false)
			require.NoError(t, err)
			require.False(t, bench.mayControl(t, "hq", "p-1"), "the grant outlived the leave")
			require.False(t, bench.recorded(t))
		})
	}
}

// stubbornGraph takes no grant back while refuses is set.
type stubbornGraph struct {
	*authz.Store

	refuses bool
}

func (g *stubbornGraph) WithdrawNodeControl(ctx context.Context, device string, node authz.Subject) error {
	if g.refuses {
		return os.ErrPermission
	}

	return g.Store.WithdrawNodeControl(ctx, device, node)
}

// TestAGrantThatCannotBeTakenBackIsTriedAgain: the list of the grants is in the
// record until every one of them is gone.
func TestAGrantThatCannotBeTakenBackIsTriedAgain(t *testing.T) {
	t.Parallel()

	bench, _ := controlled(t)
	bench.printer(t, "p-gone")

	parents := bench.links.setup.parents
	require.NoError(t, parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-gone"))

	graph := &stubbornGraph{Store: bench.graph, refuses: true}
	parents.graph = graph

	_, err := bench.links.LeaveLink(t.Context(), bench.deployment.principal, "fractal", false)
	require.NoError(t, err, "a leave waits for the graph")
	require.True(t, bench.mayControl(t, "hq", "p-1"))
	require.True(t, bench.recorded(t), "nothing remembers the grant that is left")

	bench.answers(t, linkapi.Status{NodeID: "brno", NodePath: "brno", PublicKey: "UKEY"})
	bench.printer(t, "p-later")
	require.NoError(t, parents.settle(t.Context()))
	require.False(t, bench.mayControl(t, "hq", "p-later"), "the join is still in force after the leave")

	// A removed printer took its grants with it.
	require.NoError(t, bench.graph.RemoveDevice(t.Context(), "p-gone"))

	graph.refuses = false

	require.NoError(t, parents.settle(t.Context()))
	require.False(t, bench.mayControl(t, "hq", "p-1"), "the grant was not taken back later")
	require.False(t, bench.recorded(t), "a removed printer keeps the record")
}

// admissionsOf is a file of admissions as the module writes it.
func admissionsOf(nodes ...string) string {
	records := make([]string, 0, len(nodes))
	for _, node := range nodes {
		records = append(records, `{"nodeId":"`+node+`","identity":"UKEY","revoked":true}`)
	}

	return `{"format":1,"admissions":[` + strings.Join(records, ",") + `]}`
}

// revoked is a server that revoked zabovresky, with what its module keeps.
func revoked(t *testing.T, files map[string]string) *linkBench {
	t.Helper()

	bench := aLinkBench(t, "")
	_, err := bench.links.AcceptLinks(t.Context(), bench.deployment.principal, "fractal",
		httpapi.LinkAccept{Address: "hq.example", AskFirst: new(false)}, false)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(bench.dataDir(), 0o750))

	above := bench.joined(t, nil)

	require.NoError(t, os.MkdirAll(bench.dataDir(), 0o750))

	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(bench.dataDir(), name), []byte(content), 0o600))
	}

	bench.answers(t, below(above, "hq/brno", linkapi.Node{ID: "zabovresky", Admission: linkapi.AdmissionRevoked}))

	return bench
}

// TestALeaveKeepsTheRevocations holds rule 20: the module still accepts servers
// after a leave, so it has to know which ones a person revoked. The module side
// is TestARevocationOutlivesALeave in packages/fractal.
func TestALeaveKeepsTheRevocations(t *testing.T) {
	t.Parallel()

	bench := revoked(t, map[string]string{
		"admissions.json": admissionsOf("lisen", "zabovresky"), "revocations.json": admissionsOf("lisen", "zabovresky"),
	})

	_, err := bench.links.LeaveLink(t.Context(), bench.deployment.principal, "fractal", false)
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(bench.dataDir(), "revocations.json"))
	require.NoFileExists(t, filepath.Join(bench.dataDir(), "admissions.json"))
	require.NotEmpty(t, linkSetting[string](bench.settings(t), linkSettingAdvertise))
}

// TestARevocationTheModuleDidNotKeepStopsALeave: a module of an earlier release
// writes a revocation beside the admissions alone. A newer one can have run
// here before it and left a file that does not name the server.
func TestARevocationTheModuleDidNotKeepStopsALeave(t *testing.T) {
	t.Parallel()

	for name, files := range map[string]map[string]string{
		"no file of revocations": {"admissions.json": admissionsOf("zabovresky")},
		"a file without this server": {
			"admissions.json": admissionsOf("zabovresky"), "revocations.json": admissionsOf("lisen", "zabovresky-2"),
		},
		"the name of this server under another member": {
			"admissions.json":  admissionsOf("zabovresky"),
			"revocations.json": `{"format":1,"admissions":[{"nodeId":"lisen","identity":"zabovresky","revoked":true}]}`,
		},
		"an admission that is not revoked": {
			"admissions.json":  admissionsOf("zabovresky"),
			"revocations.json": `{"format":1,"admissions":[{"nodeId":"zabovresky","identity":"UKEY"}]}`,
		},
		"a file that cannot be read": {
			"admissions.json": admissionsOf("zabovresky"), "revocations.json": `{"admissions":["zabovresky"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench := revoked(t, files)
			request, signer := anOpenParent(t)
			request.ReplacePlace, request.Fingerprint = true, certificateFingerprint(signer)

			for _, dryRun := range []bool{true, false} {
				_, err := bench.links.LeaveLink(t.Context(), bench.deployment.principal, "fractal", dryRun)
				requireCode(t, err, httpfault.CodeLinkRevocationsNotKept())

				_, err = bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", request, dryRun)
				requireCode(t, err, httpfault.CodeLinkRevocationsNotKept())
			}

			require.FileExists(t, filepath.Join(bench.dataDir(), "admissions.json"))
		})
	}
}

// TestTheLinkCertificatesAreBesideTheOverlay holds rule 17: the folder of the
// configuration file can be a read-only mount.
func TestTheLinkCertificatesAreBesideTheOverlay(t *testing.T) {
	t.Parallel()

	state := t.TempDir()
	bench := aLinkBenchOver(t, "", func(core *config.Core) { core.Overlay = filepath.Join(state, "resources.json") })
	who := bench.deployment.principal
	accept := httpapi.LinkAccept{Address: "hq.example"}

	_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", accept, false)
	require.NoError(t, err)

	settings := bench.settings(t)
	require.Equal(t, filepath.Join(state, "certs", "link", "link.crt"),
		linkSetting[string](settings, linkSettingCertificate))
	require.FileExists(t, linkSetting[string](settings, linkSettingCertificate))

	bench = aLinkBench(t, "")
	folder := filepath.Dir(bench.links.setup.core.Overlay)
	require.NoError(t, os.MkdirAll(folder, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "certs"), nil, 0o600))

	before := bench.files(t)

	for _, dryRun := range []bool{true, false} {
		_, err = bench.links.AcceptLinks(t.Context(), who, "fractal", accept, dryRun)
		requireCode(t, err, httpfault.CodeLinkFolderNotWritable())
	}

	require.Equal(t, before, bench.files(t))
}

// during runs once while the operation looks at the server above.
func (b *linkBench) during(once func()) {
	dial := (&net.Dialer{}).DialContext

	b.links.setup.probe.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		if once != nil {
			once()
			once = nil
		}

		return dial(ctx, network, address)
	}
}

// TestAJoinDoesNotActOnWhatItReadBeforeTheProbe holds rule 28.
func TestAJoinDoesNotActOnWhatItReadBeforeTheProbe(t *testing.T) {
	t.Parallel()

	address, signer := aParent(t)
	join := func(bench *linkBench) error {
		_, err := bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", httpapi.LinkJoin{
			Address: address, Name: "praha", Fingerprint: certificateFingerprint(signer), ReplacePlace: true,
		}, false)

		return err
	}

	start := func() (*linkBench, string, string) {
		bench := aLinkBench(t, "")
		above := bench.joined(t, nil)
		bench.answers(t, below(above, "hq/brno"))

		grant := filepath.Join(bench.dataDir(), "grant.json")
		require.NoError(t, os.MkdirAll(bench.dataDir(), 0o750))
		require.NoError(t, os.WriteFile(grant, []byte("{}"), 0o600))

		return bench, above, grant
	}

	bench, above, grant := start()
	bench.during(func() {
		bench.answers(t, below(above, "hq/brno", linkapi.Node{ID: "zabovresky", Admission: linkapi.AdmissionAdmitted}))
	})
	requireCode(t, join(bench), httpfault.CodeLinkHasServersBelow())
	require.FileExists(t, grant, "the admission of a server approved meanwhile was deleted")
	require.Equal(t, "brno", linkSetting[string](bench.settings(t), linkSettingNodeID))

	bench, above, grant = start()
	bench.during(func() {
		bench.answers(t, below(above, "hq/brno", linkapi.Node{ID: "zabovresky", Admission: linkapi.AdmissionRevoked}))
	})
	requireCode(t, join(bench), httpfault.CodeLinkRevocationsNotKept())
	require.FileExists(t, grant, "a revocation made meanwhile was deleted")

	bench, _, grant = start()
	bench.during(func() {
		bench.put(t, func(settings map[string]any) { settings["shadow"] = map[string]any{"patterns": []any{"mine"}} })
	})
	requireCode(t, join(bench), httpfault.CodeLinkChanged())
	require.FileExists(t, grant)
	require.Equal(t, []any{"mine"}, linkSetting[[]any](bench.settings(t), linkSettingShadow),
		"the change of another person was overwritten")

	// A write of something else moves the version of the configuration too.
	bench, _, _ = start()
	bench.during(func() { require.NoError(t, bench.deployment.store.RecordMarketplaceEnabled(true)) })
	require.NoError(t, join(bench))
	require.Equal(t, "praha", linkSetting[string](bench.settings(t), linkSettingNodeID))

	enabled, _, err := bench.deployment.store.MarketplaceEnabled()
	require.NoError(t, err)
	require.True(t, enabled)
}

// TestARepeatedAcceptKeepsWhatItLeavesOut holds rules 9 and 19.
func TestARepeatedAcceptKeepsWhatItLeavesOut(t *testing.T) {
	t.Parallel()

	made, certifyErr := linkAuthority{folder: t.TempDir(), now: time.Now}.certify([]string{"hq.example", "0.0.0.0"})
	require.NoError(t, certifyErr)

	off := httpapi.LinkAccept{Address: "hq.example", AskFirst: new(false)}
	off.TLS, off.AcceptCleartext = httpapi.LinkTLSOff, true

	files := httpapi.LinkAccept{Address: "hq.example", AskFirst: new(false)}
	files.TLS, files.TLSFiles = httpapi.LinkTLSFiles, &httpapi.LinkTLSFilePaths{
		Certificate: made.Certificate, Key: made.Key, Authority: made.Authorities[0],
	}

	auto := httpapi.LinkAccept{Address: "hq.example", AskFirst: new(false)}

	for name, first := range map[string]httpapi.LinkAccept{"off": off, "files": files, "auto": auto} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench := aLinkBench(t, "")
			who := bench.deployment.principal

			_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", first, false)
			require.NoError(t, err)

			before := bench.settings(t)
			hq := linkapi.Status{NodeID: "hq", NodePath: "hq", PublicKey: "UKEY", Accepting: true}
			hq.Nodes = []linkapi.Node{{ID: "brno", Admission: linkapi.AdmissionAdmitted}}
			bench.answers(t, hq)

			_, err = bench.links.AcceptLinks(
				t.Context(),
				who,
				"fractal",
				httpapi.LinkAccept{Address: "hq.example"},
				false,
			)
			require.NoError(t, err)
			require.Equal(t, before, bench.settings(t), "a repeated accept changed what it left out")

			changed := auto
			changed.TLS = httpapi.LinkTLSAuto

			if name == "auto" {
				changed = off
			}

			for _, dryRun := range []bool{true, false} {
				_, err = bench.links.AcceptLinks(t.Context(), who, "fractal", changed, dryRun)
				requireCode(t, err, httpfault.CodeLinkEncryptionInUse())
				require.ErrorContains(t, err, "brno", "the refusal does not name who would be disconnected")
			}

			require.Equal(t, before, bench.settings(t))

			hq.Nodes = nil
			bench.answers(t, hq)

			_, err = bench.links.AcceptLinks(t.Context(), who, "fractal", changed, false)
			require.NoError(t, err, "a server with none below cannot change its encryption")
		})
	}
}

// TestARepeatedJoinKeepsWhatItLeavesOut is the same for a join that is sent
// again to the same server, as after a refusal there.
func TestARepeatedJoinKeepsWhatItLeavesOut(t *testing.T) {
	t.Parallel()

	plain := parentServer(t, joinPortGreeting, nil)
	bench := aLinkBench(t, "")
	bench.printer(t, "p-1")
	bench.joined(t, func(r *httpapi.LinkJoin) {
		r.Address, r.Fingerprint, r.TLS, r.AcceptCleartext = plain, "", httpapi.LinkTLSOff, true
		r.ParentAccess = httpapi.LinkParentAll
	})

	before, _, err := bench.deployment.store.LinkParent()
	require.NoError(t, err)

	again := httpapi.LinkJoin{Address: plain, Name: "brno-2"}
	link, err := bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", again, false)
	require.NoError(t, err)
	require.Equal(t, httpapi.LinkParentAll, link.Procedure.ParentAccess)
	require.Equal(t, "nats://"+plain, linkSetting[string](bench.settings(t), linkSettingJoinAddress))

	after, _, err := bench.deployment.store.LinkParent()
	require.NoError(t, err)
	require.Equal(t, before, after)

	again.Address = parentServer(t, joinPortGreeting, nil)
	link, err = bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", again, false)
	require.NoError(t, err)
	require.Equal(t, httpapi.LinkParentView, link.Procedure.ParentAccess, "another server got what this one was given")
}

// TestADryRunMakesTheChecksOfTheInstall holds rule 2 for a server with no
// module.
func TestADryRunMakesTheChecksOfTheInstall(t *testing.T) {
	t.Parallel()

	accept := func(bench *linkBench, dryRun bool) error {
		_, err := bench.links.AcceptLinks(t.Context(), bench.deployment.principal, "fractal",
			httpapi.LinkAccept{Address: "hq.example"}, dryRun)

		return err
	}

	for name, one := range map[string]struct {
		change func(*testing.T, *config.Core)
		code   fault.Code
	}{
		"a file that does not match its checksum": {
			change: func(t *testing.T, core *config.Core) {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(core.ModulesLocal[fractalModule], checksumsName),
					[]byte(strings.Repeat("0", 64)+"  "+manifestName+"\n"), 0o600))
			},
			code: httpfault.CodeRequestInvalid(),
		},
		"a modules folder that takes no file": {
			change: func(t *testing.T, core *config.Core) {
				t.Helper()

				if runtime.GOOS == "windows" || os.Geteuid() == 0 {
					t.Skip("the mode of a folder stops no write here")
				}

				core.Modules = t.TempDir()
				require.NoError(t, os.Chmod(core.Modules, 0o500))
			},
			code: httpfault.CodeModuleInstallFailed(),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench := aLinkBenchOver(t, "", func(core *config.Core) { one.change(t, core) })
			before := bench.files(t)

			for _, dryRun := range []bool{true, false} {
				requireCode(t, accept(bench, dryRun), one.code)
			}

			require.Equal(t, before, bench.files(t), "a refused accept changed a file")
		})
	}
}

// TestADryRunSaysWhatTheModuleAsksFor holds rule 4: an accept and a join grant
// everything the module asks for, so a dry run that would install it lists
// that. The link of a server that has the module lists nothing.
func TestADryRunSaysWhatTheModuleAsksFor(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	accept := httpapi.LinkAccept{Address: "hq.example"}
	join, _ := anOpenParent(t)

	planned := func() map[string]*httpapi.LinkInstall {
		accepted, err := bench.links.AcceptLinks(t.Context(), who, "fractal", accept, true)
		require.NoError(t, err)

		joined, err := bench.links.JoinLink(t.Context(), who, "fractal", join, true)
		require.NoError(t, err)

		left, err := bench.links.LeaveLink(t.Context(), who, "fractal", true)
		require.NoError(t, err)
		require.Nil(t, left.Procedure.Install, "a leave installs nothing")

		return map[string]*httpapi.LinkInstall{"accept": accepted.Procedure.Install, "join": joined.Procedure.Install}
	}

	for operation, install := range planned() {
		answered, err := json.Marshal(install)
		require.NoError(t, err)
		require.JSONEq(t, `{
			"module": "github.com/prusa3d/fractal-link",
			"version": "1.0.0",
			"requests": {
				"permissions": ["observe", "operate", "read_storage"],
				"listen": [{
					"name": "files", "network": "tcp", "port": 8443,
					"why": "the servers below fetch the files this server shares over HTTPS"
				}],
				"data": true
			}
		}`, string(answered), operation)
	}

	require.Nil(t, bench.report(t).Install, "get-link says it would install")

	made, err := bench.links.AcceptLinks(t.Context(), who, "fractal", accept, false)
	require.NoError(t, err)
	require.Nil(t, made.Procedure.Install)

	for operation, install := range planned() {
		require.Nil(t, install, "%s of a server that has the module", operation)
	}
}

// TestAFailedInstallRecordsNoJoin: the lock file is the last write of an
// install, so a directory in its place fails it there.
func TestAFailedInstallRecordsNoJoin(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	lock := moduledeps.LockPath(bench.links.setup.core.Overlay)
	require.NoError(t, os.MkdirAll(filepath.Join(lock, "in-the-way"), 0o750))

	address, signer := aParent(t)
	_, err := bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", httpapi.LinkJoin{
		Address: address, Name: "brno", Fingerprint: certificateFingerprint(signer),
		ParentAccess: httpapi.LinkParentAll,
	}, false)
	require.Error(t, err)
	require.False(t, bench.recorded(t), "a join that failed left its choice behind")
}

// TestACertificateFileIsARegularFileOfASaneSize: the operation holds every
// other one while it reads, and a pipe or a device never ends.
func TestACertificateFileIsARegularFileOfASaneSize(t *testing.T) {
	t.Parallel()

	made, err := linkAuthority{folder: t.TempDir(), now: time.Now}.certify([]string{"hq.example", "0.0.0.0"})
	require.NoError(t, err)

	good := httpapi.LinkTLSFilePaths{Certificate: made.Certificate, Key: made.Key, Authority: made.Authorities[0]}
	large := filepath.Join(t.TempDir(), "large.pem")
	require.NoError(t, os.WriteFile(large, append(readFile(t, made.Certificate), make([]byte, 2<<20)...), 0o600))

	bench := aLinkBench(t, "")
	accept := func(files httpapi.LinkTLSFilePaths) error {
		request := httpapi.LinkAccept{Address: "hq.example"}
		request.TLS, request.TLSFiles = httpapi.LinkTLSFiles, &files

		_, refused := bench.links.AcceptLinks(t.Context(), bench.deployment.principal, "fractal", request, true)

		return refused
	}

	require.NoError(t, accept(good))

	for _, path := range []string{large, t.TempDir(), os.DevNull} {
		certificate, key, authority := good, good, good
		certificate.Certificate, key.Key, authority.Authority = path, path, path

		for _, files := range []httpapi.LinkTLSFilePaths{certificate, key, authority} {
			requireCode(t, accept(files), httpfault.CodeRequestInvalid())
		}
	}
}

// TestACallerWithoutRightsDoesNotWait holds ADR-20261222-34r rule 3: the rights
// are checked before the operation takes its turn.
func TestACallerWithoutRightsDoesNotWait(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	bench.links.setup.installer.graph = decidingGraph{allowed: false}

	bench.links.setup.running.Lock()
	defer bench.links.setup.running.Unlock()

	for name, operation := range map[string]func() error{
		"accept": func() error {
			_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", httpapi.LinkAccept{Address: "hq.example"}, true)

			return err
		},
		"join": func() error {
			_, err := bench.links.JoinLink(t.Context(), who, "fractal", httpapi.LinkJoin{Address: "hq", Name: "brno"}, true)

			return err
		},
		"leave": func() error {
			_, err := bench.links.LeaveLink(t.Context(), who, "fractal", true)

			return err
		},
		"access": func() error {
			_, err := bench.links.SetLinkAccess(t.Context(), who, "fractal",
				httpapi.LinkAccess{ParentAccess: httpapi.LinkParentView}, true)

			return err
		},
	} {
		answered := make(chan error, 1)
		go func() { answered <- operation() }()

		select {
		case err := <-answered:
			requireCode(t, err, authz.CodeAccessDenied())
		case <-time.After(10 * time.Second):
			require.Fail(t, "a caller without rights waits for the operation of another one", name)
		}
	}
}

// TestLeaveAndAccessWorkWithModulesOff holds ADR-20261222-34r rule 3: an
// operator who switched the modules off can still take back what the server
// above may control.
func TestLeaveAndAccessWorkWithModulesOff(t *testing.T) {
	t.Parallel()

	bench, above := controlled(t)
	core := bench.links.setup.core
	core.ModulesEnabled = new(false)

	bench = aLinkBenchAt(t, bench.links.setup.configPath, core)
	who := bench.deployment.principal

	for _, dryRun := range []bool{true, false} {
		_, err := bench.links.AcceptLinks(
			t.Context(),
			who,
			"fractal",
			httpapi.LinkAccept{Address: "hq.example"},
			dryRun,
		)
		requireCode(t, err, httpfault.CodeModulesDisabled())

		_, err = bench.links.JoinLink(t.Context(), who, "fractal",
			httpapi.LinkJoin{Address: strings.TrimPrefix(above, "tls://"), Name: "brno", ReplacePlace: true}, dryRun)
		requireCode(t, err, httpfault.CodeModulesDisabled())
	}

	bench.printer(t, "p-2")
	bench.allow(t, httpapi.LinkParentSelected, "p-2")
	require.False(t, bench.mayControl(t, "hq", "p-1"), "access took nothing back")

	_, err := bench.links.LeaveLink(t.Context(), who, "fractal", false)
	require.NoError(t, err)
	require.Empty(t, linkSetting[string](bench.settings(t), linkSettingJoinAddress))
	require.False(t, bench.recorded(t))
}

// TestAJoinKeepsTheCredential holds rule 36: the person writes the token of a
// server above that checks one into the settings, before or after the join.
func TestAJoinKeepsTheCredential(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	bench.joined(t, nil)

	_, err := bench.links.LeaveLink(t.Context(), bench.deployment.principal, "fractal", false)
	require.NoError(t, err)

	bench.put(t, func(settings map[string]any) {
		settings[linkSettingJoin] = map[string]any{"credential": "a-token", "unknown": true}
	})

	above := bench.joined(t, nil)
	require.Equal(t, map[string]any{"address": above, "credential": "a-token"}, bench.settings(t)[linkSettingJoin])
}

// TestAnotherLinkStopsAcceptAndJoin holds ADR-20261222-34r rule 5: this server
// is in one network, whichever file declares the other link.
func TestAnotherLinkStopsAcceptAndJoin(t *testing.T) {
	t.Parallel()

	inFile := strings.ReplaceAll(linkInTheFile("com.github.acme.other/other"), "fractal:", "other:")

	for name, start := range map[string]func(t *testing.T) *linkBench{
		"in the file": func(t *testing.T) *linkBench {
			t.Helper()

			return aLinkBench(t, inFile)
		},
		"in the overlay": func(t *testing.T) *linkBench {
			t.Helper()

			bench := aLinkBench(t, "")
			overlay := bench.links.setup.core.Overlay
			require.NoError(t, os.MkdirAll(filepath.Dir(overlay), 0o750))
			require.NoError(t, os.WriteFile(overlay, []byte(`{"version":1,"instances":[{"kind":"link","name":"other",`+
				`"type":"com.github.acme.other/other","runtime":"service","enabled":false,"required":false,`+
				`"service":{"path":"/opt/modules/other","checksum":"sha256:`+strings.Repeat("a", 64)+
				`","contract_major":1}}]}`), 0o600))

			return aLinkBenchAt(t, bench.links.setup.configPath, bench.links.setup.core)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench := start(t)
			who := bench.deployment.principal
			before := bench.files(t)

			for _, dryRun := range []bool{true, false} {
				_, err := bench.links.AcceptLinks(
					t.Context(),
					who,
					"fractal",
					httpapi.LinkAccept{Address: "hq.example"},
					dryRun,
				)
				requireCode(t, err, httpfault.CodeLinkOtherExists())
				require.ErrorContains(t, err, "link:other")

				_, err = bench.links.JoinLink(
					t.Context(),
					who,
					"fractal",
					httpapi.LinkJoin{Address: "hq", Name: "brno"},
					dryRun,
				)
				requireCode(t, err, httpfault.CodeLinkOtherExists())
			}

			require.Equal(t, before, bench.files(t))
		})
	}
}

// TestBrokenCertificateFilesCanBeReplaced holds rule 22: a module that cannot
// start with its certificate files never says which servers are below it, so a
// change of the encryption is the one way out.
func TestBrokenCertificateFilesCanBeReplaced(t *testing.T) {
	t.Parallel()

	made, err := linkAuthority{folder: t.TempDir(), now: time.Now}.certify([]string{"hq.example", "0.0.0.0"})
	require.NoError(t, err)

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	accept := func(encryption httpapi.LinkEncryption, dryRun bool) error {
		_, acceptErr := bench.links.AcceptLinks(t.Context(), who, "fractal",
			httpapi.LinkAccept{Address: "hq.example", LinkEncryption: encryption}, dryRun)

		return acceptErr
	}

	require.NoError(t, accept(httpapi.LinkEncryption{TLS: httpapi.LinkTLSFiles, TLSFiles: &httpapi.LinkTLSFilePaths{
		Certificate: made.Certificate, Key: made.Key, Authority: made.Authorities[0],
	}}, false))
	require.NoError(t, os.MkdirAll(bench.dataDir(), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(bench.dataDir(), "admissions.json"), []byte("{}"), 0o600))

	auto := httpapi.LinkEncryption{TLS: httpapi.LinkTLSAuto}

	for _, dryRun := range []bool{true, false} {
		requireCode(t, accept(auto, dryRun), httpfault.CodeLinkNotAnswering())
	}

	require.NoError(t, os.Remove(made.Key))

	for _, dryRun := range []bool{true, false} {
		require.NoError(t, accept(auto, dryRun))
	}

	require.Equal(t, httpapi.LinkTLSAuto, bench.report(t).TLS)

	_, err = bench.links.LeaveLink(t.Context(), who, "fractal", true)
	requireCode(t, err, httpfault.CodeLinkNotAnswering())
}
