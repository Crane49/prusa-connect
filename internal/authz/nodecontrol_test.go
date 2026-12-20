package authz

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	alphaOperator = "device:p-alpha#operator@node:hq"
	betaOperator  = "device:p-beta#operator@node:hq"
	storageViewer = "resource_kind:storage#viewer@node:hq"
)

// heldTexts is every tuple of the graph that names node:hq.
func heldTexts(t *testing.T, store *Store) []string {
	t.Helper()

	tuples, err := store.Tuples(t.Context())
	require.NoError(t, err)

	var out []string

	for _, tuple := range tupleTexts(tuples) {
		if tuple == alphaOperator || tuple == betaOperator || tuple == storageViewer {
			out = append(out, tuple)
		}
	}

	slices.Sort(out)

	return out
}

// Control from above writes operator on the printer and viewer on the storage
// together, and off keeps the storage viewer while another printer still lets
// the node in, whether or not the caller administers that printer.
func TestNodeControlKeepsTheStorageGrantWhileAnyPrinterNeedsIt(t *testing.T) {
	t.Parallel()

	forEachEngine(t, func(t *testing.T, e engine) {
		store := seedFixture(t, e)
		root, audit := subjectOf(t, "user:root"), subjectOf(t, "service_account:audit")
		node := subjectOf(t, "node:hq")

		require.NoError(t, store.SetNodeControl(t.Context(), root, "p-alpha", node, true))
		require.NoError(t, store.SetNodeControl(t.Context(), root, "p-beta", node, true))
		require.Equal(t, []string{alphaOperator, betaOperator, storageViewer}, heldTexts(t, store))

		// audit administers p-alpha alone, and cannot see the grant on p-beta.
		require.NoError(t, store.SetNodeControl(t.Context(), audit, "p-alpha", node, false))
		require.Equal(t, []string{betaOperator, storageViewer}, heldTexts(t, store),
			"the storage grant went while another printer still lets the node in")

		require.NoError(t, store.SetNodeControl(t.Context(), root, "p-beta", node, false))
		require.Empty(t, heldTexts(t, store), "the storage grant stayed with no printer left")
	})
}

// Only who administers the printer sets control from above, and only a node
// is given it.
func TestNodeControlIsRefusedToWhoDoesNotAdministerThePrinter(t *testing.T) {
	t.Parallel()

	forEachEngine(t, func(t *testing.T, e engine) {
		store := seedFixture(t, e)
		node := subjectOf(t, "node:hq")

		require.Error(t, store.SetNodeControl(t.Context(), subjectOf(t, "user:mallory"), "p-alpha", node, true))
		require.Error(t, store.SetNodeControl(t.Context(), subjectOf(t, "service_account:audit"), "p-beta", node, true))
		require.Error(t, store.SetNodeControl(t.Context(), subjectOf(t, "user:root"), "p-alpha",
			subjectOf(t, "user:mallory"), true), "a person was given control from above")
		require.Empty(t, heldTexts(t, store))
	})
}
