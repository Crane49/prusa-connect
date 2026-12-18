package arch_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// scripts/build-if-stale.sh decides whether the web builds run. A wrong answer
// is a stale app with no warning, so each way an input can change has a case
// here. The script finds its root from its own path, so each case copies it
// into a scratch tree and builds there.
const buildIfStaleScript = "scripts/build-if-stale.sh"

// staleTree is a scratch tree holding the script, one input directory, "src",
// and a build command that appends a line to built.log.
type staleTree struct {
	t    *testing.T
	root string
}

func newStaleTree(t *testing.T) staleTree {
	t.Helper()

	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no sh on PATH, so %s cannot be run here: %v", buildIfStaleScript, err)
	}

	script, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(buildIfStaleScript)))
	if err != nil {
		t.Fatalf("read the script: %v", err)
	}

	root := t.TempDir()
	tree := staleTree{t: t, root: root}

	if err = os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatalf("make scripts: %v", err)
	}

	if err = os.WriteFile(filepath.Join(root, "scripts", "build-if-stale.sh"), script, 0o755); err != nil {
		t.Fatalf("copy the script: %v", err)
	}

	tree.write("src/a.txt", "a")
	tree.write("src/dist/out.txt", "an output inside an input")

	return tree
}

func (s staleTree) write(name, body string) {
	s.t.Helper()

	path := filepath.Join(s.root, filepath.FromSlash(name))

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatalf("make the folder of %s: %v", name, err)
	}

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		s.t.Fatalf("write %s: %v", name, err)
	}
}

func (s staleTree) setTime(name string, when time.Time) {
	s.t.Helper()

	if err := os.Chtimes(filepath.Join(s.root, filepath.FromSlash(name)), when, when); err != nil {
		s.t.Fatalf("set the time of %s: %v", name, err)
	}
}

// run calls the script and reports whether the build command ran. env is added
// to the environment, and command replaces the build command when it is set.
func (s staleTree) run(env []string, command ...string) (built bool, out string, err error) {
	s.t.Helper()

	if len(command) == 0 {
		command = []string{"sh", "-c", "echo built >> built.log"}
	}

	before := s.builds()

	args := append([]string{
		"scripts/build-if-stale.sh", "-x", "src/dist/*", "-e", "src/dist/out.txt",
		"the scratch build", "bin/stamp", "src", "--",
	}, command...)

	cmd := exec.Command("sh", args...)
	cmd.Dir = s.root
	cmd.Env = append(os.Environ(), env...)

	raw, runErr := cmd.CombinedOutput()

	return s.builds() > before, string(raw), runErr
}

func (s staleTree) builds() int {
	raw, err := os.ReadFile(filepath.Join(s.root, "built.log"))
	if err != nil {
		return 0
	}

	return strings.Count(string(raw), "built")
}

// expect runs the script and fails the test unless the build ran as wanted.
func (s staleTree) expect(want bool, why string) {
	s.t.Helper()

	built, out, err := s.run(nil)
	if err != nil {
		s.t.Fatalf("%s: the script failed: %v\n%s", why, err, out)
	}

	if built != want {
		s.t.Fatalf("%s: built = %v, want %v\n%s", why, built, want, out)
	}
}

func TestABuildSkipsUntilAnInputChanges(t *testing.T) {
	t.Parallel()

	tree := newStaleTree(t)
	// The build writes its output file, which the -e flag names.
	tree.write("src/dist/out.txt", "built output")
	tree.expect(true, "the first run has no stamp")
	tree.expect(false, "nothing changed")

	// The stamp is aged, so a file written now is newer than it.
	tree.setTime("bin/stamp", time.Now().Add(-time.Hour))
	tree.write("src/a.txt", "edited")
	tree.expect(true, "an edited file")
	tree.expect(false, "after the rebuild")

	tree.setTime("bin/stamp", time.Now().Add(-time.Hour))
	tree.write("src/b.txt", "new")
	tree.expect(true, "a new file")
	tree.expect(false, "after the rebuild")

	tree.write("src/dist/ignored.txt", "an output")
	tree.expect(false, "a file under an -x pattern")
}

func TestABuildSeesWhatATimestampCannot(t *testing.T) {
	t.Parallel()

	tree := newStaleTree(t)
	tree.expect(true, "the first run")
	tree.expect(false, "nothing changed")

	// A checkout can bring a file whose time is older than the stamp.
	tree.write("src/old.txt", "old")
	tree.setTime("src/old.txt", time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
	tree.expect(true, "a file with an old time")
	tree.expect(false, "after the rebuild")

	if err := os.Remove(filepath.Join(tree.root, "src", "old.txt")); err != nil {
		t.Fatalf("delete: %v", err)
	}

	tree.expect(true, "a deleted file")
	tree.expect(false, "after the rebuild")

	if err := os.Rename(
		filepath.Join(tree.root, "src", "a.txt"),
		filepath.Join(tree.root, "src", "renamed.txt"),
	); err != nil {
		t.Fatalf("rename: %v", err)
	}

	tree.setTime("src/renamed.txt", time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
	tree.expect(true, "a renamed file with its old time")
}

func TestAMissingOutputBuildsAgain(t *testing.T) {
	t.Parallel()

	tree := newStaleTree(t)
	tree.expect(true, "the first run")
	tree.expect(false, "nothing changed")

	if err := os.Remove(filepath.Join(tree.root, "src", "dist", "out.txt")); err != nil {
		t.Fatalf("delete the output: %v", err)
	}

	tree.expect(true, "a missing output")
}

func TestAFailedBuildLeavesNoStamp(t *testing.T) {
	t.Parallel()

	tree := newStaleTree(t)

	built, _, err := tree.run(nil, "sh", "-c", "echo built >> built.log; exit 3")
	if err == nil || !built {
		t.Fatalf("a failing build: built = %v, err = %v, want the build to run and the script to fail", built, err)
	}

	for _, name := range []string{"stamp", "stamp.files", "stamp.start", "stamp.files.start"} {
		if _, statErr := os.Stat(filepath.Join(tree.root, "bin", name)); statErr == nil {
			t.Errorf("bin/%s is there after a failed build", name)
		}
	}

	tree.expect(true, "the run after a failed build")
}

func TestForceBuildsEvenWhenNothingChanged(t *testing.T) {
	t.Parallel()

	tree := newStaleTree(t)
	tree.expect(true, "the first run")
	tree.expect(false, "nothing changed")

	built, out, err := tree.run([]string{"FORCE=1"})
	if err != nil || !built {
		t.Fatalf("FORCE=1: built = %v, err = %v\n%s", built, err, out)
	}
}
