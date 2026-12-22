package manifest_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/manifest"
)

// linkWith is a link module's manifest with the given devices block.
func linkWith(block string) string {
	return `{"name":"fractal","kind":"link","license":"MIT","version":"1.0.0","contract_major":1,` +
		`"devices":` + block + `}`
}

// ADR-20261219-5m2 rule 1: a link module that announces devices says their
// baseline in its manifest.
func TestALinkModuleSaysWhatItsDevicesMayDo(t *testing.T) {
	t.Parallel()

	held, err := manifest.Parse("module.yaml",
		[]byte(linkWith(`{"baseline": {"core.command.pause_print": {"flag": true}}}`)), decode)
	if err != nil {
		t.Fatalf("a devices block was refused: %v", err)
	}

	if held.Devices == nil || !strings.Contains(string(held.Devices.Baseline), "pause_print") {
		t.Fatalf("read %+v", held.Devices)
	}
}

func TestADevicesBlockIsHeldToItsShapeAndKind(t *testing.T) {
	t.Parallel()

	for name, document := range map[string]string{
		"no baseline":            linkWith(`{}`),
		"a list for a mapping":   linkWith(`{"baseline": []}`),
		"a key it does not read": linkWith(`{"baseline": {}, "ceiling": {}}`),
		"a block on another kind": strings.Replace(
			linkWith(`{"baseline": {}}`), `"kind":"link"`, `"kind":"module"`, 1),
		"a link with no process": strings.Replace(
			linkWith(`{"baseline": {}}`), `"contract_major":1,`, ``, 1),
	} {
		_, err := manifest.Parse("module.yaml", []byte(document), decode)
		if !errors.Is(err, manifest.ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
