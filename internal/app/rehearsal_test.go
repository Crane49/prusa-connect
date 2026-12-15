package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	default:
		fmt.Fprintln(os.Stderr, "fake candidate: unknown mode", string(mode))

		return exitFakeCandidate
	}
}

const exitFakeCandidate = 1

// fakeCandidateConfig writes the mode the fake candidate runs in and returns
// the configuration path to hand it.
func fakeCandidateConfig(t *testing.T, mode string) string {
	t.Helper()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, candidateModeFile), []byte(mode), 0o600))

	return filepath.Join(dir, "config.yaml")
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

			_, err := rehearseCandidate(t.Context(), candidate, fakeCandidateConfig(t, test.mode))
			require.Error(t, err)
			require.ErrorContains(t, err, "exit status 1")
			require.ErrorContains(t, err, candidateReason)
			require.LessOrEqual(t, len(err.Error()), candidateReasonLimit+len("exit status 1: ")+len("..."))
		})
	}
}

func TestRehearsalReadsTheReportOfACandidateThatPasses(t *testing.T) {
	t.Parallel()

	candidate, err := os.Executable()
	require.NoError(t, err)

	report, err := rehearseCandidate(t.Context(), candidate, fakeCandidateConfig(t, candidatePasses))
	require.NoError(t, err)
	require.Equal(t, []string{"a warning"}, report.Warnings)
}
