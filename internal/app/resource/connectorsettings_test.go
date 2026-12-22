package resource_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
)

// TestStoredConnectorSettingsAreWrittenAndReadBack writes one connector's
// settings, reads them back, and removes them, leaving the other members of
// the overlay as they were.
func TestStoredConnectorSettingsAreWrittenAndReadBack(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	require.NoError(t, h.store.Reload(t.Context()))
	require.NoError(t, h.store.RecordAllowedOrigins([]string{"https://slicer.example"}))

	stored, version, err := h.store.ReadConnectorSettings(t.Context(), owner)
	require.NoError(t, err)
	require.Empty(t, stored)
	require.NotEmpty(t, version)

	settings := map[string]json.RawMessage{"website_api": json.RawMessage(`true`)}

	next, err := h.store.RecordConnectorSettings(t.Context(), owner, "formlabs", settings,
		httpapi.Precondition{IfMatch: []string{version}})
	require.NoError(t, err)
	require.NotEqual(t, version, next, "a write left the overlay's version as it was")

	all, err := h.store.ConnectorSettings()
	require.NoError(t, err)
	require.JSONEq(t, `true`, string(all["formlabs"]["website_api"]))

	origins, err := h.store.AllowedOrigins()
	require.NoError(t, err)
	require.Equal(t, []string{"https://slicer.example"}, origins, "the write changed another member of the file")

	content, err := os.ReadFile(h.paths.Overlay)
	require.NoError(t, err)
	require.Contains(t, string(content), `"connectors"`)

	_, err = h.store.RecordConnectorSettings(t.Context(), owner, "formlabs", nil,
		httpapi.Precondition{IfMatch: []string{next}})
	require.NoError(t, err)

	all, err = h.store.ConnectorSettings()
	require.NoError(t, err)
	require.Empty(t, all)
}

// TestAStaleVersionStoresNothing keeps a write from undoing one it never read.
func TestAStaleVersionStoresNothing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	require.NoError(t, h.store.Reload(t.Context()))

	_, version, err := h.store.ReadConnectorSettings(t.Context(), owner)
	require.NoError(t, err)

	_, err = h.store.RecordConnectorSettings(t.Context(), owner, "formlabs",
		map[string]json.RawMessage{"website_api": json.RawMessage(`true`)},
		httpapi.Precondition{IfMatch: []string{version + "0"}})
	require.Error(t, err)

	all, err := h.store.ConnectorSettings()
	require.NoError(t, err)
	require.Empty(t, all)
}

// TestConnectorSettingsTakeConfigureResource holds ADR-20261221-rzv rule 7: a
// viewer of the driver kind, and a caller with no grant, neither read nor
// store them.
func TestConnectorSettingsTakeConfigureResource(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	require.NoError(t, h.store.Reload(t.Context()))

	const reader = "user:reader"

	require.NoError(t, h.graph.Write(t.Context(), h.tuple(ref.KindDriver, authz.RelViewer, reader)))

	for _, who := range []string{reader, stranger} {
		_, _, err := h.store.ReadConnectorSettings(t.Context(), who)
		require.Error(t, err, "%s read the connector settings", who)

		_, err = h.store.RecordConnectorSettings(t.Context(), who, "formlabs",
			map[string]json.RawMessage{"website_api": json.RawMessage(`true`)},
			httpapi.Precondition{IfMatchAny: true})
		require.Error(t, err, "%s stored connector settings", who)
	}
}
