package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/linkapi"
)

// keptRevocations is what the core reads of the file the module keeps its
// revocations in. TestTheCoreRecipeNamesThisModule in packages/fractal reads a
// file the module wrote with the same members.
type keptRevocations struct {
	Admissions []struct {
		NodeID  string `json:"nodeId"`
		Revoked bool   `json:"revoked"`
	} `json:"admissions"`
}

// refuseLostRevocations refuses to clear the data directory while the file of
// revocations, which stays, does not name every server the link reports as
// revoked. The module would admit the missing one again.
func (s *linkSetup) refuseLostRevocations(state linkState) error {
	if state.reading == nil {
		return nil
	}

	kept, err := readRevocations(filepath.Join(state.dataDir, s.recipe.RevocationsFile))

	for _, node := range state.reading.Nodes {
		if node.Admission != linkapi.AdmissionRevoked || kept[node.ID.String()] {
			continue
		}

		refused := httpfault.LinkRevocationsNotKept(s.instance.String())
		if err != nil {
			return refused.Wrap(err)
		}

		return refused
	}

	return nil
}

// readRevocations is the servers a file of revocations names. A file that is
// not there names none.
func readRevocations(path string) (map[string]bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]bool{}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read the revocations: %w", err)
	}

	var file keptRevocations
	if err = json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("decode the revocations: %w", err)
	}

	kept := make(map[string]bool, len(file.Admissions))

	for _, one := range file.Admissions {
		if one.Revoked {
			kept[one.NodeID] = true
		}
	}

	return kept, nil
}
