package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// A module's stop of a transfer takes operate, as the HTTP route does, and a
// transfer that is not running reaches it as ErrNoTransfer.
func TestAModulesStopOfATransferTakesOperateAndNamesOneNotRunning(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	id, _ := arriveEnding(t, plane, "SIM-MODULE-STOP", connectorapi.Result{OK: true})

	require.NoError(t, graph.Write(t.Context(), tuple(t, authz.TypeDevice, id, authz.RelOperator, ceilingPrincipal)))

	params := deviceapi.StopTransferParams{ID: id, TransferID: "01NOSUCHTRANSFERATALL0000"}

	observing, _ := moduleUnder(t, graph, plane, authz.ActionObserve)
	require.ErrorIs(t, observing.StopTransfer(t.Context(), params), deviceapi.ErrDenied)

	operating, _ := moduleUnder(t, graph, plane, authz.ActionObserve, authz.ActionOperate)
	require.ErrorIs(t, operating.StopTransfer(t.Context(), params), deviceapi.ErrNoTransfer)
}

// The device plane's refusal for a transfer it does not run reaches a module
// as ErrNoTransfer.
func TestATransferNotFoundReachesAModuleAsErrNoTransfer(t *testing.T) {
	t.Parallel()

	refused := fault.PrinterTransferNotFound.New("no transfer of that id is running")
	require.ErrorIs(t, moduleRefusal(refused), deviceapi.ErrNoTransfer)
}
