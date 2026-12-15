package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/upgrade"
)

// The candidate these cases run is this test binary. TestMain hands a run
// whose first argument is the upgrade command to fakeCandidate, which does
// what the file beside the configuration names.
const (
	candidateModeFile = "candidate-mode"
	candidateFails    = "fail"
	candidateIsNoisy  = "noisy"
	candidatePasses   = "pass"
	// candidateStops and candidateHangs both leave a snapshot directory and
	// wait. The first ends when it is asked to, the second never does.
	candidateStops = "stop"
	candidateHangs = "hang"
	// candidateAsked is the file a candidate writes when it is asked to stop.
	candidateAsked = "asked-to-stop"
)

// candidateReason is what a real candidate wrote for a history store whose
// file is absent.
const candidateReason = "inspect SQLite database resource-history: " +
	"stat /etc/prusa-connect-local/config.d/history.db: no such file or directory"

// fakeCandidate stands in for `prusa-connect upgrade check -config <path> -json`.
func fakeCandidate(args []string) int {
	configPath := ""
	for index, arg := range args {
		if arg == "-config" && index+1 < len(args) {
			configPath = args[index+1]
		}
	}

	mode, err := os.ReadFile(filepath.Join(filepath.Dir(configPath), candidateModeFile))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake candidate:", err)

		return exitFakeCandidate
	}

	switch string(mode) {
	case candidateFails:
		fmt.Fprintln(os.Stderr, "prusa-connect: "+candidateReason)

		return exitFakeCandidate
	case candidateIsNoisy:
		fmt.Fprint(os.Stderr, strings.Repeat("a line the candidate logged before it failed\n", 500))
		fmt.Fprintln(os.Stderr, "prusa-connect: "+candidateReason)

		return exitFakeCandidate
	case candidatePasses:
		_ = json.NewEncoder(os.Stdout).Encode(upgrade.RehearsalReport{Warnings: []string{"a warning"}})

		return 0
	case candidateStops, candidateHangs:
		return fakeWaitingCandidate(filepath.Dir(configPath), string(mode) == candidateStops)
	default:
		fmt.Fprintln(os.Stderr, "fake candidate: unknown mode", string(mode))

		return exitFakeCandidate
	}
}

const exitFakeCandidate = 1

// fakeWaitingCandidate makes the snapshot directory a rehearsal makes and
// waits. Asked to stop, it writes candidateAsked. One that obeys then removes
// its directory and ends, as the deferred clean-up of a real candidate does.
func fakeWaitingCandidate(dir string, obeys bool) int {
	asked := make(chan os.Signal, 1)
	signal.Notify(asked, syscall.SIGTERM)

	snapshot, err := os.MkdirTemp(dir, rehearsalDirPrefix)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake candidate:", err)

		return exitFakeCandidate
	}
	if err = os.WriteFile(filepath.Join(snapshot, "host.db"), []byte("a copy"), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "fake candidate:", err)

		return exitFakeCandidate
	}

	<-asked
	_ = os.WriteFile(filepath.Join(dir, candidateAsked), nil, 0o600)
	if !obeys {
		select {}
	}
	_ = os.RemoveAll(snapshot)

	return exitFakeCandidate
}

// fakeCandidateConfig writes the mode the fake candidate runs in and returns
// the configuration path to hand it.
func fakeCandidateConfig(t *testing.T, mode string) string {
	t.Helper()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, candidateModeFile), []byte(mode), 0o600))

	return filepath.Join(dir, "config.yaml")
}

// candidateCheckOf is the check the server runs, with the short wait a test
// can afford before a candidate that ignores the request to stop is killed.
func candidateCheckOf(configPath string) candidateCheck {
	return candidateCheck{
		configPath: configPath, snapshots: filepath.Dir(configPath),
		timeout: time.Minute, stopDelay: 200 * time.Millisecond, logger: discard(),
	}
}

func TestRehearsalFailureNamesTheReasonTheCandidateGave(t *testing.T) {
	t.Parallel()

	candidate, err := os.Executable()
	require.NoError(t, err)

	cases := []struct {
		name string
		mode string
	}{
		{name: "the reason alone", mode: candidateFails},
		{name: "the reason after a long log", mode: candidateIsNoisy},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, runErr := candidateCheckOf(fakeCandidateConfig(t, test.mode)).run(t.Context(), candidate)
			require.Error(t, runErr)
			require.ErrorContains(t, runErr, "exit status 1")
			require.ErrorContains(t, runErr, candidateReason)
			require.LessOrEqual(t, len(runErr.Error()), candidateReasonLimit+len("exit status 1: ")+len("..."))
		})
	}
}

func TestRehearsalReadsTheReportOfACandidateThatPasses(t *testing.T) {
	t.Parallel()

	candidate, err := os.Executable()
	require.NoError(t, err)

	report, err := candidateCheckOf(fakeCandidateConfig(t, candidatePasses)).run(t.Context(), candidate)
	require.NoError(t, err)
	require.Equal(t, []string{"a warning"}, report.Warnings)
}

// TestACopyThatCannotBeRemovedFailsNoRehearsal leaves a copy the server may
// not remove, as a rehearsal run by another user does. The candidate passed,
// so the rehearsal passes, and the log names the copy.
func TestACopyThatCannotBeRemovedFailsNoRehearsal(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory this user may not empty")
	}

	candidate, err := os.Executable()
	require.NoError(t, err)

	configPath := fakeCandidateConfig(t, candidatePasses)
	stale := filepath.Join(filepath.Dir(configPath), rehearsalDirPrefix+"of-another-user")
	require.NoError(t, os.Mkdir(stale, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(stale, "host.db"), []byte("a copy"), 0o600))
	require.NoError(t, os.Chmod(stale, 0o500))
	t.Cleanup(func() { _ = os.Chmod(stale, 0o700) })

	var logged strings.Builder
	check := candidateCheckOf(configPath)
	check.logger = slog.New(slog.NewTextHandler(&logged, nil))

	report, err := check.run(t.Context(), candidate)
	require.NoError(t, err)
	require.Equal(t, []string{"a warning"}, report.Warnings)
	require.DirExists(t, stale)
	require.Contains(t, logged.String(), "level=WARN")
	require.Contains(t, logged.String(), stale)
}

// TestAStoppedRehearsalLeavesNoSnapshotBehind stops the rehearsal while the
// candidate holds its copy of the database, as a server that shuts down does.
// A candidate that ends when asked removes the copy itself. One that does not
// is killed, and the server removes the copy.
func TestAStoppedRehearsalLeavesNoSnapshotBehind(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Windows has no signal that asks a process to stop")
	}

	candidate, err := os.Executable()
	require.NoError(t, err)

	cases := []struct {
		name string
		mode string
	}{
		{name: "the candidate ends when asked", mode: candidateStops},
		{name: "the candidate ignores the request and is killed", mode: candidateHangs},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			configPath := fakeCandidateConfig(t, test.mode)
			dir := filepath.Dir(configPath)
			ctx, stop := context.WithCancel(t.Context())
			defer stop()

			failed := make(chan error, 1)
			go func() {
				_, runErr := candidateCheckOf(configPath).run(ctx, candidate)
				failed <- runErr
			}()

			require.Eventually(t, func() bool {
				copies, _ := filepath.Glob(filepath.Join(dir, rehearsalDirPrefix+"*", "host.db"))

				return len(copies) == 1
			}, 30*time.Second, 10*time.Millisecond, "the candidate never made its snapshot")
			stop()

			require.ErrorIs(t, <-failed, context.Canceled)
			require.FileExists(t, filepath.Join(dir, candidateAsked), "the candidate was killed without being asked")

			left, globErr := filepath.Glob(filepath.Join(dir, rehearsalDirPrefix+"*"))
			require.NoError(t, globErr)
			require.Empty(t, left)
		})
	}
}

// TestARehearsalOverItsTimeLimitFails gives the candidate less time than it
// takes. That is a failed rehearsal with a reason, where a stop is not.
func TestARehearsalOverItsTimeLimitFails(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Windows has no signal that asks a process to stop")
	}

	candidate, err := os.Executable()
	require.NoError(t, err)

	configPath := fakeCandidateConfig(t, candidateStops)
	check := candidateCheckOf(configPath)
	check.timeout = time.Second

	_, err = check.run(t.Context(), candidate)
	require.ErrorContains(t, err, "did not finish in 1s")
	require.NotErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, t.Context().Err())

	left, err := filepath.Glob(filepath.Join(filepath.Dir(configPath), rehearsalDirPrefix+"*"))
	require.NoError(t, err)
	require.Empty(t, left)
}

func TestSweepRehearsalsRemovesOnlyTheSnapshotDirectories(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "kept.db"), []byte("data"), 0o600))

	stale := filepath.Join(dir, rehearsalDirPrefix+"1234")
	require.NoError(t, os.MkdirAll(filepath.Join(stale, "rehearsal", "sqlite"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(stale, "rehearsal", "sqlite", "host.db"), []byte("a copy"), 0o600))
	// A link below a snapshot directory is removed and what it names is kept.
	require.NoError(t, os.Symlink(outside, filepath.Join(stale, "link")))

	kept := []string{
		filepath.Join(dir, "upgrade"),
		filepath.Join(dir, "upgrade-rehearsal-not-hidden"),
	}
	for _, path := range kept {
		require.NoError(t, os.MkdirAll(path, 0o700))
	}
	file := filepath.Join(dir, rehearsalDirPrefix+"a-file")
	require.NoError(t, os.WriteFile(file, []byte("not a directory"), 0o600))
	link := filepath.Join(dir, rehearsalDirPrefix+"a-link")
	require.NoError(t, os.Symlink(outside, link))

	require.NoError(t, sweepRehearsals(dir))

	require.NoDirExists(t, stale)
	for _, path := range kept {
		require.DirExists(t, path)
	}
	require.FileExists(t, file)
	_, err := os.Lstat(link)
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(outside, "kept.db"))

	require.NoError(t, sweepRehearsals(filepath.Join(dir, "absent")))
}

// TestUpgradeCheckStoppedLeavesNoSnapshotBehind runs the rehearsal of this
// build under a context that has ended, as the candidate asked to stop does.
func TestUpgradeCheckStoppedLeavesNoSnapshotBehind(t *testing.T) {
	t.Parallel()

	configPath, _ := migratedHost(t, "")
	ctx, stop := context.WithCancel(t.Context())
	stop()

	err := Upgrade(ctx, &strings.Builder{}, []string{"check", "-config", configPath, "-json"})
	require.ErrorIs(t, err, context.Canceled)

	left, err := filepath.Glob(filepath.Join(filepath.Dir(configPath), "config.d", rehearsalDirPrefix+"*"))
	require.NoError(t, err)
	require.Empty(t, left)
}
