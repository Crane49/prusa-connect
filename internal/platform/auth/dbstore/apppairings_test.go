package dbstore_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/platform/auth"
	"github.com/prusa3d/prusa-connect/internal/platform/auth/authtest"
	"github.com/prusa3d/prusa-connect/internal/platform/auth/dbstore"
)

// The table keeps the pairing contract on both engines, so a pairing one
// process opened can be approved and collected through another.
func TestTheDatabaseKeepsThePairingContract(t *testing.T) {
	t.Parallel()

	forEachEngine(t, func(t *testing.T, e engine) {
		authtest.AppPairingContract(t, func(t *testing.T) auth.AppPairingStore {
			t.Helper()

			store, err := dbstore.NewAppPairings(e.Open(t), e.Engine)
			require.NoError(t, err)

			return store
		})
	})
}

// Every row goes, a pending one created by a clock ahead of this one too, on
// both engines.
func TestDeletingTheAppPairingsTakesEveryRow(t *testing.T) {
	t.Parallel()

	forEachEngine(t, func(t *testing.T, e engine) {
		store, err := dbstore.NewAppPairings(e.Open(t), e.Engine)
		require.NoError(t, err)

		ahead := time.Now().Add(24 * time.Hour)

		for _, name := range []string{"one", "two"} {
			_, err = auth.RequestAppPairing(t.Context(), store, auth.AppPairingRequest{
				AppName: name, Scopes: []string{"read"},
			}, ahead)
			require.NoError(t, err)
		}

		removed, err := store.DeleteAppPairings(t.Context())
		require.NoError(t, err)
		require.Equal(t, 2, removed)

		waiting, err := store.CountAppPairings(t.Context(), time.Now())
		require.NoError(t, err)
		require.Zero(t, waiting)
	})
}
