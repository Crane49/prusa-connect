package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/internal/upgrade"
)

// slowBackupMaintenance copies for longer than the request budget, then
// answers with fails, or with the example backup when fails is nil. It stops
// early when its context ends, as the real copy of a database does.
type slowBackupMaintenance struct {
	exampleMaintenance

	takes   time.Duration
	fails   error
	onStart func()
}

func (m slowBackupMaintenance) CreateBackup(ctx context.Context, _ string, _ bool) (upgrade.BackupManifest, error) {
	if m.onStart != nil {
		m.onStart()
	}

	select {
	case <-ctx.Done():
		return upgrade.BackupManifest{}, ctx.Err()
	case <-time.After(m.takes):
	}

	if m.fails != nil {
		return upgrade.BackupManifest{}, m.fails
	}

	return exampleBackupManifest(), nil
}

// backupServer is a server whose request budget is budget, serving
// maintenance.
func backupServer(t *testing.T, maintenance Maintenance, budget time.Duration) *Server {
	t.Helper()

	cfg := exampleConfig(noPrinters{}, seededStore(), seededPresets())
	cfg.Maintenance = maintenance
	cfg.RequestBudget = budget

	server, err := New(cfg)
	require.NoError(t, err)

	return server
}

// createBackup asks server for a backup and returns the answer.
func createBackup(t *testing.T, server *Server, writer http.ResponseWriter) {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		backupsPath+"?postgres_backup_ack=false", http.NoBody)
	server.Handler().ServeHTTP(writer, request)
}

// A backup of a large print history takes minutes. It ran on the request
// budget of 30 seconds, so a Raspberry Pi never finished one from the web app.
// The backup here takes four times the request budget and still answers.
func TestABackupOutlivesTheRequestBudget(t *testing.T) {
	t.Parallel()

	const budget = 50 * time.Millisecond

	server := backupServer(t, slowBackupMaintenance{takes: 4 * budget}, budget)
	recorder := httptest.NewRecorder()
	createBackup(t, server, recorder)

	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	var made upgrade.BackupManifest
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &made))
	require.Equal(t, exampleBackupManifest().ID, made.ID)
}

// A backup that fails after the request budget is answered with its own
// failure, not with the request budget's.
func TestABackupFailureAfterTheRequestBudgetReachesTheClient(t *testing.T) {
	t.Parallel()

	const budget = 50 * time.Millisecond

	failure := fmt.Errorf("%w: SQLite reports page 12 is never used", upgrade.ErrBackupIntegrity)
	server := backupServer(t, slowBackupMaintenance{takes: 4 * budget, fails: failure}, budget)
	recorder := httptest.NewRecorder()
	createBackup(t, server, recorder)

	require.Equal(t, http.StatusConflict, recorder.Code, recorder.Body.String())

	var problem struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &problem))
	require.Equal(t, httpfault.CodeUpgradeConflict().String(), problem.Code)
}

// Creating a backup lifts the write deadline before the backup starts. The
// answer is written only once the backup is done, and the server's write
// timeout would otherwise cut it on a slow host.
func TestCreatingABackupLiftsTheWriteDeadline(t *testing.T) {
	t.Parallel()

	var atStart []time.Time

	writer := &deadlineWriter{}
	server := bundleServer(t, slowBackupMaintenance{onStart: func() { atStart = writer.writes }}, 1<<20)

	recorder := httptest.NewRecorder()
	writer.ResponseWriter = recorder
	createBackup(t, server, writer)

	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
	require.True(t, cleared(atStart), "the backup started with the server's write deadline still armed")
}
