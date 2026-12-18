package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/config"
	"github.com/prusa3d/prusa-connect/internal/app/moduledeps"
	"github.com/prusa3d/prusa-connect/internal/betaportal"
	"github.com/prusa3d/prusa-connect/internal/upgrade"
)

func TestUpgradePreflightDisablesAModuleWhenTheCandidateDropsACapability(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	configPath := filepath.Join(root, "config.yaml")
	overlay := filepath.Join(root, "resources.json")
	writeMaintenanceModule(t, configPath)
	if err := os.WriteFile(overlay, []byte(`{"version":1,"instances":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	holder := maintenance{configPath: configPath, core: config.Core{Overlay: overlay}}
	impacts := holder.moduleImpacts(&upgrade.BinaryMetadata{
		Contract: "1.0.0", Capabilities: []string{"device.read"},
	}, modulePlan{})
	if len(impacts) != 1 {
		t.Fatalf("module impacts are %#v", impacts)
	}
	if impacts[0].Outcome != "disabled" ||
		!strings.Contains(impacts[0].Reason, "state.read") {
		t.Fatalf("module impact is %#v", impacts[0])
	}
}

func TestUpgradePreflightKeepsAModuleWhenTheCandidateServesItsCapability(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	configPath := filepath.Join(root, "config.yaml")
	overlay := filepath.Join(root, "resources.json")
	writeMaintenanceModule(t, configPath)
	if err := os.WriteFile(overlay, []byte(`{"version":1,"instances":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	holder := maintenance{configPath: configPath, core: config.Core{Overlay: overlay}}
	impacts := holder.moduleImpacts(&upgrade.BinaryMetadata{
		Contract: "1.0.0", Capabilities: []string{"state.read"},
	}, modulePlan{})
	if len(impacts) != 1 || impacts[0].Outcome != "ok" {
		t.Fatalf("module impacts are %#v", impacts)
	}
}

func TestUpgradePreflightDisablesAModuleWhenTheCandidateChangesTheContractMajor(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	configPath := filepath.Join(root, "config.yaml")
	overlay := filepath.Join(root, "resources.json")
	writeMaintenanceModule(t, configPath)
	if err := os.WriteFile(overlay, []byte(`{"version":1,"instances":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	holder := maintenance{configPath: configPath, core: config.Core{Overlay: overlay}}
	impacts := holder.moduleImpacts(&upgrade.BinaryMetadata{
		Contract: "2.0.0", Capabilities: []string{"state.read"},
	}, modulePlan{})
	if len(impacts) != 1 || impacts[0].Outcome != upgrade.ImpactDisabled ||
		!strings.Contains(impacts[0].Reason, "wire contract major") {
		t.Fatalf("module impacts are %#v", impacts)
	}
}

// preparedHolder returns a holder with a release staged for it, and the
// service below it. rehearse is the rehearsal the holder runs.
func preparedHolder(
	t *testing.T, rehearse func(context.Context, string) (upgrade.RehearsalReport, error),
) (*maintenance, *upgrade.Service) {
	t.Helper()

	root := t.TempDir()
	configPath := filepath.Join(root, "config.yaml")
	overlay := filepath.Join(root, "resources.json")
	writeMaintenanceModule(t, configPath)
	require.NoError(t, os.WriteFile(overlay, []byte(`{"version":1,"instances":[]}`), 0o600))

	verifier, err := upgrade.BuildVerifier(nil, true)
	require.NoError(t, err)
	service, err := upgrade.NewService(upgrade.ServiceOptions{
		Root: filepath.Join(root, "upgrade"), CurrentVersion: "1.0.0", Contract: "1.1.0", Verifier: verifier,
		Metadata: func(ctx context.Context, _ string) (upgrade.BinaryMetadata, error) {
			return upgrade.BinaryMetadata{
				Version: "1.1.0", GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
				Contract: "1.1.0", Capabilities: []string{"state.read"},
			}, ctx.Err()
		},
		Rehearse: rehearse,
	})
	require.NoError(t, err)

	return &maintenance{
		configPath: configPath, core: config.Core{Overlay: overlay}, service: service, logger: discard(),
		rehearsals: make(chan *rehearsalRun, 1),
	}, service
}

// stageCandidate stages a release under ctx and returns what the stage said.
func stageCandidate(ctx context.Context, holder *maintenance) error {
	binary := []byte("candidate")
	sum := sha256.Sum256(binary)
	_, err := holder.stageAndVerify(ctx, upgrade.StageRequest{
		Name: "core", Version: "1.1.0", Binary: bytes.NewReader(binary),
		Sums: []byte(hex.EncodeToString(sum[:]) + "  core\n"),
	})

	return err
}

// serveRehearsals runs the holder's rehearsals until ctx ends, as a running
// server does, and waits for that at the end of the test.
func serveRehearsals(ctx context.Context, t *testing.T, holder *maintenance) {
	t.Helper()

	ended := make(chan struct{})
	go func() {
		defer close(ended)
		holder.runRehearsals(ctx)
	}()
	t.Cleanup(func() { <-ended })
}

// TestPrepareRunsAgainAStepAStopLeft stops the verify with its request, then
// the rehearsal with the server. Each journal stays where the step began, and
// the next prepare runs the step and goes on.
func TestPrepareRunsAgainAStepAStopLeft(t *testing.T) {
	t.Parallel()

	// The first rehearsal stops the server it runs in.
	serving, stopServer := context.WithCancel(t.Context())
	holder, service := preparedHolder(t, func(ctx context.Context, _ string) (upgrade.RehearsalReport, error) {
		stopServer()

		return upgrade.RehearsalReport{}, ctx.Err()
	})
	serveRehearsals(serving, t, holder)

	stopped, stop := context.WithCancel(t.Context())
	stop()
	require.ErrorIs(t, stageCandidate(stopped, holder), context.Canceled)
	status, err := service.Status()
	require.NoError(t, err)
	require.Equal(t, upgrade.StateStaged, status.State)

	_, err = holder.Prepare(t.Context())
	require.ErrorIs(t, err, context.Canceled)
	status, err = service.Status()
	require.NoError(t, err)
	require.Equal(t, upgrade.StatePreflighted, status.State)

	// The server that starts next is a new holder over the same upgrade
	// folder, and it serves the rehearsal the stop left.
	next := &maintenance{
		configPath: holder.configPath, core: holder.core, service: service, logger: discard(),
		rehearsals: make(chan *rehearsalRun, 1),
	}
	serveRehearsals(t.Context(), t, next)
	prepared, err := next.Prepare(t.Context())
	require.NoError(t, err)
	require.Equal(t, upgrade.StateRehearsed, prepared.State)
}

// waitingCandidate is a rehearsal that reports on running that it runs and
// then waits to be stopped.
func waitingCandidate(running chan<- struct{}) func(context.Context, string) (upgrade.RehearsalReport, error) {
	return func(ctx context.Context, _ string) (upgrade.RehearsalReport, error) {
		running <- struct{}{}
		<-ctx.Done()

		return upgrade.RehearsalReport{}, ctx.Err()
	}
}

// TestPrepareSaysTheRehearsalWasStoppedWhenTheUpgradeIsCancelled cancels the
// upgrade while a prepare waits for its rehearsal. The request is still open,
// so the stop is its answer, by a name the API turns into a conflict.
func TestPrepareSaysTheRehearsalWasStoppedWhenTheUpgradeIsCancelled(t *testing.T) {
	t.Parallel()

	running := make(chan struct{}, 1)
	holder, service := preparedHolder(t, waitingCandidate(running))
	serveRehearsals(t.Context(), t, holder)
	require.NoError(t, stageCandidate(t.Context(), holder))

	prepared := make(chan error, 1)
	go func() {
		_, err := holder.Prepare(t.Context())
		prepared <- err
	}()
	<-running
	require.NoError(t, holder.Cancel(t.Context()))

	require.ErrorIs(t, <-prepared, upgrade.ErrRehearsalStopped)
	_, err := service.Status()
	require.ErrorIs(t, err, upgrade.ErrNoJournal)
}

// TestPrepareEndsWhenTheServerStopsBeforeItsRehearsal hands a rehearsal over
// and stops the server before anything takes it, as a prepare still in its
// preflight at shutdown does. That prepare and the next both end at once.
func TestPrepareEndsWhenTheServerStopsBeforeItsRehearsal(t *testing.T) {
	t.Parallel()

	holder, service := preparedHolder(t, func(ctx context.Context, _ string) (upgrade.RehearsalReport, error) {
		return upgrade.RehearsalReport{}, ctx.Err()
	})
	require.NoError(t, stageCandidate(t.Context(), holder))

	prepared := make(chan error, 1)
	go func() {
		_, err := holder.Prepare(t.Context())
		prepared <- err
	}()
	require.Eventually(t, func() bool {
		holder.rehearseMu.Lock()
		defer holder.rehearseMu.Unlock()

		return holder.rehearsing != nil
	}, 30*time.Second, time.Millisecond)

	stopped, stop := context.WithCancel(t.Context())
	stop()
	holder.runRehearsals(stopped)

	require.ErrorIs(t, <-prepared, upgrade.ErrRehearsalStopped)
	_, err := holder.Prepare(t.Context())
	require.ErrorIs(t, err, upgrade.ErrRehearsalStopped)

	status, err := service.Status()
	require.NoError(t, err)
	require.Equal(t, upgrade.StatePreflighted, status.State)
}

// TestARehearsalNobodyWaitsForLogsAFailureAndNoStop ends the request, then
// the rehearsal. A candidate that failed is logged as an error, because no
// request is left to report it. A rehearsal that was stopped failed nothing.
func TestARehearsalNobodyWaitsForLogsAFailureAndNoStop(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		fails  bool
		logged bool
	}{
		{name: "the candidate fails", fails: true, logged: true},
		{name: "the rehearsal is stopped"},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			running := make(chan struct{}, 1)
			finish := make(chan struct{})
			holder, _ := preparedHolder(t, func(ctx context.Context, _ string) (upgrade.RehearsalReport, error) {
				running <- struct{}{}
				select {
				case <-finish:
					return upgrade.RehearsalReport{}, errors.New("the candidate refused the database")
				case <-ctx.Done():
					return upgrade.RehearsalReport{}, ctx.Err()
				}
			})
			var logged strings.Builder
			holder.logger = slog.New(slog.NewTextHandler(&logged, nil))

			serving, stopServer := context.WithCancel(t.Context())
			defer stopServer()
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				holder.runRehearsals(serving)
			}()
			require.NoError(t, stageCandidate(t.Context(), holder))

			request, closeTab := context.WithCancel(t.Context())
			abandoned := make(chan error, 1)
			go func() {
				_, err := holder.Prepare(request)
				abandoned <- err
			}()
			<-running
			closeTab()
			require.ErrorIs(t, <-abandoned, context.Canceled)

			if test.fails {
				close(finish)
			} else {
				require.NoError(t, holder.Cancel(t.Context()))
			}
			require.Eventually(t, func() bool {
				holder.rehearseMu.Lock()
				defer holder.rehearseMu.Unlock()

				return holder.rehearsing == nil
			}, 30*time.Second, time.Millisecond)
			stopServer()
			<-ended

			if test.logged {
				require.Contains(t, logged.String(), "level=ERROR")
				require.Contains(t, logged.String(), "the candidate refused the database")
			} else {
				require.NotContains(t, logged.String(), "level=ERROR")
			}
		})
	}
}

// TestPrepareOutlivesTheRequestThatStartedIt ends the request while the
// rehearsal runs, as a closed browser tab does. The rehearsal goes on, the
// transaction can be read, and a second prepare waits for the same rehearsal.
func TestPrepareOutlivesTheRequestThatStartedIt(t *testing.T) {
	t.Parallel()

	var runs atomic.Int32
	running := make(chan struct{})
	finish := make(chan struct{})
	stoppedWithRequest := make(chan bool, 1)
	holder, service := preparedHolder(t, func(ctx context.Context, _ string) (upgrade.RehearsalReport, error) {
		runs.Add(1)
		close(running)
		<-finish
		stoppedWithRequest <- ctx.Err() != nil

		return upgrade.RehearsalReport{}, nil
	})
	serveRehearsals(t.Context(), t, holder)
	require.NoError(t, stageCandidate(t.Context(), holder))

	request, closeTab := context.WithCancel(t.Context())
	abandoned := make(chan error, 1)
	go func() {
		_, err := holder.Prepare(request)
		abandoned <- err
	}()
	<-running
	closeTab()
	require.ErrorIs(t, <-abandoned, context.Canceled)

	status, err := service.Status()
	require.NoError(t, err)
	require.Equal(t, upgrade.StatePreflighted, status.State)

	type outcome struct {
		journal upgrade.Journal
		err     error
	}
	joined := make(chan outcome, 1)
	go func() {
		journal, joinErr := holder.Prepare(t.Context())
		joined <- outcome{journal, joinErr}
	}()
	// The second prepare has to be waiting before the rehearsal ends, or it
	// would find a rehearsed transaction and prove nothing about joining.
	require.Eventually(t, func() bool {
		holder.rehearseMu.Lock()
		defer holder.rehearseMu.Unlock()

		return holder.rehearsing != nil && holder.rehearsing.waiting == 1
	}, 30*time.Second, time.Millisecond)

	close(finish)
	second := <-joined
	require.NoError(t, second.err)
	require.Equal(t, upgrade.StateRehearsed, second.journal.State)
	require.False(t, <-stoppedWithRequest, "the rehearsal was stopped with its request")
	require.Equal(t, int32(1), runs.Load())
}

func writeMaintenanceModule(t *testing.T, path string) {
	t.Helper()

	body := `resources:
  sink:
    spools:
      type: com.github.aux.acme.spools/spools
      enabled: true
      required: false
      runtime: service
      service:
        path: /opt/example/spools
        checksum: sha256:` + strings.Repeat("a", 64) + `
        contract_major: 1
      module:
        version: 1.0.0
        requires:
          - capability: state.read
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A SQLite host whose module keeps its data in PostgreSQL is not covered by a
// rollback unless pg_dump protects it, so applying asks for the same
// acknowledgement a PostgreSQL host does.
func TestUpgradeApplyAsksToAcknowledgeAModulePostgresDatabase(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	configPath := filepath.Join(root, "config.yaml")
	overlay := filepath.Join(root, "resources.json")
	writeMaintenanceModule(t, configPath)
	content, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	content = []byte(strings.Replace(string(content), "        contract_major: 1\n",
		"        contract_major: 1\n        database:\n          engine: postgres\n"+
			"          dsn: postgres://spools:secret@db/spools\n", 1))
	if err = os.WriteFile(configPath, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(overlay, []byte(`{"version":1,"instances":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		mode string
		want bool
	}{
		{string(upgrade.PostgresExternal), true},
		{string(upgrade.PostgresNone), true},
		{string(upgrade.PostgresDump), false},
	} {
		core := config.Core{Overlay: overlay}
		core.Persistence.Type = config.EngineSQLite
		core.Upgrade.PostgresBackup = tc.mode
		holder := maintenance{configPath: configPath, core: core}
		got, checkErr := holder.postgresOutsideBackups()
		if checkErr != nil {
			t.Fatal(checkErr)
		}
		if got != tc.want {
			t.Fatalf("mode %s: a module PostgreSQL database outside backups is %t, want %t", tc.mode, got, tc.want)
		}
	}
}

// A module the upgrade's plan moves to another release is updated, not
// disabled, and one the plan cannot resolve stops serving with the
// resolver's reason (ADR-20261027-e6k rule 3a). A module may not be required
// for readiness, so it never blocks the upgrade on its own.
func TestUpgradeImpactsFollowTheModulePlan(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	configPath := filepath.Join(root, "config.yaml")
	overlay := filepath.Join(root, "resources.json")
	writeMaintenanceModule(t, configPath)
	if err := os.WriteFile(overlay, []byte(`{"version":1,"instances":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	holder := maintenance{configPath: configPath, core: config.Core{Overlay: overlay}}
	metadata := &upgrade.BinaryMetadata{Contract: "1.0.0", Capabilities: []string{"state.read"}}

	updated := holder.moduleImpacts(metadata, modulePlan{steps: []moduledeps.Step{{
		Release: moduledeps.Release{Namespace: "com.github.aux.acme.spools", Version: "2.0.0"},
	}}})
	require.Len(t, updated, 1)
	require.Equal(t, upgrade.ImpactUpdated, updated[0].Outcome, updated[0].Reason)

	refused := holder.moduleImpacts(metadata, modulePlan{
		refused: errors.New("no release of spools runs on core 2.0.0"),
		broken:  []string{"com.github.aux.acme.spools"},
	})
	require.Len(t, refused, 1)
	require.Equal(t, upgrade.ImpactDisabled, refused[0].Outcome)
	require.Contains(t, refused[0].Reason, "no release of spools")
}

// The Updates page asks for the PostgreSQL acknowledgement only where applying
// would refuse without it, so the version names that.
func TestServerVersionSaysWhenApplyNeedsThePostgresAcknowledgement(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		mode string
		want bool
	}{
		{string(upgrade.PostgresExternal), true},
		{string(upgrade.PostgresDump), false},
	} {
		core := config.Core{}
		core.Persistence.Type = config.EnginePostgres
		core.Upgrade.PostgresBackup = tc.mode
		holder := maintenance{core: core}
		version, err := holder.ServerVersion(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if version.PostgresAckRequired != tc.want {
			t.Fatalf("mode %s: acknowledgement required is %t, want %t", tc.mode, version.PostgresAckRequired, tc.want)
		}
	}
}

// A cancel on Updates whose journal names a folder outside the staging folder
// still ends the transaction, and leaves that folder as it is.
func TestCancelOnUpdatesEndsATransactionWhoseReleaseItLeaves(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	kept := filepath.Join(t.TempDir(), "core")
	require.NoError(t, os.WriteFile(kept, []byte("x"), 0o600))
	store := upgrade.NewStore(filepath.Join(root, "journal.json"))
	journal, err := upgrade.NewJournal("upgrade-1", "1.0.0", "1.1.0", kept, time.Now())
	require.NoError(t, err)
	require.NoError(t, store.Save(journal))

	service, err := upgrade.NewService(upgrade.ServiceOptions{Root: root, CurrentVersion: "1.0.0"})
	require.NoError(t, err)
	holder := maintenance{service: service, logger: discard()}

	require.NoError(t, holder.Cancel(t.Context()))
	_, err = store.Load()
	require.ErrorIs(t, err, upgrade.ErrNoJournal, "the transaction stayed")
	require.FileExists(t, kept, "the cancel removed a file outside the staging folder")
}

// The Updates page names where the releases come from, so the version says
// which GitHub repository an unpaired server reads and whether a pairing
// moves the updates to the Beta Portal.
func TestServerVersionNamesTheUpdateSource(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		configured, repository string
		portal                 bool
	}{
		{"", upgrade.DefaultReleaseRepository, true},
		{"acme/core", "acme/core", false},
	} {
		core := config.Core{Overlay: filepath.Join(t.TempDir(), "resources.json")}
		core.Upgrade.ReleaseRepository = tc.configured
		holder, err := newMaintenance(
			t.Context(), core, filepath.Join(t.TempDir(), "config.yaml"), "test", nil, nil, nil, "local",
			nil, nil, nil,
		)
		require.NoError(t, err)

		version, err := holder.ServerVersion(t.Context())
		require.NoError(t, err)
		require.Equal(t, tc.repository, version.UpdateRepository, "release_repository %q", tc.configured)
		require.Equal(t, tc.portal, version.UpdatePortal, "release_repository %q", tc.configured)
	}
}

// Only a pairing the portal serves reads the portal. A suspended tester stays
// paired and reads the public releases.
func TestPortalServesOnlyAPairingThatIsNotSuspended(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status betaportal.Status
		want   bool
	}{
		{"paired", betaportal.Status{State: betaportal.StatePaired}, true},
		{"paired and suspended", betaportal.Status{State: betaportal.StatePaired, AccessSuspended: true}, false},
		{"unpaired", betaportal.Status{State: betaportal.StateUnpaired}, false},
		{"pending", betaportal.Status{State: betaportal.StatePending}, false},
		{"revoked", betaportal.Status{State: betaportal.StateRevoked}, false},
	} {
		require.Equal(t, tc.want, portalServes(tc.status), tc.name)
	}
}

// The catalogue cache keeps one list per scope, so whatever moves the server
// to another source has to change the scope.
func TestTheCatalogueScopeChangesWithThePairingAndTheSuspension(t *testing.T) {
	t.Parallel()

	paired := betaportal.Status{State: betaportal.StatePaired}
	suspended := betaportal.Status{State: betaportal.StatePaired, AccessSuspended: true}
	unpaired := betaportal.Status{State: betaportal.StateUnpaired}

	require.NotEqual(t, scopeOf(paired), scopeOf(suspended))
	require.NotEqual(t, scopeOf(paired), scopeOf(unpaired))
	require.Equal(t, scopeOf(paired), scopeOf(betaportal.Status{State: betaportal.StatePaired}))
	require.Empty(t, pairingScope(nil)())
}
