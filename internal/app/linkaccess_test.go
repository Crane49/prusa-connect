package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/linkapi"
)

// allow changes what the server above may do, and answers what the link says.
func (b *linkBench) allow(t *testing.T, access string, devices ...string) *httpapi.LinkProcedure {
	t.Helper()

	link, err := b.links.SetLinkAccess(t.Context(), b.deployment.principal, "fractal",
		httpapi.LinkAccess{ParentAccess: access, Devices: devices}, false)
	require.NoError(t, err)

	return link.Procedure
}

// TestTheAccessOfTheServerAboveChangesAfterTheJoin holds ADR-20261222-34r rule
// 30.
func TestTheAccessOfTheServerAboveChangesAfterTheJoin(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	bench.printer(t, "p-1")
	bench.printer(t, "p-2")

	above := bench.joined(t, nil)
	bench.answers(t, below(above, "hq/brno"))

	before := bench.settings(t)
	controls := func(want1, want2 bool, message string) {
		t.Helper()
		require.Equal(t, want1, bench.mayControl(t, "hq", "p-1"), message)
		require.Equal(t, want2, bench.mayControl(t, "hq", "p-2"), message)
	}
	controls(false, false, "a join that shows the printers let them be controlled")

	require.Equal(t, httpapi.LinkParentAll, bench.allow(t, httpapi.LinkParentAll).ParentAccess)
	controls(true, true, "all")

	bench.printer(t, "p-3")
	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-3"), "a printer added after the change is not controlled")

	require.Equal(t, httpapi.LinkParentSelected, bench.allow(t, httpapi.LinkParentSelected, "p-1").ParentAccess)
	controls(true, false, "selected p-1")
	require.False(t, bench.mayControl(t, "hq", "p-3"))

	person, err := authz.ParseSubject(bench.deployment.principal)
	require.NoError(t, err)
	node, err := authz.ParseSubject("node:hq")
	require.NoError(t, err)
	require.NoError(t, bench.graph.SetNodeControl(t.Context(), person, "p-1", node, false))

	bench.allow(t, httpapi.LinkParentSelected, "p-1", "p-2")
	controls(true, true, "a printer the request names is not controlled")

	require.Equal(t, httpapi.LinkParentView, bench.allow(t, httpapi.LinkParentView).ParentAccess)
	controls(false, false, "view")
	require.Equal(t, before, bench.settings(t), "the settings of the link changed")

	// Without a connection the grants wait for it.
	bench.answers(t, linkapi.Status{NodeID: "brno", PublicKey: "UKEY", Uplink: &linkapi.Uplink{
		Address: above, State: linkapi.UplinkLost,
	}})
	bench.allow(t, httpapi.LinkParentAll)
	controls(false, false, "a grant was written before the name above was known")

	bench.answers(t, below(above, "hq/brno"))
	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	controls(true, true, "the grants did not follow the connection")
}

// TestTheAccessIsDecidedForAServerPutResourceNamed: no join recorded anything
// for that server, and the operation decides it all the same.
func TestTheAccessIsDecidedForAServerPutResourceNamed(t *testing.T) {
	t.Parallel()

	bench, _ := controlled(t)
	bench.put(t, func(settings map[string]any) {
		settings[linkSettingJoin] = map[string]any{"address": "tls://elsewhere:4222"}
	})
	bench.answers(t, below("tls://elsewhere:4222", "centre/brno"))

	link, err := bench.links.GetLink(t.Context(), bench.deployment.principal, "fractal")
	require.NoError(t, err)
	require.Empty(t, link.Procedure.ParentAccess, "the choice for another server is shown for this one")

	require.Equal(t, httpapi.LinkParentSelected, bench.allow(t, httpapi.LinkParentSelected, "p-1").ParentAccess)
	require.True(t, bench.mayControl(t, "centre", "p-1"))
	require.False(t, bench.mayControl(t, "hq", "p-1"), "the server before this one still controls a printer")
}

// TestTheAccessIsRefused holds the refusals of rule 30, and that a dry run
// writes nothing.
func TestTheAccessIsRefused(t *testing.T) {
	t.Parallel()

	alone := aLinkBench(t, "")
	who := alone.deployment.principal

	for _, dryRun := range []bool{true, false} {
		_, err := alone.links.SetLinkAccess(t.Context(), who, "fractal",
			httpapi.LinkAccess{ParentAccess: httpapi.LinkParentAll}, dryRun)
		requireCode(t, err, httpfault.CodeLinkNotJoined())
	}

	bench, _ := controlled(t)
	before, granted := bench.files(t), bench.grants(t)

	for _, one := range []httpapi.LinkAccess{
		{ParentAccess: httpapi.LinkParentSelected},
		{ParentAccess: httpapi.LinkParentSelected, Devices: []string{"p-unknown"}},
		{ParentAccess: httpapi.LinkParentAll, Devices: []string{"p-1"}},
	} {
		_, err := bench.links.SetLinkAccess(t.Context(), who, "fractal", one, false)
		requireCode(t, err, httpfault.CodeRequestInvalid())
	}

	link, err := bench.links.SetLinkAccess(t.Context(), who, "fractal",
		httpapi.LinkAccess{ParentAccess: httpapi.LinkParentView}, true)
	require.NoError(t, err)
	require.Equal(t, httpapi.LinkParentView, link.Procedure.ParentAccess, "a dry run does not say what would change")

	for _, graph := range []decidingGraph{{allowed: false}, {allowed: true, notAdmin: true}} {
		bench.links.setup.installer.graph = graph

		for _, dryRun := range []bool{true, false} {
			_, err = bench.links.SetLinkAccess(t.Context(), who, "fractal",
				httpapi.LinkAccess{ParentAccess: httpapi.LinkParentView}, dryRun)
			requireCode(t, err, authz.CodeAccessDenied())
		}
	}

	require.Equal(t, before, bench.files(t))
	require.Equal(t, granted, bench.grants(t))
}

// switchControl sets node control of one printer as a person does it.
func (b *linkBench) switchControl(t *testing.T, node, device string, on bool) {
	t.Helper()

	person, err := authz.ParseSubject(b.deployment.principal)
	require.NoError(t, err)

	above, err := authz.NewSubject(authz.TypeNode, node)
	require.NoError(t, err)

	require.NoError(t, b.graph.SetNodeControl(t.Context(), person, device, above, on))
}

// TestAGrantOfThePrinterSwitchEndsWithTheChoice holds rules 26 and 30 for a
// grant a person wrote with set-node-control, which the record does not name.
func TestAGrantOfThePrinterSwitchEndsWithTheChoice(t *testing.T) {
	t.Parallel()

	// The server above under view, which controls p-1 by the switch alone.
	viewed := func(t *testing.T) (*linkBench, string) {
		t.Helper()

		bench := aLinkBench(t, "")
		bench.printer(t, "p-1")
		bench.printer(t, "p-2")

		above := bench.joined(t, nil)
		bench.answers(t, below(above, "hq/brno"))
		require.NoError(t, bench.links.setup.parents.settle(t.Context()))

		bench.switchControl(t, "hq", "p-1", true)
		require.NoError(t, bench.links.setup.parents.settle(t.Context()))
		require.True(t, bench.mayControl(t, "hq", "p-1"), "a look took back what a person switched on")

		return bench, above
	}

	leave := func(t *testing.T, b *linkBench) {
		t.Helper()

		_, err := b.links.LeaveLink(t.Context(), b.deployment.principal, "fractal", false)
		require.NoError(t, err)
	}

	for name, end := range map[string]func(*testing.T, *linkBench, string){
		"view": func(t *testing.T, b *linkBench, _ string) {
			t.Helper()
			b.allow(t, httpapi.LinkParentView)
		},
		"view while the connection is lost": func(t *testing.T, b *linkBench, above string) {
			t.Helper()

			lost := below(above, "hq/brno")
			lost.Uplink.State = linkapi.UplinkLost
			b.answers(t, lost)
			b.allow(t, httpapi.LinkParentView)
		},
		"another printer selected": func(t *testing.T, b *linkBench, _ string) {
			t.Helper()
			b.allow(t, httpapi.LinkParentSelected, "p-2")
			require.True(t, b.mayControl(t, "hq", "p-2"))
		},
		"leave": func(t *testing.T, b *linkBench, _ string) {
			t.Helper()
			leave(t, b)
			require.False(t, b.recorded(t))
		},
		"leave with no record": func(t *testing.T, b *linkBench, _ string) {
			t.Helper()
			require.NoError(t, b.deployment.store.RecordLinkParent(nil))
			leave(t, b)
			require.False(t, b.recorded(t))
		},
		"another server above": func(t *testing.T, b *linkBench, _ string) {
			t.Helper()
			b.answers(t, below("tls://elsewhere:4222", "centre/brno"))
			require.NoError(t, b.links.setup.parents.settle(t.Context()))
		},
		"a join of another server": func(t *testing.T, b *linkBench, _ string) {
			t.Helper()
			b.joined(t, func(r *httpapi.LinkJoin) { r.ReplacePlace = true })
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			bench, above := viewed(t)
			end(t, bench, above)
			require.False(t, bench.mayControl(t, "hq", "p-1"), "the server above still controls a printer")
		})
	}

	bench, _ := viewed(t)
	bench.allow(t, httpapi.LinkParentAll)
	require.True(t, bench.mayControl(t, "hq", "p-1"))
	bench.allow(t, httpapi.LinkParentSelected, "p-1")
	require.True(t, bench.mayControl(t, "hq", "p-1"), "a printer the choice names lost its control")
}

// TestAllKeepsAPrinterSwitchedOff holds rules 27 and 30: only a request that
// names a printer switches it on again.
func TestAllKeepsAPrinterSwitchedOff(t *testing.T) {
	t.Parallel()

	bench, _ := controlled(t)
	bench.printer(t, "p-2")
	require.NoError(t, bench.links.setup.parents.settle(t.Context()))
	bench.switchControl(t, "hq", "p-1", false)

	bench.allow(t, httpapi.LinkParentAll)
	require.False(t, bench.mayControl(t, "hq", "p-1"), "the same choice again switched a printer on")
	require.True(t, bench.mayControl(t, "hq", "p-2"))

	bench.allow(t, httpapi.LinkParentSelected, "p-1")
	require.True(t, bench.mayControl(t, "hq", "p-1"), "a printer the request names stays off")

	bench.switchControl(t, "hq", "p-1", false)
	bench.allow(t, httpapi.LinkParentAll)
	require.False(t, bench.mayControl(t, "hq", "p-1"), "a wider choice switched a printer on")
	require.True(t, bench.mayControl(t, "hq", "p-2"))

	bench.allow(t, httpapi.LinkParentView)
	bench.allow(t, httpapi.LinkParentAll)
	require.True(t, bench.mayControl(t, "hq", "p-1"), "control given after none does not cover every printer")
}

// TestTheChoiceOutlivesTheRoleOfItsPerson holds rule 26: the core writes and
// takes back the grants with its own authority.
func TestTheChoiceOutlivesTheRoleOfItsPerson(t *testing.T) {
	t.Parallel()

	bench, _ := controlled(t)
	parents := bench.links.setup.parents

	held, _, err := bench.deployment.store.LinkParent()
	require.NoError(t, err)

	held.By = "user:gone"
	require.NoError(t, bench.deployment.store.RecordLinkParent(&held))

	bench.printer(t, "p-later")
	require.NoError(t, parents.settle(t.Context()))
	require.True(t, bench.mayControl(t, "hq", "p-later"), "a printer added later waits for a person who is gone")

	bench.answers(t, linkapi.Status{NodeID: "brno", NodePath: "brno", PublicKey: "UKEY"})
	require.NoError(t, parents.settle(t.Context()))
	require.False(t, bench.mayControl(t, "hq", "p-1"), "the control waits for a person who is gone")
	require.False(t, bench.recorded(t))
}

// TestAllNeedsEveryPrinter holds rule 25 for two administrators, one of whom is
// kept off a printer. The core writes the grants with its own authority, so the
// graph does not refuse that person later.
func TestAllNeedsEveryPrinter(t *testing.T) {
	t.Parallel()

	bench := aLinkBench(t, "")
	bench.printer(t, "p-1")
	bench.printer(t, "p-2")

	ctx, first := t.Context(), bench.deployment.principal

	require.NoError(
		t,
		bench.graph.SetOrgRole(ctx, bench.person(t, first), bench.person(t, "user:second"), authz.RelAdmin),
	)

	printer, err := authz.NewObject(authz.TypeDevice, "p-2")
	require.NoError(t, err)
	kept, err := authz.NewTuple(printer, authz.RelBlocked, bench.person(t, "user:second"))
	require.NoError(t, err)
	_, err = bench.graph.WriteGrant(ctx, bench.person(t, first), kept)
	require.NoError(t, err)

	above := bench.joined(t, nil)
	bench.answers(t, below(above, "hq/brno"))

	address, signer := aParent(t)
	before := bench.files(t)

	for _, dryRun := range []bool{true, false} {
		_, err = bench.links.SetLinkAccess(ctx, "user:second", "fractal",
			httpapi.LinkAccess{ParentAccess: httpapi.LinkParentAll}, dryRun)
		requireCode(t, err, httpfault.CodeRequestInvalid())

		_, err = bench.links.JoinLink(ctx, "user:second", "fractal", httpapi.LinkJoin{
			Address: address, Name: "brno", Fingerprint: certificateFingerprint(signer), ReplacePlace: true,
			ParentAccess: httpapi.LinkParentAll,
		}, dryRun)
		requireCode(t, err, httpfault.CodeRequestInvalid())
	}

	require.Equal(t, before, bench.files(t))
	require.False(t, bench.mayControl(t, "hq", "p-2"))

	_, err = bench.links.SetLinkAccess(ctx, "user:second", "fractal",
		httpapi.LinkAccess{ParentAccess: httpapi.LinkParentSelected, Devices: []string{"p-1"}}, false)
	require.NoError(t, err)
	require.True(t, bench.mayControl(t, "hq", "p-1"))

	bench.allow(t, httpapi.LinkParentAll)
	require.True(t, bench.mayControl(t, "hq", "p-2"), "an administrator of every printer may not choose all")
}

// person is a principal as the graph takes it.
func (b *linkBench) person(t *testing.T, principal string) authz.Subject {
	t.Helper()

	who, err := authz.ParseSubject(principal)
	require.NoError(t, err)

	return who
}

// TestTheServerAboveActsAsItself holds rule 35: with command_principal set to
// self a command from above has the rights of the module, so no parent_access
// limits it.
func TestTheServerAboveActsAsItself(t *testing.T) {
	t.Parallel()

	const principal = linkSettingPrincipal

	bench, above := controlled(t)
	who := bench.deployment.principal
	choice := httpapi.LinkAccess{ParentAccess: httpapi.LinkParentView}
	self := func(settings map[string]any) { settings[principal] = "self" }

	bench.put(t, self)
	bench.answers(t, below(above, "hq/brno"))

	link, err := bench.links.SetLinkAccess(t.Context(), who, "fractal", choice, true)
	require.NoError(t, err)
	require.Equal(t, []string{principal}, link.Procedure.Resets, "the dry run does not name the change")
	require.Equal(t, "self", bench.settings(t)[principal], "a dry run changed the settings")

	link, err = bench.links.SetLinkAccess(t.Context(), who, "fractal", choice, false)
	require.NoError(t, err)
	require.Empty(t, link.Procedure.Resets)
	require.Equal(t, httpapi.LinkParentView, link.Procedure.ParentAccess)
	require.NotContains(t, bench.settings(t), principal)
	require.False(t, bench.mayControl(t, "hq", "p-1"))

	join, signer := anOpenParent(t)
	join.Fingerprint, join.ReplacePlace = certificateFingerprint(signer), true

	bench.put(t, self)
	bench.answers(t, below(above, "hq/brno"))

	link, err = bench.links.JoinLink(t.Context(), who, "fractal", join, true)
	require.NoError(t, err)
	require.Equal(t, []string{principal}, link.Procedure.Resets)

	_, err = bench.links.JoinLink(t.Context(), who, "fractal", join, false)
	require.NoError(t, err)
	require.NotContains(t, bench.settings(t), principal)

	bench.put(t, func(settings map[string]any) { settings[principal] = "node" })

	link, err = bench.links.SetLinkAccess(t.Context(), who, "fractal", choice, true)
	require.NoError(t, err)
	require.Empty(t, link.Procedure.Resets, "the value the procedure wants is reported as a change")
}
