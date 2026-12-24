package resource_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/resource"
)

// TestTheRecordOfAJoinIsWrittenReadBackAndRemoved holds the member of the
// overlay a join writes and a leave takes away, beside a switch of another
// page that neither may touch.
func TestTheRecordOfAJoinIsWrittenReadBackAndRemoved(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	require.NoError(t, h.store.RecordMarketplaceEnabled(true))

	_, held, err := h.store.LinkParent()
	require.NoError(t, err)
	require.False(t, held)

	joined := resource.LinkParent{
		Address: "tls://hq:4222", Access: "selected", Devices: []string{"p-1"},
		By: "user:owner", Node: "hq", Given: []string{"p-1"},
	}
	require.NoError(t, h.store.RecordLinkParent(&joined))

	read, held, err := h.store.LinkParent()
	require.NoError(t, err)
	require.True(t, held)
	require.Equal(t, joined, read)

	require.NoError(t, h.store.RecordLinkParent(nil))

	_, held, err = h.store.LinkParent()
	require.NoError(t, err)
	require.False(t, held)

	enabled, recorded, err := h.store.MarketplaceEnabled()
	require.NoError(t, err)
	require.True(t, recorded && enabled)
}
