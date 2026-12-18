package dbstore_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/platform/auth/dbstore"
)

// A database no start wrote a mode into reads empty, and a second write
// replaces the first, on both engines.
func TestTheLoginModeKeepsTheLastStart(t *testing.T) {
	t.Parallel()

	forEachEngine(t, func(t *testing.T, e engine) {
		modes, err := dbstore.NewLoginMode(e.Open(t), e.Engine)
		require.NoError(t, err)

		mode, err := modes.Get(t.Context())
		require.NoError(t, err)
		require.Empty(t, mode)

		require.NoError(t, modes.Set(t.Context(), "local"))
		require.NoError(t, modes.Set(t.Context(), "issuer"))

		mode, err = modes.Get(t.Context())
		require.NoError(t, err)
		require.Equal(t, "issuer", mode)
	})
}
