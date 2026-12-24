package resourcehost_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/resourcehost"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
)

// TestClearingDataKeepsTheNamedFilesAndTheOwner: the owner file decides which
// module may use the directory, so a clear never frees it.
func TestClearingDataKeepsTheNamedFilesAndTheOwner(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	instance, err := ref.New(ref.KindLink, "fractal")
	require.NoError(t, err)

	keep := []string{"identity.nk"}

	require.NoError(t, resourcehost.ClearData(root, instance, keep), "nothing to clear is no error")

	dir := filepath.Join(root, "fractal")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "jetstream", "hq"), 0o750))

	for _, name := range []string{".owner", "identity.nk", "membership.json", "jetstream/hq/one"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600))
	}

	holds, err := resourcehost.HoldsData(root, instance, keep)
	require.NoError(t, err)
	require.True(t, holds)

	require.NoError(t, resourcehost.ClearData(root, instance, keep))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.FileExists(t, filepath.Join(dir, ".owner"))
	require.FileExists(t, filepath.Join(dir, "identity.nk"))

	holds, err = resourcehost.HoldsData(root, instance, keep)
	require.NoError(t, err)
	require.False(t, holds)
}

// TestClearingDataRefusesALink: the files behind a link are not the module's.
func TestClearingDataRefusesALink(t *testing.T) {
	t.Parallel()

	root, elsewhere := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(elsewhere, "mine"), nil, 0o600))
	require.NoError(t, os.Symlink(elsewhere, filepath.Join(root, "fractal")))

	instance, err := ref.New(ref.KindLink, "fractal")
	require.NoError(t, err)

	require.Error(t, resourcehost.ClearData(root, instance, nil))
	require.FileExists(t, filepath.Join(elsewhere, "mine"))
}
