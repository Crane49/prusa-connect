package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/config"
	"github.com/prusa3d/prusa-connect/internal/app/resource"
	"github.com/prusa3d/prusa-connect/internal/app/resourcehost"
	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/extension/supervisor"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/linkapi"
)

// linkBench is accept, join, leave and access over the real store, the real installer
// and the real graph, with Fractal's own manifest. The process of the release
// does nothing, so a case says what the link reports with answers.
type linkBench struct {
	links      linkStore
	deployment liveDeployment
	graph      *authz.Store
	plane      *linkBenchPlane
	root       string
	data       string
}

// linkBenchPlane is the real plane with the link of the case in place of the
// process.
type linkBenchPlane struct {
	*resourcehost.Host

	links *fakePlane
}

func (p *linkBenchPlane) Supervising(kind ref.Kind) map[ref.Ref]*supervisor.Instance[any] {
	return p.links.Supervising(kind)
}

// aFractalRelease is a release directory with the manifest of the module.
func aFractalRelease(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()

	for _, name := range []string{manifestName, "openapi.json"} {
		require.NoError(t, os.WriteFile(
			filepath.Join(dir, name), readFile(t, filepath.Join("..", "..", "packages", "fractal", name)), 0o600))
	}

	binary := "fractal_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}

	require.NoError(t, os.WriteFile(filepath.Join(dir, binary), []byte("#!/bin/sh\nexit 1\n"), 0o700))

	return dir
}

// fractalModule is the module path of the recipe.
const fractalModule = "github.com/prusa3d/fractal-link"

// aLinkBench builds one. declared is added to the operator's own file.
func aLinkBench(t *testing.T, declared string) *linkBench {
	t.Helper()

	return aLinkBenchOver(t, declared, func(*config.Core) {})
}

// aLinkBenchOver builds one over a changed configuration.
func aLinkBenchOver(t *testing.T, declared string, change func(*config.Core)) *linkBench {
	t.Helper()

	configPath, core := installConfig(t)
	require.NoError(t, os.WriteFile(configPath, append(readFile(t, configPath), declared...), 0o600))

	core.ModulesLocal = map[string]string{fractalModule: aFractalRelease(t)}
	change(&core)

	return aLinkBenchAt(t, configPath, core)
}

// aLinkBenchAt builds one over the files a case already holds, which is how a
// case starts the same server a second time.
func aLinkBenchAt(t *testing.T, configPath string, core config.Core) *linkBench {
	t.Helper()

	deployment := aLiveDeploymentOver(t, configPath, core)
	deployment.installer.settle = time.Millisecond

	graph, ok := deployment.installer.graph.(*authz.Store)
	require.True(t, ok)

	bench := &linkBench{
		deployment: deployment,
		graph:      graph,
		root:       filepath.Dir(configPath),
		data:       moduleDataRoot(core),
		plane: &linkBenchPlane{
			Host:  deployment.host,
			links: &fakePlane{running: map[ref.Ref]*supervisor.Instance[any]{}},
		},
	}

	recipe, err := readLinkRecipe()
	require.NoError(t, err)

	parents := newLinkParents(recipe, discard())
	parents.bind(deployment.store, graph, bench.reading, func() map[string]bool { return nil })

	bench.links = newLinkStore(deployment.store, bench.plane, graph, nil)

	setup := newLinkSetup(core, configPath, deployment.store, deployment.installer, bench.plane, parents, discard())
	setup.names = func() ([]string, bool) { return []string{"workshop", "workshop.local"}, true }
	bench.links.setup = setup

	return bench
}

// linkInTheFile is a link the operator's own file declares and switches off.
func linkInTheFile(module string) string {
	return strings.Join([]string{
		"resources:",
		"  link:",
		"    fractal:",
		"      type: " + module,
		"      enabled: false",
		"      runtime: service",
		"      service:",
		"        path: /opt/modules/fractal",
		"        checksum: sha256:" + strings.Repeat("a", 64),
		"        contract_major: 1",
		"",
	}, "\n")
}

func fractalLink(t *testing.T) ref.Ref {
	t.Helper()

	instance, err := ref.New(ref.KindLink, "fractal")
	require.NoError(t, err)

	return instance
}

// reading is the status of the link of the case, as the plane reads it.
func (b *linkBench) reading(ctx context.Context) (linkapi.Status, bool) {
	return answeringLink(ctx, b.plane, b.links.setup.instance)
}

// answers makes the link report status from now on.
func (b *linkBench) answers(t *testing.T, status linkapi.Status) {
	t.Helper()

	runner := runningModuleLink(t, fractalLink(t),
		linkSession(t, linkapi.Handlers(&moduleLink{status: status})), 0)

	b.plane.links.mu.Lock()
	defer b.plane.links.mu.Unlock()

	b.plane.links.running[fractalLink(t)] = runner
}

func (b *linkBench) dataDir() string { return filepath.Join(b.data, "fractal") }

// settings is what the store holds for the link.
func (b *linkBench) settings(t *testing.T) map[string]any {
	t.Helper()

	doc, err := resource.Load(resource.Paths{File: b.links.setup.configPath, Overlay: b.links.setup.core.Overlay})
	require.NoError(t, err)

	declared, found := doc.Find(fractalLink(t))
	require.True(t, found, "nothing is declared")

	settings, err := decodeLinkSettings(declared.Spec.Config)
	require.NoError(t, err)

	return settings
}

// put writes the settings of the link as put-resource does.
func (b *linkBench) put(t *testing.T, change func(settings map[string]any)) {
	t.Helper()

	settings := b.settings(t)
	change(settings)

	raw, err := json.Marshal(settings)
	require.NoError(t, err)

	_, err = b.deployment.store.Apply(t.Context(), b.deployment.principal, fractalLink(t), httpapi.ResourceSpec{
		Type: b.links.setup.recipe.typeName, Enabled: true, Config: raw,
	}, httpapi.Precondition{IfMatchAny: true})
	require.NoError(t, err)
}

// grants is every grant of the graph.
func (b *linkBench) grants(t *testing.T) []authz.Tuple {
	t.Helper()

	grants, err := b.graph.Tuples(t.Context())
	require.NoError(t, err)

	return grants
}

// files is every file of the server beside the graph's database, with its
// content.
func (b *linkBench) files(t *testing.T) map[string]string {
	t.Helper()

	held := map[string]string{}

	require.NoError(t, filepath.WalkDir(b.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || strings.Contains(entry.Name(), "authz.db") {
			return err
		}

		if entry.IsDir() {
			held[path] = "a directory"
		} else {
			held[path] = string(readFile(t, path))
		}

		return nil
	}))

	return held
}

// aParent is a server above that answers at the returned address.
func aParent(t *testing.T) (string, *x509.Certificate) {
	t.Helper()

	pair, signer := certificateFor(t, "127.0.0.1")

	return parentServer(t, securedGreeting, pair), signer
}

// anOpenParent is the request to join a server above that answers on all three
// of its ports, as a dry run needs.
func anOpenParent(t *testing.T) (httpapi.LinkJoin, *x509.Certificate) {
	t.Helper()

	pair, signer := certificateFor(t, "127.0.0.1")

	return joinOf(t, parentServer(t, securedGreeting, pair), parentServer(t, leafPortGreeting, pair),
		filesServer(t, "Fractal-Proof", pair)), signer
}

// joinOf is the request to join the server above with these three addresses.
func joinOf(t *testing.T, address, messages, files string) httpapi.LinkJoin {
	t.Helper()

	return httpapi.LinkJoin{
		Address: address, Name: "brno", MessagesPort: portIn(messages, 0), FilesPort: portIn(files, 0),
	}
}

// joined puts the server of the case under a server above.
func (b *linkBench) joined(t *testing.T, change func(*httpapi.LinkJoin)) string {
	t.Helper()

	address, signer := aParent(t)
	request := httpapi.LinkJoin{Address: address, Name: "brno", Fingerprint: certificateFingerprint(signer)}

	if change != nil {
		change(&request)
	}

	link, err := b.links.JoinLink(t.Context(), b.deployment.principal, "fractal", request, false)
	require.NoError(t, err)
	require.NotNil(t, link.Procedure)

	return "tls://" + address
}

// below is the status of a server at path under a connected server above.
func below(address, path string, nodes ...linkapi.Node) linkapi.Status {
	return linkapi.Status{
		NodeID: "brno", NodePath: linkapi.NodePath(path), PublicKey: "UKEY", Nodes: nodes,
		Uplink: &linkapi.Uplink{Address: address, State: linkapi.UplinkConnected},
	}
}

// TestALinkOperationOnADryRunWritesNothing holds ADR-20261222-34r rules 1, 2
// and 6: the operations answer before the module is installed, a dry run
// changes no file, and the answer carries the procedure.
func TestALinkOperationOnADryRunWritesNothing(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	join, signer := anOpenParent(t)
	join.ParentAccess = httpapi.LinkParentAll

	absent, err := bench.links.GetLink(t.Context(), who, "fractal")
	require.NoError(t, err, "the link does not answer before the module is installed")
	require.Equal(t, httpapi.LinkStepNotConfigured, absent.Procedure.Step)
	require.False(t, absent.Enabled)

	accept := httpapi.LinkAccept{Address: "hq.example"}

	bench.printer(t, "p-1")

	dry := func(t *testing.T) httpapi.LinkInstance {
		t.Helper()

		before, granted := bench.files(t), bench.grants(t)

		accepted, acceptErr := bench.links.AcceptLinks(t.Context(), who, "fractal", accept, true)
		require.NoError(t, acceptErr)

		above, joinErr := bench.links.JoinLink(t.Context(), who, "fractal", join, true)
		require.NoError(t, joinErr)
		require.Equal(t, certificateFingerprint(signer), above.Procedure.ParentFingerprint)

		_, leaveErr := bench.links.LeaveLink(t.Context(), who, "fractal", true)
		require.NoError(t, leaveErr)

		require.Equal(t, before, bench.files(t), "a dry run changed a file")
		require.Equal(t, granted, bench.grants(t), "a dry run wrote a grant")

		return accepted
	}

	planned := dry(t)
	require.Equal(t, "hq.example", planned.Procedure.Address)
	require.True(t, planned.Procedure.Container)
	require.Equal(t, []int{4222, 7422, 8443}, portsOf(planned.Procedure.Ports))

	made, err := bench.links.AcceptLinks(t.Context(), who, "fractal", accept, false)
	require.NoError(t, err)
	require.True(t, made.Enabled, "the module was not switched on")
	require.Equal(t, planned.Procedure.Ports, made.Procedure.Ports)
	require.Equal(t, planned.Procedure.Address, made.Procedure.Address)
	require.NotEmpty(t, made.Procedure.AuthorityFingerprint)

	settings := bench.settings(t)
	require.Equal(t, "hq", linkSetting[string](settings, linkSettingNodeID))
	require.Equal(t, "tls://hq.example:7422", linkSetting[string](settings, linkSettingAdvertise))
	require.Equal(t, "0.0.0.0:4222", linkSetting[string](settings, linkSettingClientListen))
	require.Equal(t, "0.0.0.0:7422", linkSetting[string](settings, linkSettingLeafListen))
	require.Equal(t, "tofu", linkSetting[string](settings, linkSettingVerification))
	require.Equal(t, "https://hq.example:8443", linkSetting[string](settings, linkSettingFilesURL))
	require.Equal(t, bench.dataDir(), linkSetting[string](settings, linkSettingDataDir))
	require.True(t, linkSetting[bool](settings, linkSettingAskFirst), "a new server is let in without a person")
	require.Equal(t, []any{"*"}, linkSetting[[]any](settings, linkSettingShadow))

	bench.answers(
		t,
		linkapi.Status{NodeID: "hq", NodePath: "hq", PublicKey: "UKEY", Accepting: true, Admits: "explicit"},
	)
	dry(t)
}

func portsOf(ports []httpapi.LinkPort) []int {
	out := make([]int, 0, len(ports))
	for _, one := range ports {
		out = append(out, one.Port)
	}

	return out
}

// TestALinkOperationNeedsTheRightsOfAnInstall holds rule 3 in both directions:
// each of the two rights alone is not enough.
func TestALinkOperationNeedsTheRightsOfAnInstall(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal

	accept := httpapi.LinkAccept{Address: "hq.example"}
	join := httpapi.LinkJoin{Address: closedPort(t), Name: "brno", Fingerprint: "AB"}

	call := map[string]func(dryRun bool) error{
		"accept": func(dryRun bool) error {
			_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", accept, dryRun)

			return err
		},
		"join": func(dryRun bool) error {
			_, err := bench.links.JoinLink(t.Context(), who, "fractal", join, dryRun)

			return err
		},
		"leave": func(dryRun bool) error {
			_, err := bench.links.LeaveLink(t.Context(), who, "fractal", dryRun)

			return err
		},
	}
	before := bench.files(t)

	for _, graph := range []decidingGraph{{allowed: false}, {allowed: true, notAdmin: true}} {
		bench.links.setup.installer.graph = graph

		for _, operation := range call {
			requireCode(t, operation(true), authz.CodeAccessDenied())
			requireCode(t, operation(false), authz.CodeAccessDenied())
		}
	}

	require.Equal(t, before, bench.files(t), "a refused operation changed a file")

	bench.links.setup.installer.graph = decidingGraph{allowed: true}

	for _, dryRun := range []bool{true, false} {
		require.NoError(t, call["accept"](dryRun))
		requireCode(t, call["join"](dryRun), httpfault.CodeLinkPortRefused())
		require.NoError(t, call["leave"](dryRun))
	}

	hidden := aLinkBench(t, "")
	hidden.links.setup.installer.graph = decidingGraph{allowed: false}

	_, err := hidden.links.GetLink(t.Context(), who, "fractal")
	requireCode(t, err, httpfault.CodeResourceNotFound())

	_, err = bench.links.LeaveLink(t.Context(), who, "another", true)
	requireCode(t, err, httpfault.CodeResourceNotFound())
}

// TestALinkDeclaredInTheFileIsRefused holds rule 5: the operator's own file is
// theirs, so the API changes neither it nor the link in it.
func TestALinkDeclaredInTheFileIsRefused(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, linkInTheFile("com.github.aux.prusa3d.fractal-link/fractal"))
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
		requireCode(t, err, httpfault.CodeLinkDeclaredInFile())

		_, err = bench.links.JoinLink(t.Context(), who, "fractal",
			httpapi.LinkJoin{Address: "hq.example", Name: "brno"}, dryRun)
		requireCode(t, err, httpfault.CodeLinkDeclaredInFile())

		_, err = bench.links.LeaveLink(t.Context(), who, "fractal", dryRun)
		requireCode(t, err, httpfault.CodeLinkDeclaredInFile())
	}

	require.Equal(t, before, bench.files(t))
}

// TestALinkThisProcedureCannotMoveIsRefused: clearing the granted directory
// would leave the place of a server that keeps its data elsewhere, and a link
// that does not answer cannot say which servers are below it.
func TestALinkThisProcedureCannotMoveIsRefused(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal

	_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", httpapi.LinkAccept{Address: "hq.example"}, false)
	require.NoError(t, err)

	request, _ := anOpenParent(t)
	request.ReplacePlace = true
	move := func() error {
		_, joinErr := bench.links.JoinLink(t.Context(), who, "fractal", request, true)

		return joinErr
	}

	require.NoError(t, move())

	require.NoError(t, os.MkdirAll(bench.dataDir(), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(bench.dataDir(), "grant.json"), []byte("{}"), 0o600))
	requireCode(t, move(), httpfault.CodeLinkNotAnswering())

	bench.put(t, func(settings map[string]any) { settings[linkSettingDataDir] = t.TempDir() })
	requireCode(t, move(), httpfault.CodeLinkDataElsewhere())
}

// TestADryRunOfJoinNamesWhyTheAddressFails holds rule 13. Every other answer
// of an address is in TestTheProbeNamesEachWayAnAddressFails.
func TestADryRunOfJoinNamesWhyTheAddressFails(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	other, _ := certificateFor(t, "workshop.example")

	unknown := func(_ context.Context, _, address string) (net.Conn, error) {
		return nil, &net.DNSError{Err: "no such host", Name: address, IsNotFound: true}
	}
	silent := func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()

		return nil, ctx.Err()
	}

	for _, one := range []struct {
		address string
		dial    func(context.Context, string, string) (net.Conn, error)
		code    fault.Code
	}{
		{address: "nowhere.example", dial: unknown, code: httpfault.CodeLinkAddressUnknown()},
		{address: closedPort(t), code: httpfault.CodeLinkPortRefused()},
		{address: "192.0.2.1", dial: silent, code: httpfault.CodeLinkNoAnswer()},
		{address: parentServer(t, securedGreeting, other), code: httpfault.CodeLinkCertificateMismatch()},
		{address: parentServer(t, plainNATSGreeting, other), code: httpfault.CodeLinkNotFractal()},
		{address: "not a host", code: httpfault.CodeRequestInvalid()},
	} {
		bench.links.setup.probe = newLinkProbe(time.Now)
		if one.dial != nil {
			bench.links.setup.probe.dial, bench.links.setup.probe.timeout = one.dial, 10*time.Millisecond
		}

		_, err := bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal",
			httpapi.LinkJoin{Address: one.address, Name: "brno"}, true)
		requireCode(t, err, one.code)
	}
}

// TestADryRunOfJoinChecksEveryPort holds rule 13: a join needs three ports of
// the server above, and a dry run names the one that fails. The real call asks
// only the join port, so a server above that shares no files can be joined.
func TestADryRunOfJoinChecksEveryPort(t *testing.T) {
	t.Parallel()

	pair, signer := certificateFor(t, "127.0.0.1")
	address := parentServer(t, securedGreeting, pair)
	messages, files := parentServer(t, leafPortGreeting, pair), filesServer(t, "Fractal-Proof", pair)

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	before := bench.files(t)

	join := func(request httpapi.LinkJoin, dryRun bool) error {
		_, err := bench.links.JoinLink(t.Context(), who, "fractal", request, dryRun)

		return err
	}

	require.NoError(t, join(joinOf(t, address, messages, files), true))

	closed := closedPort(t)
	requirePort(t, join(joinOf(t, address, closed, files), true), "messages", closed)
	requirePort(t, join(joinOf(t, address, messages, closed), true), "files", closed)

	made, err := linkAuthority{folder: t.TempDir(), now: time.Now}.certify([]string{"127.0.0.1", "brno.example"})
	require.NoError(t, err)

	own, err := tls.LoadX509KeyPair(made.Certificate, made.Key)
	require.NoError(t, err)

	for name, one := range map[string]struct {
		encryption httpapi.LinkEncryption
		request    httpapi.LinkJoin
	}{
		"files": {
			encryption: httpapi.LinkEncryption{TLS: httpapi.LinkTLSFiles, TLSFiles: &httpapi.LinkTLSFilePaths{
				Certificate: made.Certificate, Key: made.Key, Authority: made.Authorities[0],
			}},
			request: joinOf(t, parentServer(t, securedGreeting, &own), parentServer(t, leafPortGreeting, &own),
				filesServer(t, "Fractal-Proof", &own)),
		},
		"off": {
			encryption: httpapi.LinkEncryption{TLS: httpapi.LinkTLSOff, AcceptCleartext: true},
			request: joinOf(t, parentServer(t, joinPortGreeting, nil), parentServer(t, plainLeafGreeting, nil),
				filesServer(t, "Fractal-Proof", nil)),
		},
	} {
		one.request.LinkEncryption = one.encryption
		require.NoError(t, join(one.request, true), name)

		one.request.FilesPort = portIn(closed, 0)
		requirePort(t, join(one.request, true), "files", closed)
	}

	// With no port in the request, a dry run asks the ones accept opens.
	var asked []string

	bench.links.setup.probe.dial = func(ctx context.Context, network, to string) (net.Conn, error) {
		asked = append(asked, to)

		switch to {
		case "127.0.0.1:7422":
			to = messages
		case "127.0.0.1:8443":
			to = files
		}

		return (&net.Dialer{}).DialContext(ctx, network, to)
	}

	require.NoError(t, join(httpapi.LinkJoin{Address: address, Name: "brno"}, true))
	require.Equal(t, []string{address, "127.0.0.1:7422", "127.0.0.1:8443"}, asked)
	require.Equal(t, before, bench.files(t), "a dry run changed a file")

	asked = nil
	request := joinOf(t, address, closed, closed)
	request.Fingerprint = certificateFingerprint(signer)
	require.NoError(t, join(request, false))
	require.Equal(t, []string{address}, asked)
}

// TestAServerWithAPlaceIsRefused holds rules 15, 16 and 22.
func TestAServerWithAPlaceIsRefused(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	first := bench.joined(t, nil)
	request, _ := anOpenParent(t)

	join := func(replace bool) error {
		request.ReplacePlace = replace
		_, err := bench.links.JoinLink(t.Context(), who, "fractal", request, true)

		return err
	}
	leave := func() error {
		_, err := bench.links.LeaveLink(t.Context(), who, "fractal", true)

		return err
	}

	bench.answers(t, below(first, "hq/brno"))

	err := join(false)
	requireCode(t, err, httpfault.CodeLinkHasPlace())
	require.ErrorContains(t, err, "hq/brno", "the refusal does not name the place")
	require.NoError(t, join(true))
	require.NoError(t, leave())

	// A server that waits for an approval below has no place under this one.
	bench.answers(t, below(first, "hq/brno", linkapi.Node{ID: "zabovresky", Admission: linkapi.AdmissionPending}))
	require.NoError(t, leave())

	bench.answers(t, below(first, "hq/brno", linkapi.Node{ID: "zabovresky", Admission: linkapi.AdmissionAdmitted}))

	for _, refused := range []error{join(false), join(true), leave()} {
		requireCode(t, refused, httpfault.CodeLinkHasServersBelow())
		require.ErrorContains(t, refused, "zabovresky")
	}

	// A server at the top has no place to give up, and is refused all the same.
	top := aLinkBench(t, "")

	_, err = top.links.AcceptLinks(t.Context(), who, "fractal", httpapi.LinkAccept{Address: "hq.example"}, false)
	require.NoError(t, err)

	top.answers(t, linkapi.Status{
		NodeID: "hq", NodePath: "hq", PublicKey: "UKEY",
		Nodes: []linkapi.Node{{ID: "brno", Admission: linkapi.AdmissionAdmitted}},
	})

	_, err = top.links.LeaveLink(t.Context(), who, "fractal", true)
	requireCode(t, err, httpfault.CodeLinkHasServersBelow())

	// A printer of this server is a node below it and moves with it.
	bench.printer(t, "zabovresky")
	require.NoError(t, leave())
}

// TestAServerNamedLikeAPrinterIsAServer: a person may name a server with a
// UUID, which is the shape of every id of a printer. The link, the decisions
// and a leave all take it as the server it is.
func TestAServerNamedLikeAPrinterIsAServer(t *testing.T) {
	t.Parallel()

	const (
		waiting = "0c8f3a52-6f0e-4b1d-9a77-000000000001"
		joined  = "0c8f3a52-6f0e-4b1d-9a77-000000000002"
		printer = "0c8f3a52-6f0e-4b1d-9a77-000000000003"
	)

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	first := bench.joined(t, nil)
	bench.printer(t, printer)

	status := below(first, "hq/brno",
		linkapi.Node{ID: waiting, Admission: linkapi.AdmissionPending},
		linkapi.Node{ID: joined, Admission: linkapi.AdmissionAdmitted},
		linkapi.Node{ID: printer, Admission: linkapi.AdmissionAdmitted})
	bench.answers(t, status)

	kindsIn := func(link httpapi.LinkInstance) map[string]string {
		out := map[string]string{}
		for _, node := range link.Nodes {
			out[node.ID] = node.Kind + " " + node.Admission
		}

		return out
	}

	link, err := bench.links.GetLink(t.Context(), who, "fractal")
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		waiting: "server pending", joined: "server admitted", printer: "printer admitted",
	}, kindsIn(link))

	_, err = bench.links.LeaveLink(t.Context(), who, "fractal", true)
	requireCode(t, err, httpfault.CodeLinkHasServersBelow())
	require.ErrorContains(t, err, joined)
	require.NotContains(t, err.Error(), printer)

	link, err = bench.links.ApproveLinkNode(t.Context(), who, "fractal", waiting, "")
	require.NoError(t, err)
	require.Equal(t, "server admitted", kindsIn(link)[waiting])

	link, err = bench.links.RevokeLinkNode(t.Context(), who, "fractal", joined)
	require.NoError(t, err)
	require.Equal(t, "server revoked", kindsIn(link)[joined])

	bench.answers(t, status)

	link, err = bench.links.RejectLinkNode(t.Context(), who, "fractal", waiting)
	require.NoError(t, err)
	require.NotContains(t, kindsIn(link), waiting)
}

// printer puts a printer in the directory, as an arrival does.
func (b *linkBench) printer(t *testing.T, id string) {
	t.Helper()

	object, err := authz.NewObject(authz.TypeDevice, id)
	require.NoError(t, err)

	org, err := authz.NewSubject(authz.TypeOrg, bootstrapOrg)
	require.NoError(t, err)

	placement, err := authz.NewTuple(object, authz.RelOrg, org)
	require.NoError(t, err)

	require.NoError(t, b.graph.RegisterDevice(t.Context(),
		authz.DeviceRow{ID: id, Name: id, Kind: authz.DeviceKindPrinter}, placement))
}

// TestJoinTrustsOnlyTheFingerprintItWasGiven holds rules 17 to 19.
func TestJoinTrustsOnlyTheFingerprintItWasGiven(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	address, signer := aParent(t)
	before := bench.files(t)

	join := func(change func(*httpapi.LinkJoin)) error {
		request := httpapi.LinkJoin{Address: address, Name: "brno"}
		change(&request)

		_, err := bench.links.JoinLink(t.Context(), who, "fractal", request, false)

		return err
	}

	for _, one := range []struct {
		change func(*httpapi.LinkJoin)
		code   fault.Code
	}{
		{change: func(*httpapi.LinkJoin) {}, code: httpfault.CodeRequestInvalid()},
		{
			change: func(r *httpapi.LinkJoin) { r.Fingerprint = strings.Repeat("AB:", 31) + "AB" },
			code:   httpfault.CodeLinkAuthorityNotTrusted(),
		},
		{change: func(r *httpapi.LinkJoin) { r.TLS = httpapi.LinkTLSOff }, code: httpfault.CodeRequestInvalid()},
		{change: func(r *httpapi.LinkJoin) { r.TLS = httpapi.LinkTLSFiles }, code: httpfault.CodeRequestInvalid()},
		{
			change: func(r *httpapi.LinkJoin) { r.TLS, r.AcceptCleartext = httpapi.LinkTLSOff, true },
			code:   httpfault.CodeLinkEncryptionDiffers(),
		},
	} {
		requireCode(t, join(one.change), one.code)
	}

	require.Equal(t, before, bench.files(t), "a refused join changed a file")

	require.NoError(
		t,
		join(func(r *httpapi.LinkJoin) { r.Fingerprint = strings.ToLower(certificateFingerprint(signer)) }),
	)

	settings := bench.settings(t)
	require.Equal(t, "tls://"+address, linkSetting[string](settings, linkSettingJoinAddress))
	require.Equal(t, "brno", linkSetting[string](settings, linkSettingNodeID))

	trusted := linkSetting[[]any](settings, linkSettingAuthorities)
	require.Len(t, trusted, 2, "the module trusts this server's own authority and the one above")

	kept, err := readCertificate(trusted[1].(string))
	require.NoError(t, err)
	require.True(t, kept.Equal(signer), "the module trusts another authority than the one compared")

	require.FileExists(t, linkSetting[string](settings, linkSettingCertificate))

	files, err := newLinkProbe(time.Now).authority(t.Context(), address, []*x509.Certificate{kept})
	require.NoError(t, err)
	require.True(t, files.Equal(signer))
}

// TestAServerJoinsWithItsOwnFilesOrWithNone holds the two other values of tls
// in rule 19.
func TestAServerJoinsWithItsOwnFilesOrWithNone(t *testing.T) {
	t.Parallel()

	// One authority signed both ends, as an operator with their own does.
	shared := linkAuthority{folder: t.TempDir(), now: time.Now}
	made, err := shared.certify([]string{"127.0.0.1", "brno.example"})
	require.NoError(t, err)

	pair, err := tls.LoadX509KeyPair(made.Certificate, made.Key)
	require.NoError(t, err)

	secured, plain := parentServer(t, securedGreeting, &pair), parentServer(t, joinPortGreeting, nil)
	paths := &httpapi.LinkTLSFilePaths{Certificate: made.Certificate, Key: made.Key, Authority: made.Authorities[0]}

	bench := aLinkBench(t, "")
	bench.joined(t, func(r *httpapi.LinkJoin) {
		r.Address, r.Fingerprint, r.TLS, r.TLSFiles = secured, "", httpapi.LinkTLSFiles, paths
	})

	settings := bench.settings(t)
	require.Equal(t, made.Certificate, linkSetting[string](settings, linkSettingCertificate))
	require.Equal(t, []any{made.Authorities[0]}, linkSetting[[]any](settings, linkSettingAuthorities))
	require.NoDirExists(t, bench.links.setup.authority.folder, "an authority nobody asked for")

	open := aLinkBench(t, "")
	open.joined(t, func(r *httpapi.LinkJoin) {
		r.Address, r.Fingerprint, r.TLS, r.AcceptCleartext = plain, "", httpapi.LinkTLSOff, true
	})

	settings = open.settings(t)
	require.Equal(t, "nats://"+plain, linkSetting[string](settings, linkSettingJoinAddress))
	require.NotContains(t, settings, linkSettingTLS)
	require.True(t, strings.HasPrefix(linkSetting[string](settings, linkSettingFilesURL), "http://"))
	require.True(t, linkSetting[bool](settings, linkSettingFilesCleartext))
}

// TestTheCertificateCoversTheAddressTheLinkListensOn: the module connects to
// its own listener and checks the certificate there by the address it listens
// on, so a certificate without that address stops it a moment after its start.
func TestTheCertificateCoversTheAddressTheLinkListensOn(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal

	_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", httpapi.LinkAccept{Address: "hq.example"}, false)
	require.NoError(t, err)

	signed, err := readCertificate(linkSetting[string](bench.settings(t), linkSettingCertificate))
	require.NoError(t, err)

	for _, host := range []string{"hq.example", "0.0.0.0", "127.0.0.1"} {
		require.NoError(t, signed.VerifyHostname(host))
	}

	for _, one := range []struct {
		covered []string
		refused bool
	}{
		{covered: []string{"hq.example"}, refused: true},
		{covered: []string{"hq.example", "0.0.0.0"}},
	} {
		made, certifyErr := linkAuthority{folder: t.TempDir(), now: time.Now}.certify(one.covered)
		require.NoError(t, certifyErr)

		request := httpapi.LinkAccept{Address: "hq.example",
			TLS: httpapi.LinkTLSFiles,
			TLSFiles: &httpapi.LinkTLSFilePaths{
				Certificate: made.Certificate, Key: made.Key, Authority: made.Authorities[0],
			}}

		_, err = bench.links.AcceptLinks(t.Context(), who, "fractal", request, true)
		if !one.refused {
			require.NoError(t, err)

			continue
		}

		requireCode(t, err, httpfault.CodeRequestInvalid())
		require.ErrorContains(t, err, "0.0.0.0", "the refusal does not name the address to add")
	}
}

// TestLeaveKeepsTheKeyOfTheServer holds rule 20: the place goes, and the key
// the server above knows this one by stays.
func TestLeaveKeepsTheKeyOfTheServer(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	above := bench.joined(t, nil)

	certificates, err := bench.links.setup.authority.files()
	require.NoError(t, err)

	own := make([]any, 0, 1)
	for _, one := range certificates.Authorities {
		own = append(own, one)
	}

	require.Len(t, linkSetting[[]any](bench.settings(t), linkSettingAuthorities), len(own)+1,
		"the join does not trust the server above")

	require.NoError(t, os.MkdirAll(filepath.Join(bench.dataDir(), "jetstream"), 0o750))

	for name, content := range map[string]string{
		"identity.nk": "the key", "files-shares.json": "[]", "grant.json": "{}", "refusal.json": "{}",
		"jetstream/stream.db": "messages",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(bench.dataDir(), name), []byte(content), 0o600))
	}

	bench.answers(t, below(above, "hq/brno"))

	link, err := bench.links.LeaveLink(t.Context(), who, "fractal", false)
	require.NoError(t, err)
	require.Equal(t, httpapi.LinkStepNotConfigured, link.Procedure.Step)
	require.True(t, link.Enabled, "the module does not run after the leave")

	require.Equal(t, "the key", string(readFile(t, filepath.Join(bench.dataDir(), "identity.nk"))))
	require.FileExists(t, filepath.Join(bench.dataDir(), "files-shares.json"))
	require.NoFileExists(t, filepath.Join(bench.dataDir(), "grant.json"))
	require.NoFileExists(t, filepath.Join(bench.dataDir(), "refusal.json"))
	require.NoDirExists(t, filepath.Join(bench.dataDir(), "jetstream"))

	settings := bench.settings(t)
	require.NotContains(t, settings, linkSettingJoin)
	require.Equal(t, "brno", linkSetting[string](settings, linkSettingNodeID))
	require.Equal(t, own, linkSetting[[]any](settings, linkSettingAuthorities),
		"the link trusts more than the authority of this server")

	bench.answers(t, linkapi.Status{NodeID: "brno", NodePath: "brno", PublicKey: "UKEY"})

	before := bench.files(t)

	_, err = bench.links.LeaveLink(t.Context(), who, "fractal", false)
	require.NoError(t, err, "a second leave is refused")
	require.Equal(t, before, bench.files(t), "a second leave changed a file")
}

// mayControl reports whether the server above may operate a printer.
func (b *linkBench) mayControl(t *testing.T, node, device string) bool {
	t.Helper()

	return mayControl(t, b.graph, node, device)
}

func mayControl(t *testing.T, graph *authz.Store, node, device string) bool {
	t.Helper()

	who, err := authz.NewSubject(authz.TypeNode, node)
	require.NoError(t, err)

	object, err := authz.NewObject(authz.TypeDevice, device)
	require.NoError(t, err)

	allowed, err := graph.Can(t.Context(), who, authz.ActionOperate, object)
	require.NoError(t, err)

	return allowed
}

// TestAPrinterAddedLaterGetsNodeControl holds rules 24 to 27.
func TestAPrinterAddedLaterGetsNodeControl(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	parents := bench.links.setup.parents

	bench.printer(t, "p-first")

	above := bench.joined(t, func(r *httpapi.LinkJoin) { r.ParentAccess = httpapi.LinkParentAll })
	require.NoError(t, parents.settle(t.Context()))
	require.False(t, bench.mayControl(t, "hq", "p-first"), "a grant was written before the name above was known")

	bench.answers(t, below("tls://elsewhere:4222", "other/brno"))
	require.NoError(t, parents.settle(t.Context()))
	require.False(t, bench.mayControl(t, "other", "p-first"), "another server than the one of the join got a grant")

	bench.answers(t, below(above, "root/hq/brno"))
	require.NoError(t, parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-first"))
	require.False(t, bench.mayControl(t, "root", "p-first"), "a server further up got a grant")

	bench.printer(t, "p-later")
	require.NoError(t, parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-later"), "a printer added after the join is not controlled")

	person, err := authz.ParseSubject(who)
	require.NoError(t, err)
	node, err := authz.ParseSubject("node:hq")
	require.NoError(t, err)

	require.NoError(t, bench.graph.SetNodeControl(t.Context(), person, "p-first", node, false))
	require.NoError(t, parents.settle(t.Context()))
	require.False(t, bench.mayControl(t, "hq", "p-first"), "a printer a person switched off was switched on again")

	_, err = bench.links.LeaveLink(t.Context(), who, "fractal", false)
	require.NoError(t, err)
	require.False(t, bench.mayControl(t, "hq", "p-later"), "the server that was above still controls a printer")

	bench.printer(t, "p-after")
	require.NoError(t, parents.settle(t.Context()))
	require.False(t, bench.mayControl(t, "hq", "p-after"))
}

// TestOnlyTheSelectedPrintersAreControlled holds the two other values of
// parent_access in rule 24.
func TestOnlyTheSelectedPrintersAreControlled(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	bench.printer(t, "p-1")
	bench.printer(t, "p-2")

	address, _ := aParent(t)

	for _, request := range []httpapi.LinkJoin{
		{ParentAccess: httpapi.LinkParentSelected},
		{ParentAccess: httpapi.LinkParentSelected, Devices: []string{"p-unknown"}},
		{ParentAccess: httpapi.LinkParentAll, Devices: []string{"p-1"}},
	} {
		request.Address, request.Name = address, "brno"

		_, err := bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", request, true)
		requireCode(t, err, httpfault.CodeRequestInvalid())
	}

	above := bench.joined(t, func(r *httpapi.LinkJoin) {
		r.ParentAccess, r.Devices = httpapi.LinkParentSelected, []string{"p-1"}
	})
	bench.answers(t, below(above, "hq/brno"))
	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-1"))
	require.False(t, bench.mayControl(t, "hq", "p-2"))

	viewed := bench.joined(t, func(r *httpapi.LinkJoin) { r.ReplacePlace = true })
	bench.answers(t, below(viewed, "praha/brno"))
	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	require.False(t, bench.mayControl(t, "praha", "p-1"), "a join that shows the printers let them be controlled")
	require.False(t, bench.mayControl(t, "hq", "p-1"), "the join before it is still in force")
}

// TestAnArrivalWakesTheGrantsOfTheJoin is the way rule 27 reaches a printer: a
// real arrival, and none for a printer of another server.
func TestAnArrivalWakesTheGrantsOfTheJoin(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	arrivals := 0
	plane.printerArrived = func() { arrivals++ }

	linkOn(t, plane).announce(t, zabovresky, "hq")
	require.Zero(t, arrivals, "a printer of another server woke the grants")
	require.Len(t, plane.sourcedIDs(), 1)

	id := arriveThrough(t, plane, "xbuddy", connectorapi.Identity{Vendor: "Prusa", Model: "MK4", UnitUID: "FP-LOCAL"})
	require.Equal(t, 1, arrivals)
	require.NotContains(t, plane.sourcedIDs(), id)
}

// TestTheStepSaysWhatThePersonCanDo maps each status of the link to its step.
func TestTheStepSaysWhatThePersonCanDo(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	joins := map[string]any{linkSettingJoin: map[string]any{"address": "tls://hq:4222"}}

	uplink := func(state linkapi.UplinkState, reason string, code int, module string) *linkapi.Status {
		return &linkapi.Status{Uplink: &linkapi.Uplink{State: state, Reason: reason, Code: code, FaultCode: module}}
	}

	for name, one := range map[string]struct {
		settings map[string]any
		off      bool
		reading  *linkapi.Status
		step     string
		refusal  string
	}{
		"no server above":  {settings: map[string]any{}, step: httpapi.LinkStepNotConfigured},
		"just written":     {settings: joins, step: httpapi.LinkStepJoining},
		"switched off":     {settings: joins, off: true, step: httpapi.LinkStepUnreachable},
		"first try":        {settings: joins, reading: uplink("joining", "", 0, ""), step: httpapi.LinkStepJoining},
		"no way there":     {settings: joins, reading: uplink("joining", "refused", 0, ""), step: httpapi.LinkStepUnreachable},
		"connected":        {settings: joins, reading: uplink("connected", "", 0, ""), step: httpapi.LinkStepConnected},
		"lost":             {settings: joins, reading: uplink("lost", "eof", 0, ""), step: httpapi.LinkStepUnreachable},
		"waiting":          {settings: joins, reading: uplink("denied", "wait", 0x2031, ""), step: httpapi.LinkStepWaiting, refusal: "waiting"},
		"the name is used": {settings: joins, reading: uplink("denied", "taken", 0x2040, ""), step: httpapi.LinkStepRefused, refusal: "collision"},
		"a finer refusal":  {settings: joins, reading: uplink("denied", "taken", 0x2042, ""), step: httpapi.LinkStepRefused, refusal: "collision"},
		"no room now": {
			settings: joins, reading: uplink("denied", "later", 0x20, "com.prusa.fractal/JOIN_UNAVAILABLE"),
			step: httpapi.LinkStepJoining, refusal: "unavailable",
		},
		"removed":          {settings: joins, reading: uplink("denied", "no", 0x2050, ""), step: httpapi.LinkStepRefused, refusal: "removed"},
		"a bad token":      {settings: joins, reading: uplink("denied", "no", 0x2030, ""), step: httpapi.LinkStepRefused, refusal: "credential"},
		"an expired token": {settings: joins, reading: uplink("denied", "no", 0x2020, ""), step: httpapi.LinkStepJoining, refusal: "credential"},
		"refused by the module": {
			settings: joins, reading: uplink("denied", "no", 0, "com.prusa.fractal/GRANT_REFUSED"),
			step: httpapi.LinkStepRefused, refusal: "other",
		},
	} {
		step, reason := bench.links.setup.step(one.settings, !one.off, one.reading)
		require.Equal(t, one.step, step, name)
		require.Equal(t, one.refusal, bench.links.setup.recipe.refusal(one.reading), name)

		if one.reading != nil {
			require.Equal(t, one.reading.Uplink.Reason, reason, name)
		}
	}
}

// TestAnAcceptOfAJoinedServerKeepsItsPlace: the two blocks live beside each
// other, and both connections are encrypted or neither is.
func TestAnAcceptOfAJoinedServerKeepsItsPlace(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	who := bench.deployment.principal
	above := bench.joined(t, nil)
	trusted := linkSetting[[]any](bench.settings(t), linkSettingAuthorities)

	_, err := bench.links.AcceptLinks(t.Context(), who, "fractal", httpapi.LinkAccept{
		Address: "brno.example", TLS: httpapi.LinkTLSOff, AcceptCleartext: true,
	}, false)
	requireCode(t, err, httpfault.CodeLinkEncryptionDiffers())

	_, err = bench.links.AcceptLinks(t.Context(), who, "fractal",
		httpapi.LinkAccept{Address: "brno.example", AskFirst: new(false)}, false)
	require.NoError(t, err)

	settings := bench.settings(t)
	require.Equal(t, above, linkSetting[string](settings, linkSettingJoinAddress))
	require.Equal(t, "brno", linkSetting[string](settings, linkSettingNodeID), "the server lost its name")
	require.ElementsMatch(t, trusted, linkSetting[[]any](settings, linkSettingAuthorities))
	require.False(t, linkSetting[bool](settings, linkSettingAskFirst))

	_, err = bench.links.AcceptLinks(t.Context(), who, "fractal", httpapi.LinkAccept{Address: "brno.example:9"}, true)
	requireCode(t, err, httpfault.CodeRequestInvalid())
}

// TestAFailedJoinStartsTheLinkAgain: the module was stopped for the change, so
// a change that fails has to bring it back as it was.
func TestAFailedJoinStartsTheLinkAgain(t *testing.T) {
	t.Parallel()

	for name, broken := range map[string]func(*linkBench){
		"the record": func(b *linkBench) {
			b.links.setup.parents.record = refusingRecord{b.deployment.store}
		},
		"the settings": func(b *linkBench) {
			b.links.setup.store = &refusingSettings{Store: b.deployment.store, name: "praha"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench := aLinkBench(t, "")
			first, signed := aParent(t)
			bench.joined(t, func(r *httpapi.LinkJoin) {
				r.Address, r.Fingerprint = first, certificateFingerprint(signed)
				r.ParentAccess = httpapi.LinkParentAll
			})

			before := bench.settings(t)
			joined, _, err := bench.deployment.store.LinkParent()
			require.NoError(t, err)

			broken(bench)

			address, signer := aParent(t)
			_, err = bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", httpapi.LinkJoin{
				Address: address, Name: "praha", Fingerprint: certificateFingerprint(signer), ReplacePlace: true,
			}, false)
			require.Error(t, err)

			link, err := bench.links.GetLink(t.Context(), bench.deployment.principal, "fractal")
			require.NoError(t, err)
			require.True(t, link.Enabled, "the link stays stopped after a failed join")
			require.Equal(t, before, bench.settings(t))

			trusted := linkSetting[[]any](before, linkSettingAuthorities)
			kept, err := readCertificate(trusted[1].(string))
			require.NoError(t, err)
			require.True(t, kept.Equal(signed), "the link no longer trusts the server it is under")

			after, _, err := bench.deployment.store.LinkParent()
			require.NoError(t, err)
			require.Equal(t, joined, after, "the record names the server the join failed for")
		})
	}
}

// movedSettings makes the module report the server above it joins now, and lets
// the core look at it, before the operation that moved it is done.
type movedSettings struct {
	*resource.Store

	name  string
	moved func()
}

func (s *movedSettings) Apply(
	ctx context.Context, principal string, instance ref.Ref, desired httpapi.ResourceSpec, pre httpapi.Precondition,
) (httpapi.ApplyResult, error) {
	result, err := s.Store.Apply(ctx, principal, instance, desired, pre)

	settings, decodeErr := decodeLinkSettings(json.RawMessage(desired.Config))
	if err == nil && decodeErr == nil && !pre.DryRun && linkSetting[string](settings, linkSettingNodeID) == s.name {
		s.moved()
	}

	return result, err
}

// TestAFailedJoinKeepsTheChoiceBeforeIt holds rule 29: the module runs with the
// new address before the record is written, and a look in between must not end
// the join that stays in force.
func TestAFailedJoinKeepsTheChoiceBeforeIt(t *testing.T) {
	t.Parallel()

	bench, above := controlled(t)
	setup := bench.links.setup

	before, _, err := bench.deployment.store.LinkParent()
	require.NoError(t, err)

	address, signer := aParent(t)
	looked := false

	setup.store = &movedSettings{Store: bench.deployment.store, name: "praha", moved: func() {
		bench.answers(t, below("tls://"+address, "centre/praha"))
		require.NoError(t, setup.parents.settle(t.Context()))

		looked, setup.parents.record = true, refusingRecord{bench.deployment.store}
	}}

	_, err = bench.links.JoinLink(t.Context(), bench.deployment.principal, "fractal", httpapi.LinkJoin{
		Address: address, Name: "praha", Fingerprint: certificateFingerprint(signer), ReplacePlace: true,
	}, false)
	require.Error(t, err)
	require.True(t, looked)

	setup.parents.record = bench.deployment.store
	bench.answers(t, below(above, "hq/brno"))
	require.NoError(t, setup.parents.settle(t.Context()))

	after, _, err := bench.deployment.store.LinkParent()
	require.NoError(t, err)
	require.Equal(t, before, after, "a join that failed ended the choice of the one before it")
	require.True(t, bench.mayControl(t, "hq", "p-1"), "a join that failed took the control back")

	// The looks go on after the operation.
	bench.printer(t, "p-later")
	require.NoError(t, setup.parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-later"))
}

// refusingRecord cannot write what a join decided.
type refusingRecord struct{ *resource.Store }

func (refusingRecord) RecordLinkParent(*resource.LinkParent) error { return os.ErrPermission }

// refusingSettings cannot write the settings of a server with this name.
type refusingSettings struct {
	*resource.Store

	name string
}

func (s *refusingSettings) Apply(
	ctx context.Context, principal string, instance ref.Ref, desired httpapi.ResourceSpec, pre httpapi.Precondition,
) (httpapi.ApplyResult, error) {
	settings, err := decodeLinkSettings(json.RawMessage(desired.Config))
	if err == nil && !pre.DryRun && linkSetting[string](settings, linkSettingNodeID) == s.name {
		err = os.ErrPermission
	}

	if err != nil {
		return httpapi.ApplyResult{}, err
	}

	return s.Store.Apply(ctx, principal, instance, desired, pre)
}

func TestAServerIsNamedAfterItsAddress(t *testing.T) {
	t.Parallel()

	for host, want := range map[string]string{
		"hq.example.com": "hq", "192.168.1.5": "192-168-1-5", "fd00::5": "fd00--5", "local.example": "server",
		strings.Repeat("a", 63) + ".example": strings.Repeat("a", 63),
	} {
		require.Equal(t, want, nodeNameOf(host), host)
	}
}
