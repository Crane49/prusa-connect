package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// startArg is an argument of the start command that a test printer may
// declare. The host gives it no meaning; it only forwards it.
const startArg = "tool_mapping"

// The start command carries the caller's start arguments verbatim beside the
// path the host names.
func TestTheStartCommandCarriesTheStartArgs(t *testing.T) {
	t.Parallel()

	command := startCommand("usb/part.gcode", map[string]string{startArg: `{"1":[2]}`})
	require.Equal(t, map[string]string{
		httpapi.StartPrintPathArgument: "usb/part.gcode",
		startArg:                       `{"1":[2]}`,
	}, command.Args)

	require.Equal(t, map[string]string{httpapi.StartPrintPathArgument: "usb/part.gcode"},
		startCommand("usb/part.gcode", nil).Args, "a print with no start arguments sends the path alone")
}

// startArgsRig is a stick printer granted to the printing module, declaring
// startArg on its start command when declares is true.
func startArgsRig(t *testing.T, declares bool) (stickRig, moduleFleet) {
	t.Helper()

	var extra connectorapi.Set
	if declares {
		extra = connectorapi.Set{
			connectorapi.ArgumentKey(httpapi.StartPrintVerb, startArg): {
				Flag: true, Kind: connectorapi.KindOpaque,
			},
		}
	}

	rig := newStickRigWith(t, extra)
	require.NoError(t, rig.plane.graph.Write(t.Context(),
		tuple(t, authz.TypeDevice, rig.id, authz.RelOperator, printingModule)))
	require.NoError(t, rig.plane.graph.Write(t.Context(),
		tuple(t, authz.TypeResourceKind, "storage", authz.RelViewer, printingModule)))

	return rig, modulePrinting(t, rig.plane.graph, rig.plane,
		authz.ActionObserve, authz.ActionOperate, authz.ActionReadStorage)
}

// A module's start arguments ride on the start command, untouched.
func TestAModulePrintCarriesItsStartArgs(t *testing.T) {
	t.Parallel()

	rig, fleet := startArgsRig(t, true)

	started, err := fleet.Print(t.Context(), deviceapi.PrintParams{
		ID: rig.id, Storage: "bench", Source: "part.gcode", Path: "usb/mapped.gcode",
		StartArgs: map[string]string{startArg: `{"1":[2]}`},
	})
	require.NoError(t, err)
	require.NotEmpty(t, started.TransferID)

	require.Eventually(t, func() bool { return len(rig.session.given()) == 1 },
		5*time.Second, 10*time.Millisecond, "the print never started")

	given := rig.session.given()[0]
	require.Equal(t, connectorapi.Capability(httpapi.StartPrintVerb), given.Verb)
	require.JSONEq(t, `{"1":[2]}`, given.Args[startArg])
}

// A printer that does not declare a start argument refuses it before the file
// is sent, and the module is told the argument is the trouble.
func TestAStartArgThePrinterTakesNotSendsNothing(t *testing.T) {
	t.Parallel()

	rig, fleet := startArgsRig(t, false)

	_, err := fleet.Print(t.Context(), deviceapi.PrintParams{
		ID: rig.id, Storage: "bench", Source: "part.gcode", Path: "usb/mapped.gcode",
		StartArgs: map[string]string{startArg: `{"1":[2]}`},
	})
	require.ErrorIs(t, err, deviceapi.ErrArgument)
	require.Empty(t, rig.session.sends(), "the file was sent")
	require.Empty(t, rig.session.given(), "a command was sent")

	// The same print with no start arguments goes ahead on that printer.
	_, err = fleet.Print(t.Context(), deviceapi.PrintParams{
		ID: rig.id, Storage: "bench", Source: "part.gcode", Path: "usb/mapped.gcode",
	})
	require.NoError(t, err)
}

// A start argument the driver would refuse to encode is refused before the file
// is sent, even where the capabilities declare it opaque and take any value.
func TestAStartArgTheDriverRefusesSendsNothing(t *testing.T) {
	t.Parallel()

	rig, fleet := startArgsRig(t, true)

	rig.session.mu.Lock()
	rig.session.checks = connectorapi.ArgumentMalformed.New("the tool mapping names printer tool 0")
	rig.session.mu.Unlock()

	_, err := fleet.Print(t.Context(), deviceapi.PrintParams{
		ID: rig.id, Storage: "bench", Source: "part.gcode", Path: "usb/mapped.gcode",
		StartArgs: map[string]string{startArg: `{"1":[0]}`},
	})
	require.ErrorIs(t, err, deviceapi.ErrArgument)
	require.Empty(t, rig.session.sends(), "the file was sent")
	require.Empty(t, rig.session.given(), "a command was sent")
}
