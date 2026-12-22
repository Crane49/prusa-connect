package app

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
)

// A server above that may operate a printer renames it, and the rename is on
// the bus as a record change, as one a person makes through the API is.
func TestAServerAboveThatOperatesAPrinterRenamesIt(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	id := arrive(t, plane, "SIM-RENAME-ABOVE")

	require.NoError(t, graph.Write(t.Context(), tuple(t, authz.TypeDevice, id, authz.RelOperator, nodeAbove)))
	require.NoError(t, graph.Write(t.Context(), tuple(t, authz.TypeDevice, id, authz.RelManager, manager)))

	frames := readFrames(t, plane.hub, manager)
	fleet := linkUnder(t, graph, plane, authz.ActionObserve, authz.ActionOperate)

	require.NoError(t, fleet.Rename(t.Context(), deviceapi.RenameParams{
		Principal: nodeAbove, ID: id, Name: "  Bench  ",
	}))

	device, err := plane.Get(t.Context(), manager, id)
	require.NoError(t, err)
	require.Equal(t, "Bench", device.Name)

	require.Eventually(t, func() bool {
		for _, body := range frames.bodies(event.TypeDeviceRecordChanged) {
			if strings.Contains(body, `"Bench"`) {
				return true
			}
		}

		return false
	}, settle, 10*time.Millisecond, "a rename from above put no record change on the bus")

	// An empty name takes it off, as it does through SetName.
	require.NoError(t, fleet.Rename(t.Context(), deviceapi.RenameParams{Principal: nodeAbove, ID: id}))

	device, err = plane.Get(t.Context(), manager, id)
	require.NoError(t, err)
	require.NotEqual(t, "Bench", device.Name)
}

// A server above that only sees a printer may not rename it, and a person the
// module serves still needs administer, as on the API.
func TestARenameFromAboveTakesOperateAndAPersonsTakesAdminister(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	id := arrive(t, plane, "SIM-RENAME-DENIED")

	require.NoError(t, graph.Write(t.Context(), tuple(t, authz.TypeDevice, id, authz.RelViewer, nodeAbove)))
	require.NoError(t, graph.Write(t.Context(), tuple(t, authz.TypeDevice, id, authz.RelOperator, operator)))

	fleet := linkUnder(t, graph, plane, authz.ActionObserve, authz.ActionOperate)

	err := fleet.Rename(t.Context(), deviceapi.RenameParams{Principal: nodeAbove, ID: id, Name: "Bench"})
	require.ErrorIs(t, err, deviceapi.ErrDenied)

	err = fleet.Rename(t.Context(), deviceapi.RenameParams{Principal: operator, ID: id, Name: "Bench"})
	require.ErrorIs(t, err, deviceapi.ErrDenied)

	// The ceiling the operator wrote for the instance holds as well.
	observing := linkUnder(t, graph, plane, authz.ActionObserve)
	err = observing.Rename(t.Context(), deviceapi.RenameParams{Principal: nodeAbove, ID: id, Name: "Bench"})
	require.ErrorIs(t, err, deviceapi.ErrDenied)
}

// A name SetName refuses is ErrArgument, and a device this server does not
// have is ErrNoDevice.
func TestARenameFromAboveIsHeldToTheNameRulesAndAKnownDevice(t *testing.T) {
	t.Parallel()

	graph := newGraph(t)
	plane := planeOn(t, graph)
	id := arrive(t, plane, "SIM-RENAME-BOUNDS")

	require.NoError(t, graph.Write(t.Context(), tuple(t, authz.TypeDevice, id, authz.RelOperator, nodeAbove)))

	fleet := linkUnder(t, graph, plane, authz.ActionObserve, authz.ActionOperate)

	for _, name := range []string{"Bench\nOK", strings.Repeat("a", maxDeviceNameRunes+1)} {
		err := fleet.Rename(t.Context(), deviceapi.RenameParams{Principal: nodeAbove, ID: id, Name: name})
		require.ErrorIs(t, err, deviceapi.ErrArgument)
	}

	err := fleet.Rename(t.Context(), deviceapi.RenameParams{
		Principal: nodeAbove, ID: "00000000-0000-4000-8000-000000000000", Name: "Bench",
	})
	require.ErrorIs(t, err, deviceapi.ErrNoDevice)
}
