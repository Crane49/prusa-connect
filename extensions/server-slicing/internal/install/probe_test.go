package install_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/prusa3d/server-slicing/internal/install"
)

// launcher is the shape of the arm64 builds: a script in a directory named
// after the release, which starts the real program under bin/.
func launcher(t *testing.T, release, body string) string {
	t.Helper()

	home := filepath.Join(t.TempDir(), release)
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	binary := filepath.Join(home, "prusa-slicer")
	if err := os.WriteFile(binary, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	return binary
}

// A build that cannot start is refused, even though the shell's own message
// names the directory the release was unpacked into, and that name holds a
// version. Such a build was listed as installed and every slicing job on it
// then failed.
func TestProbeRefusesABuildThatCannotStart(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("the launcher is a shell script")
	}

	binary := launcher(t, "PrusaSlicer-2.7.4+linux-arm64-GTK3-202404050952",
		"#!/bin/sh\nexec \"$(dirname \"$0\")/bin/prusa-slicer\" \"$@\"\n")

	probed, err := install.Probe(t.Context(), binary, nil)
	if !errors.Is(err, install.ErrProbe) {
		t.Fatalf("a build that cannot start answered %v, %v", probed, err)
	}

	// The operator is told why, not only that the version was not named.
	if !strings.Contains(err.Error(), "prusa-slicer") {
		t.Fatalf("the refusal does not repeat what the build wrote: %v", err)
	}
}

// Reading the banner at the start of a line must still find it when the build
// writes to stderr first, as a GTK build does.
func TestProbeReadsTheBannerAfterAWarning(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("the launcher is a shell script")
	}

	binary := launcher(t, "PrusaSlicer-2.9.6+linux-x64-GTK3",
		"#!/bin/sh\necho 'Gtk-Message: failed to load module' >&2\n"+
			"echo 'PrusaSlicer-2.9.6 based on Slic3r (with GUI support)'\n")

	probed, err := install.Probe(t.Context(), binary, nil)
	if err != nil {
		t.Fatal(err)
	}

	if probed.String() != "2.9.6" {
		t.Fatalf("the probe read %s", probed)
	}
}
