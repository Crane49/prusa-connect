package resourcehost

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
)

// ClearData deletes what an instance keeps in its data directory under root,
// except the files named in keep. The file that names the module the
// directory belongs to always stays. The caller has stopped the instance: a
// running module would write the files again. A directory that does not exist
// is already clear.
func ClearData(root string, instance ref.Ref, keep []string) error {
	dir, entries, err := dataOf(root, instance, keep)
	if err != nil {
		return err
	}

	for _, name := range entries {
		if err = os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("clear the data directory: %w", err)
		}
	}

	return nil
}

// HoldsData reports whether an instance keeps anything ClearData would delete.
func HoldsData(root string, instance ref.Ref, keep []string) (bool, error) {
	_, entries, err := dataOf(root, instance, keep)

	return len(entries) > 0, err
}

// dataOf lists what the data directory holds beside the files to keep. A data
// directory that is a link is refused, as at a start: the files behind it are
// not the module's.
func dataOf(root string, instance ref.Ref, keep []string) (string, []string, error) {
	if root == "" {
		return "", nil, errNoDataRoot
	}

	dir, err := DataPath(root, instance)
	if err != nil {
		return "", nil, err
	}

	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return dir, nil, nil
	}

	if err != nil {
		return "", nil, fmt.Errorf("read the data directory: %w", err)
	}

	if !info.IsDir() {
		return "", nil, fmt.Errorf("the data directory %s is not a directory: %w", dir, fs.ErrInvalid)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, fmt.Errorf("list the data directory: %w", err)
	}

	var names []string

	for _, entry := range entries {
		if name := entry.Name(); name != ownerFile && !slices.Contains(keep, name) {
			names = append(names, name)
		}
	}

	return dir, names, nil
}
