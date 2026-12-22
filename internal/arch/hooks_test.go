package arch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The commit gates are installed and not running.
//
// .githooks/ holds them, and git runs them only where core.hooksPath names that
// directory. The frontend's `pnpm install` is the automatic install, through
// its `prepare` script. A second tool that sets core.hooksPath to a directory
// of its own takes every hook in .githooks/ out of the run, and two fix commits
// once reached this branch with no Changelog: trailer in that state.
//
// What these cases hold is the wiring. Whether the hooks run is proved by
// running them, in scripts/check-hooks.sh, which .githooks/pre-push calls. It
// cannot be proved here: `sh` is not on a Windows PATH outside a git shell, so
// a Go test that shelled out would skip on the machine this was written on, and
// a skip is the failure this whole section is about.
const (
	repoHooksDir = ".githooks"
	hooksScript  = "scripts/check-hooks.sh"
)

// TestThePrepareScriptInstallsTheRepositoryHooks reads the setting out of the
// frontend's own package.json. The relative path resolves against the root of
// each worktree, which is why a worktree that never ran `pnpm install` still
// has the hooks.
func TestThePrepareScriptInstallsTheRepositoryHooks(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)

	body, err := os.ReadFile(filepath.Join(root, "frontend/package.json"))
	if err != nil {
		t.Fatalf("read frontend/package.json: %v", err)
	}

	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}

	if unmarshalErr := json.Unmarshal(body, &pkg); unmarshalErr != nil {
		t.Fatalf("parse frontend/package.json: %v", unmarshalErr)
	}

	requireScanned(t, "scripts in frontend/package.json", len(pkg.Scripts), 1)

	// A missing prepare script is a failure and not a skip: with none, a
	// `pnpm install` leaves the hooks to `make install-hooks`, and nobody has
	// decided that.
	prepare, ok := pkg.Scripts["prepare"]
	if !ok {
		t.Fatalf("frontend/package.json runs no prepare script, so `pnpm install` installs no hooks.")
	}

	if !strings.Contains(prepare, "core.hooksPath "+repoHooksDir) {
		t.Errorf("frontend/package.json's prepare script is %q and does not set core.hooksPath to %s,\n"+
			"so every gate there is off after a `pnpm install`.", prepare, repoHooksDir)
	}
}

// hooksScriptCallers are the files that have to invoke the hook gate. It has no
// CI caller on purpose: CI checks out with no hooks, so a job asserting that
// hooks run would first have to install them and would then be asserting its
// own setup.
var hooksScriptCallers = []struct {
	path string
	call string
	why  string
}{
	{
		path: ".githooks/pre-push",
		call: "sh scripts/check-hooks.sh",
		why:  "the push, which is the moment a developer's hooks demonstrably ran",
	},
}

func TestTheHookGateIsCalledFromEveryPlaceThatNeedsIt(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)

	if _, err := os.Stat(filepath.Join(root, hooksScript)); err != nil {
		t.Fatalf("%s is missing, so nothing checks that a clone's hooks run: %v", hooksScript, err)
	}

	requireScanned(t, "callers of "+hooksScript, len(hooksScriptCallers), 1)

	for _, c := range hooksScriptCallers {
		body, err := os.ReadFile(filepath.Join(root, c.path))
		if err != nil {
			t.Fatalf("reading %s: %v", c.path, err)
		}

		if !strings.Contains(uncommented(string(body)), c.call) {
			t.Errorf("%s runs no %q outside its comments.\nIt is what judges %s.",
				c.path, c.call, c.why)
		}
	}
}
