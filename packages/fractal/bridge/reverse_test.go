package bridge_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/prusa3d/fractal-link/bridge"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi/connectorapitest"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
)

// reversed reads mapping.json the other way.
func reversed(t *testing.T) *bridge.Reverse {
	t.Helper()

	made, err := mapping(t).Reverse()
	if err != nil {
		t.Fatalf("read the mapping table the other way: %v", err)
	}

	return made
}

// TestTheStateOfAPrinterBelowReadsBack: every state path mapping.json reads
// for a printer of this server comes back with the same value on a server
// above, through the properties the bridge reports.
func TestTheStateOfAPrinterBelowReadsBack(t *testing.T) {
	t.Parallel()

	state := telemetry()
	fleet := newFleet(printer(printerOne, state))
	made := build(t, fleet, newNode(), fixed(at()))

	if err := made.Sync(t.Context()); err != nil {
		t.Fatalf("read the devices: %v", err)
	}

	back := make(map[string]json.RawMessage)

	for _, iface := range mapping(t).Interfaces() {
		props, _, err := made.Snapshot(printerOne, iface.Name)
		if err != nil {
			t.Fatalf("read %s: %v", iface.Name, err)
		}

		for _, patch := range reversed(t).State(iface.Name, iface.InstanceID(1), props) {
			back[patch.Path] = patch.Value
		}
	}

	for path, want := range state {
		if got := back[path]; string(got) != string(want) {
			t.Errorf("%s reads back as %s, want %s", path, got, want)
		}
	}
}

// TestAValueWithNoWordReadsBackAsNull: a value of an enumeration that no word
// of the table converts to reads back as null, and BLOCKED as the word the
// table names in reverse.
func TestAValueWithNoWordReadsBackAsNull(t *testing.T) {
	t.Parallel()

	for name, row := range map[string]struct {
		iface fractal.InterfaceName
		props fractal.Props
		path  string
		want  string
	}{
		"blocked":              {"Printer1", fractal.Props{"state": json.RawMessage(`"BLOCKED"`)}, "/state", `"IDLE"`},
		"other filament":       {"FDMPrinterHead1", fractal.Props{"material": json.RawMessage(`"OTHER"`)}, materialPath, `null`},
		"a heater that is off": {"FDMPrinter1", fractal.Props{"targetBed": json.RawMessage(`null`)}, "/temperature/bed_target", `0`},
		"a print that runs":    {"PrintOutcome1", fractal.Props{"outcome": json.RawMessage(`null`)}, "/job/outcome", `null`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, patch := range reversed(t).State(row.iface, "1", row.props) {
				if patch.Path == row.path {
					if string(patch.Value) != row.want {
						t.Fatalf("%s reads back as %s, want %s", row.path, patch.Value, row.want)
					}

					return
				}
			}

			t.Fatalf("no patch for %s", row.path)
		})
	}
}

// TestAPrintThatEndedKeepsItsNumber: PrintJob1 reads null once the print
// ends, and the number of the print is not read back as gone, so the server
// above ends the print it numbers. The progress is read back as null.
func TestAPrintThatEndedKeepsItsNumber(t *testing.T) {
	t.Parallel()

	patches := reversed(t).State("PrintJob1", "1", fractal.Props{
		"currentJobID": json.RawMessage(`null`),
		"progress":     json.RawMessage(`null`),
	})

	got := map[string]string{}
	for _, patch := range patches {
		got[patch.Path] = string(patch.Value)
	}

	if want := map[string]string{"/job/progress": "null"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the ended print reads back as %v, want %v", got, want)
	}
}

// materialPath is the material of head 0.
const materialPath = "/tools/0/material_package_instance/package/material/abbreviation"

// TestACommandBecomesTheFractalCallItCameFrom: a command to a printer below
// becomes the method call or the property change the bridge below turns back
// into the same command.
func TestACommandBecomesTheFractalCallItCameFrom(t *testing.T) {
	t.Parallel()

	for name, row := range map[string]struct {
		cmd  connectorapi.Command
		want bridge.Call
	}{
		"a speed": {
			cmd:  connectorapi.Command{Verb: "core.command.set_speed", Args: map[string]string{"speed": "120"}},
			want: bridge.Call{Interface: "Printer1", Instance: "1", Props: fractal.Props{"speed": json.RawMessage(`120`)}},
		},
		"a heater off on the second head": {
			cmd: connectorapi.Command{
				Verb: "core.command.set_nozzle_temperature",
				Args: map[string]string{"nozzle_temperature": "0", "tool": "1"},
			},
			want: bridge.Call{
				Interface: "FDMPrinterHead1", Instance: "2", Props: fractal.Props{"targetNozzle": json.RawMessage(`null`)},
			},
		},
		"a pause": {
			cmd:  connectorapi.Command{Verb: "core.command.pause_print"},
			want: bridge.Call{Interface: "Printer1", Instance: "1", Method: "PauseJob", Params: []json.RawMessage{}},
		},
		"a print of a file on the printer": {
			cmd: connectorapi.Command{Verb: "core.command.start_print", Args: map[string]string{"path": "/usb/a.bgcode"}},
			want: bridge.Call{
				Interface: "Printer1", Instance: "1", Method: "PrintFile",
				Params: []json.RawMessage{json.RawMessage(`"file:///usb/a.bgcode"`)},
			},
		},
		"a home of two axes": {
			cmd: connectorapi.Command{Verb: "core.command.home", Args: map[string]string{"axis": "XZ"}},
			want: bridge.Call{
				Interface: "FDMPrinter1", Instance: "1", Method: "Home",
				Params: []json.RawMessage{json.RawMessage(`true`), json.RawMessage(`false`), json.RawMessage(`true`)},
			},
		},
		"a home of every axis": {
			cmd: connectorapi.Command{Verb: "core.command.home"},
			want: bridge.Call{
				Interface: "FDMPrinter1", Instance: "1", Method: "Home",
				Params: []json.RawMessage{json.RawMessage(`true`), json.RawMessage(`true`), json.RawMessage(`true`)},
			},
		},
		"a filament by the printer's name": {
			cmd: connectorapi.Command{Verb: "core.command.load_filament", Args: map[string]string{"filament": "FLEX"}},
			want: bridge.Call{
				Interface: "FDMPrinterHead1", Instance: "1", Method: "LoadFilament",
				Params: []json.RawMessage{json.RawMessage(`"TPU"`)},
			},
		},
		"an extrusion with no feedrate": {
			cmd: connectorapi.Command{Verb: "core.command.move_e", Args: map[string]string{"length": "5"}},
			want: bridge.Call{
				Interface: "FDMPrinterHead1", Instance: "1", Method: "Extrude",
				Params: []json.RawMessage{json.RawMessage(`5`)},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := reversed(t).Command(row.cmd)
			if err != nil {
				t.Fatalf("Command: %v", err)
			}

			if !reflect.DeepEqual(got, row.want) {
				t.Fatalf("Command gave %+v, want %+v", got, row.want)
			}
		})
	}
}

// TestACommandTheTableCannotCarryIsRefused: a verb no row names, an argument
// the call needs and does not get, and one of the wrong type are refused.
func TestACommandTheTableCannotCarryIsRefused(t *testing.T) {
	t.Parallel()

	for name, row := range map[string]struct {
		cmd  connectorapi.Command
		want error
	}{
		"no row":       {connectorapi.Command{Verb: "core.command.send_gcode"}, bridge.ErrVerbNotMapped},
		"no speed":     {connectorapi.Command{Verb: "core.command.set_speed"}, bridge.ErrArgMissing},
		"a word speed": {connectorapi.Command{Verb: "core.command.set_speed", Args: map[string]string{"speed": "fast"}}, bridge.ErrArgInvalid},
		"no path":      {connectorapi.Command{Verb: "core.command.start_print"}, bridge.ErrArgMissing},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := reversed(t).Command(row.cmd); !errors.Is(err, row.want) {
				t.Fatalf("Command returned %v, want %v", err, row.want)
			}
		})
	}
}

// TestTheBaselineOfThePrintersBelowIsSound: the verbs the table carries
// satisfy the descriptor rules a driver's baseline is held to.
func TestTheBaselineOfThePrintersBelowIsSound(t *testing.T) {
	t.Parallel()

	baseline := reversed(t).Baseline()
	for _, problem := range connectorapitest.BaselineErrors(baseline) {
		t.Error(problem)
	}

	if !baseline.Has("core.command.pause_print") {
		t.Error("the baseline lacks the pause, which Printer1.PauseJob carries")
	}
}
