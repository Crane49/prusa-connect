package arch_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheGatesSkipWhatTheParentHolds runs the changelog gate and the
// commit-message gate over a fork's merge of its parent's main branch. The
// merge carries commits the fork did not write and cannot rewrite.
// .github/workflows/ci.yml fetches the parent's main branch in a fork and
// names it in EXCLUDE_PARENT, and both gates then skip those commits. The
// fork's own commits are still judged, and a ref that does not resolve fails
// the gate rather than excluding nothing.
func TestTheGatesSkipWhatTheParentHolds(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)

	// Both gates refuse a clone that lacks their floors, so a shallow checkout
	// cannot run this. CI checks out the whole history.
	for _, floor := range []string{"b935cff", "28bb30b", "48576e6", "5831177"} {
		if err := exec.Command("git", "-C", root, "cat-file", "-e", floor+"^{commit}").Run(); err != nil {
			t.Skipf("this clone lacks the floor commit %s, so the gates cannot run here", floor)
		}
	}

	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("no POSIX shell on PATH: %v", err)
	}

	clone := filepath.Join(t.TempDir(), "clone")

	run := func(dir string, args ...string) string {
		t.Helper()

		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=fixture",
			"GIT_AUTHOR_EMAIL=fixture@example.com", "GIT_COMMITTER_NAME=fixture",
			"GIT_COMMITTER_EMAIL=fixture@example.com")

		out, runErr := cmd.CombinedOutput()
		if runErr != nil {
			t.Fatalf("git %v: %v\n%s", args, runErr, out)
		}

		return string(out)
	}

	run(root, "clone", "--quiet", "--shared", "--no-checkout", root, clone)
	run(clone, "config", "core.hooksPath", "/dev/null")
	run(clone, "sparse-checkout", "set", "--no-cone", "/scripts/", "/docs/changes/", "/docs/CHANGELOG.md")
	run(clone, "checkout", "--quiet", "--detach", "HEAD")

	// The scripts under test are the working tree's, which may be ahead of
	// the commit the clone checked out.
	gates := []string{"scripts/check-changelog.sh", "scripts/check-commit-style.sh", "scripts/check-changes.sh"}
	for _, script := range gates {
		body, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(script)))
		if readErr != nil {
			t.Fatalf("reading %s: %v", script, readErr)
		}

		if writeErr := os.WriteFile(filepath.Join(clone, filepath.FromSlash(script)), body, 0o600); writeErr != nil {
			t.Fatalf("copying %s into the clone: %v", script, writeErr)
		}
	}

	run(clone, "add", "scripts")
	run(clone, "commit", "--quiet", "--allow-empty", "-m", "test: take the scripts under test", "-m", "Changelog: none")
	base := strings.TrimSpace(run(clone, "rev-parse", "HEAD"))

	// The parent's main branch gets one commit each gate refuses: a subject
	// with no prefix, and a fix with no Changelog: trailer.
	run(clone, "checkout", "--quiet", "-b", "parent")
	run(clone, "commit", "--quiet", "--allow-empty", "-m", "Add a fixture change in the parent")
	run(clone, "commit", "--quiet", "--allow-empty", "-m", "fix: a fixture fix in the parent", "-m", "Fixes: none")
	run(clone, "update-ref", "refs/parent/main", "parent")

	run(clone, "checkout", "--quiet", "--detach", base)
	run(clone, "merge", "--quiet", "--no-ff", "-m", "Merge the parent's main branch", "refs/parent/main")

	gate := func(script, parent string) (string, error) {
		t.Helper()

		cmd := exec.Command(shell, script, base+"..HEAD")
		cmd.Dir = clone

		// A value from the caller's environment would decide the case this
		// test means to set, so both narrowing variables are dropped first.
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "EXCLUDE_PARENT=") && !strings.HasPrefix(entry, "EXCLUDE_PUBLISHED=") {
				cmd.Env = append(cmd.Env, entry)
			}
		}

		if parent != "" {
			cmd.Env = append(cmd.Env, "EXCLUDE_PARENT="+parent)
		}

		out, runErr := cmd.CombinedOutput()

		return string(out), runErr
	}

	for _, script := range gates[:2] {
		if output, runErr := gate(script, ""); runErr == nil {
			t.Errorf("%s passed the parent's commits with no EXCLUDE_PARENT.\n"+
				"The fixture is meant to fail it, so it no longer tests anything.\nIt said: %s", script, output)
		}

		if output, runErr := gate(script, "refs/parent/main"); runErr != nil {
			t.Errorf("%s refused commits the parent's main branch holds, with EXCLUDE_PARENT naming it.\n"+
				"A fork cannot rewrite them.\nIt said: %s", script, output)
		}

		output, runErr := gate(script, "refs/parent/missing")
		if runErr == nil {
			t.Errorf("%s passed with EXCLUDE_PARENT naming a ref that does not exist.\nIt said: %s", script, output)
		}

		if !strings.Contains(output, "EXCLUDE_PARENT names refs/parent/missing") {
			t.Errorf("%s refused a missing EXCLUDE_PARENT ref without naming it.\nIt said: %s", script, output)
		}
	}

	// The fork's own commits are still judged.
	run(clone, "commit", "--quiet", "--allow-empty", "-m", "Add a fixture change in the fork")
	run(clone, "commit", "--quiet", "--allow-empty", "-m", "fix: a fixture fix in the fork", "-m", "Fixes: none")

	for _, script := range gates[:2] {
		if output, runErr := gate(script, "refs/parent/main"); runErr == nil {
			t.Errorf("%s passed a commit the fork wrote, because EXCLUDE_PARENT was set.\n"+
				"It skips only what the parent holds.\nIt said: %s", script, output)
		}
	}
}
