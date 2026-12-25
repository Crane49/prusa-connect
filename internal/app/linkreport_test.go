package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/linkapi"
)

// report is the procedure member of get-link.
func (b *linkBench) report(t *testing.T) *httpapi.LinkProcedure {
	t.Helper()

	link, err := b.links.GetLink(t.Context(), b.deployment.principal, "fractal")
	require.NoError(t, err)
	require.NotNil(t, link.Procedure)

	return link.Procedure
}

// TestTheLinkSaysHowItEncrypts holds ADR-20261222-34r rule 6: a request that
// leaves tls out keeps the mode get-link names, a dry run names the one it
// would write, and no path of a certificate file is in the answer.
func TestTheLinkSaysHowItEncrypts(t *testing.T) {
	t.Parallel()

	made, certifyErr := linkAuthority{folder: t.TempDir(), now: time.Now}.certify([]string{"hq.example", "0.0.0.0"})
	require.NoError(t, certifyErr)

	for mode, encryption := range map[string]httpapi.LinkEncryption{
		httpapi.LinkTLSAuto: {TLS: httpapi.LinkTLSAuto},
		httpapi.LinkTLSOff:  {TLS: httpapi.LinkTLSOff, AcceptCleartext: true},
		httpapi.LinkTLSFiles: {TLS: httpapi.LinkTLSFiles, TLSFiles: &httpapi.LinkTLSFilePaths{
			Certificate: made.Certificate, Key: made.Key, Authority: made.Authorities[0],
		}},
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			bench := aLinkBench(t, "")
			who := bench.deployment.principal
			require.Empty(t, bench.report(t).TLS, "a link that neither accepts nor joins has an encryption")

			request := httpapi.LinkAccept{Address: "hq.example", LinkEncryption: encryption}

			planned, err := bench.links.AcceptLinks(t.Context(), who, "fractal", request, true)
			require.NoError(t, err)
			require.Equal(t, mode, planned.Procedure.TLS, "a dry run does not say what it would write")

			_, err = bench.links.AcceptLinks(t.Context(), who, "fractal", request, false)
			require.NoError(t, err)

			held := bench.report(t)
			require.Equal(t, mode, held.TLS)

			raw, err := json.Marshal(held)
			require.NoError(t, err)

			for _, path := range []string{made.Certificate, made.Key, made.Authorities[0], bench.root} {
				require.NotContains(t, string(raw), path, "the answer names a file of this server")
			}

			again := httpapi.LinkAccept{Address: "hq.example"}

			kept, err := bench.links.AcceptLinks(t.Context(), who, "fractal", again, true)
			require.NoError(t, err)
			require.Equal(t, mode, kept.Procedure.TLS)
		})
	}
}

// TestTheEncryptionIsReadFromWhatTheModuleDoes: a person can write the
// settings by hand, and the module encrypts what the tls block and the scheme
// together say. An encrypted link that reads as off would lose its encryption
// at the next request that leaves tls out.
func TestTheEncryptionIsReadFromWhatTheModuleDoes(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	block := map[string]any{"cert_file": "/etc/link.crt", "key_file": "/etc/link.key", "ca_files": []any{"/etc/ca.crt"}}
	trust := map[string]any{"ca_files": []any{"/etc/ca.crt"}}

	for name, one := range map[string]struct {
		advertise, join string
		tls             map[string]any
		mode            string
	}{
		"no scheme and no files":           {join: "hq:4222", mode: httpapi.LinkTLSOff},
		"no scheme and an authority":       {join: "hq:4222", tls: trust, mode: httpapi.LinkTLSAuto},
		"cleartext scheme and files":       {join: "nats://hq:4222", tls: block, mode: httpapi.LinkTLSFiles},
		"cleartext scheme":                 {join: "nats://hq:4222", mode: httpapi.LinkTLSOff},
		"encrypted scheme and files":       {join: "tls://hq:4222", tls: block, mode: httpapi.LinkTLSFiles},
		"accepts with files":               {advertise: "nats://hq:7422", tls: block, mode: httpapi.LinkTLSFiles},
		"accepts and trusts an authority":  {advertise: "nats://hq:7422", tls: trust, mode: httpapi.LinkTLSOff},
		"accepts with an encrypted scheme": {advertise: "tls://hq:7422", tls: block, mode: httpapi.LinkTLSFiles},
	} {
		settings := map[string]any{}
		if one.tls != nil {
			settings[linkSettingTLS] = one.tls
		}

		if one.join != "" {
			require.NoError(t, bench.links.setup.recipe.set(settings, linkSettingJoinAddress, one.join))
		}

		if one.advertise != "" {
			require.NoError(t, bench.links.setup.recipe.set(settings, linkSettingAdvertise, one.advertise))
		}

		require.Equal(t, one.mode, bench.links.setup.procedure(settings).TLS, name)

		kept, err := bench.links.setup.encryptionOf(linkState{settings: settings}, httpapi.LinkEncryption{})
		require.NoError(t, err, name)
		require.Equal(t, one.mode, kept.mode, name)
	}
}

// TestTheLinkNamesTheSelectedPrinters holds ADR-20261222-34r rule 6: get-link
// answers the list a person can send back, so it leaves out a printer this
// server no longer has and one the caller does not administer.
func TestTheLinkNamesTheSelectedPrinters(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	for _, id := range []string{"p-1", "p-2", "p-3"} {
		bench.printer(t, id)
	}

	plain := parentServer(t, joinPortGreeting, nil)
	bench.joined(t, func(r *httpapi.LinkJoin) {
		r.Address, r.Fingerprint, r.TLS, r.AcceptCleartext = plain, "", httpapi.LinkTLSOff, true
		r.ParentAccess, r.Devices = httpapi.LinkParentSelected, []string{"p-2", "p-1"}
	})
	require.Equal(t, []string{"p-2", "p-1"}, bench.report(t).Devices)

	again := joinOf(t, plain, parentServer(t, plainLeafGreeting, nil), filesServer(t, "Fractal-Proof", nil))
	again.Name = "brno-2"

	planned, err := bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", again, true)
	require.NoError(t, err)
	require.Equal(t, []string{"p-2", "p-1"}, planned.Procedure.Devices, "a repeated join loses the list")

	for want, request := range map[string]httpapi.LinkAccess{
		"p-3": {ParentAccess: httpapi.LinkParentSelected, Devices: []string{"p-3"}},
		"":    {ParentAccess: httpapi.LinkParentView},
	} {
		planned, err = bench.links.SetLinkAccess(t.Context(), bench.deployment.principal, "fractal", request, true)
		require.NoError(t, err)
		require.Equal(t, want, strings.Join(planned.Procedure.Devices, ","))
	}

	const reader = "user:reader"
	require.NoError(t, bench.graph.Write(t.Context(),
		tuple(t, authz.TypeResourceKind, ref.KindLink.String(), authz.RelViewer, reader),
		tuple(t, authz.TypeDevice, "p-1", authz.RelViewer, reader)))

	seen, err := bench.links.GetLink(t.Context(), reader, "fractal")
	require.NoError(t, err)
	require.Equal(t, httpapi.LinkParentSelected, seen.Procedure.ParentAccess)
	require.Empty(t, seen.Procedure.Devices, "a person who administers no printer reads which ones are selected")

	require.NoError(t, bench.graph.RemoveDevice(t.Context(), "p-2"))
	require.Equal(t, []string{"p-1"}, bench.report(t).Devices, "a printer that is gone is still named")
	require.Empty(t, bench.allow(t, httpapi.LinkParentAll).Devices)
}

// TestTheLinkSaysWhoMayChangeIt holds ADR-20261222-34r rule 6: may_configure is
// true for exactly the callers accept, join, leave and access do not refuse for
// their rights.
func TestTheLinkSaysWhoMayChangeIt(t *testing.T) {
	t.Parallel()

	for name, prepare := range map[string]func(*testing.T, *linkBench){
		"no module yet": func(*testing.T, *linkBench) {},
		"a joined link": func(t *testing.T, b *linkBench) {
			t.Helper()
			b.joined(t, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench := aLinkBench(t, "")
			who := bench.deployment.principal
			prepare(t, bench)

			require.True(t, bench.report(t).MayConfigure)

			for _, one := range []struct {
				graph decidingGraph
				may   bool
			}{
				{graph: decidingGraph{allowed: true}, may: true},
				{graph: decidingGraph{allowed: true, notAdmin: true}},
			} {
				bench.links.setup.installer.graph = one.graph
				require.Equal(t, one.may, bench.report(t).MayConfigure)

				asked := httpapi.LinkAccept{Address: "hq.example"}

				_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", asked, true)
				if one.may {
					require.NoError(t, err)
				} else {
					requireCode(t, err, authz.CodeAccessDenied())
				}
			}
		})
	}

	// A reader of the link who holds neither right.
	bench := aLinkBench(t, "")
	bench.joined(t, nil)

	const reader = "user:reader"
	require.NoError(t, bench.graph.Write(t.Context(),
		tuple(t, authz.TypeResourceKind, ref.KindLink.String(), authz.RelViewer, reader)))

	seen, err := bench.links.GetLink(t.Context(), reader, "fractal")
	require.NoError(t, err)
	require.False(t, seen.Procedure.MayConfigure)

	listed, err := bench.links.ListLinks(t.Context(), reader)
	require.NoError(t, err)
	require.Len(t, listed.Items, 1)
	require.False(t, listed.Items[0].Procedure.MayConfigure)
}

// TestTheLinkNamesTheFileThatDeclaresIt covers ADR-20261222-34r rule 33 with
// the type the module has now and the one config.yaml shipped before.
func TestTheLinkNamesTheFileThatDeclaresIt(t *testing.T) {
	t.Parallel()

	const reader = "user:reader"

	for _, module := range []string{"com.github.aux.prusa3d.fractal-link/fractal", "com.github.aux.prusa3d.fractal/fractal"} {
		bench := aLinkBench(t, linkInTheFile(module))
		require.NoError(t, bench.graph.Write(t.Context(),
			tuple(t, authz.TypeResourceKind, ref.KindLink.String(), authz.RelViewer, reader)))

		seen, err := bench.links.GetLink(t.Context(), bench.deployment.principal, "fractal")
		require.NoError(t, err)
		require.Equal(t, bench.links.setup.configPath, seen.DeclaredInFile, module)

		seen, err = bench.links.GetLink(t.Context(), reader, "fractal")
		require.NoError(t, err)
		require.Empty(t, seen.DeclaredInFile, module)
	}

	bench := aLinkBench(t, "")
	bench.joined(t, nil)

	seen, err := bench.links.GetLink(t.Context(), bench.deployment.principal, "fractal")
	require.NoError(t, err)
	require.Empty(t, seen.DeclaredInFile)
}

// TestTheLinkSaysWhichReleaseItRuns holds ADR-20261222-34r rule 31: the version
// is the one the install recorded, so a link that does not run has it too.
func TestTheLinkSaysWhichReleaseItRuns(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal

	absent, err := bench.links.GetLink(t.Context(), who, "fractal")
	require.NoError(t, err)
	require.Empty(t, absent.ModuleVersion, "a server without the module names a release")

	made, err := bench.links.AcceptLinks(t.Context(), who, "fractal", httpapi.LinkAccept{Address: "hq.example"}, false)
	require.NoError(t, err)
	require.False(t, made.Running)
	require.Equal(t, "1.0.0", made.ModuleVersion)

	bench.answers(t, linkapi.Status{NodeID: "hq", NodePath: "hq", PublicKey: "UKEY", Accepting: true})

	listed, err := bench.links.ListLinks(t.Context(), who)
	require.NoError(t, err)
	require.Len(t, listed.Items, 1)
	require.True(t, listed.Items[0].Running)
	require.Equal(t, "1.0.0", listed.Items[0].ModuleVersion)
}

// TestAWaitingServerHasAnExpiry holds ADR-20261222-34r rule 32: the module
// removes a request this long after the server below last asked. A module that
// does not report when that was gets no expiry.
func TestAWaitingServerHasAnExpiry(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal

	_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", httpapi.LinkAccept{Address: "hq.example"}, false)
	require.NoError(t, err)

	asked := time.Date(2026, time.December, 22, 9, 41, 12, 0, time.UTC)
	bench.answers(t, linkapi.Status{
		NodeID: "hq", NodePath: "hq", PublicKey: "UKEY", Accepting: true, Admits: linkapi.AdmitsExplicit,
		Nodes: []linkapi.Node{
			{ID: "brno", Admission: linkapi.AdmissionPending, LastSeen: &asked},
			{ID: "lisen", Admission: linkapi.AdmissionPending},
			{ID: "praha", Admission: linkapi.AdmissionAdmitted, LastSeen: &asked},
			{ID: "zabovresky", Admission: linkapi.AdmissionRevoked, LastSeen: &asked},
		},
	})

	for written, after := range map[string]time.Duration{
		"": 24 * time.Hour, "90m": 90 * time.Minute, "0s": 24 * time.Hour,
	} {
		bench.put(t, func(settings map[string]any) {
			settings["accept"].(map[string]any)["pending_expires"] = written
		})

		link, getErr := bench.links.GetLink(t.Context(), who, "fractal")
		require.NoError(t, getErr)
		require.Len(t, link.Nodes, 4)
		require.NotNil(t, link.Nodes[0].ExpiresAt, written)
		require.Equal(t, asked.Add(after), *link.Nodes[0].ExpiresAt, written)

		for _, node := range link.Nodes[1:] {
			require.Nil(t, node.ExpiresAt, node.ID)
		}
	}
}
