package natsbind

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
)

// removalsFile holds the removals of nodes below that this node sends again
// when it answers an RBR, so a restart does not forget them
// (ADR-20261219-3jt rule 15).
const removalsFile = "removals.json"

// unreadableSuffix names the copy of a removalsFile that cannot be decoded.
// It is moved aside before the node writes the file again, so an operator can
// still read what it held.
const unreadableSuffix = ".unreadable"

// LoadRemovals returns the removals in removalsFile, oldest first. With no
// file there are none. A file that cannot be decoded is moved aside, and the
// error names where. It implements RemovalStore of sdk/fractal/node.
func (b *Binding) LoadRemovals() ([]fractal.LOS, error) {
	path := filepath.Join(b.cfg.DataDir, removalsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var kept []fractal.LOS
	if err = json.Unmarshal(data, &kept); err != nil {
		aside := path + unreadableSuffix
		if moveErr := os.Rename(path, aside); moveErr != nil {
			return nil, fmt.Errorf("decode %s: %w, and it cannot be moved aside: %w", path, err, moveErr)
		}
		return nil, fmt.Errorf("decode %s, moved aside to %s: %w", path, aside, err)
	}
	return kept, nil
}

// SaveRemovals replaces the content of removalsFile with removals. It returns
// once a power loss no longer loses them.
func (b *Binding) SaveRemovals(removals []fractal.LOS) error {
	data, err := json.Marshal(removals)
	if err != nil {
		return fmt.Errorf("encode the removals: %w", err)
	}
	return writeAtomic(b.cfg.DataDir, removalsFile, data)
}
