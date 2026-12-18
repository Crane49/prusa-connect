package xbuddy

import (
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// A Prusa Pro HT90 registers with its device type code. It is filed under its
// model, a profile covers it on any firmware, and the profile is the CORE One's
// without what the CORE One alone or a Buddy board alone has.
func TestAnHT90IsFiledUnderItsModelAndProfiled(t *testing.T) {
	t.Parallel()

	if got := modelOf("6.1.0"); got != "HT90" {
		t.Fatalf("type 6.1.0 is filed as %q, want HT90", got)
	}

	if got := modelOf("MK4S"); got != "MK4S" {
		t.Errorf("a model name is filed as %q, want it kept", got)
	}

	registry, err := NewDriver(ModeNone, 1, 0, "", nil).Profiles()
	if err != nil {
		t.Fatal(err)
	}

	for _, firmware := range []string{"1.0.0", "6.4.0"} {
		matched, ok := registry.Match("HT90", connectorapi.NewFirmwareLabel(firmware))
		if !ok {
			t.Fatalf("no profile covers an HT90 on firmware %s", firmware)
		}

		for _, has := range []connectorapi.Capability{
			connectorapi.VerbFileUpload, "core.command.start_print", "core.command.start_inline_download",
			"core.command.delete_file", "core.command.set_chamber_target_temp",
		} {
			if !matched.Capabilities.Has(has) {
				t.Errorf("the HT90 profile lacks %s", has)
			}
		}

		for key := range matched.Capabilities {
			for _, lacks := range []string{
				"core.command.cancel_object", "core.command.set_addon_power", "core.feature.set_addon_params",
			} {
				if key.String() == lacks || len(key.String()) > len(lacks) && key.String()[:len(lacks)+1] == lacks+"#" {
					t.Errorf("the HT90 profile carries %s", key)
				}
			}
		}
	}

	if _, ok := registry.Match("CoreOne", connectorapi.NewFirmwareLabel("6.4.0")); !ok {
		t.Error("adding the HT90 lost the CORE One")
	}

	declared := dialect().Models
	if len(declared) != 1 || declared[0].Model != "HT90" || declared[0].DisplayName != "Prusa Pro HT90" {
		t.Errorf("the dialect declares %+v, want the HT90", declared)
	}
}

// The XL+ reports XLP, which an alias files under the XL: it has the XL's
// volume and toolheads. The HT90 has the square around its round bed.
func TestModelTablesAnswerThroughTheProfileFiling(t *testing.T) {
	t.Parallel()

	xl, _ := buildVolumeOf("XL")
	if got, ok := buildVolumeOf("XLP"); !ok || got != xl {
		t.Errorf("the XL+ has volume %+v, %v; want the XL's %+v", got, ok, xl)
	}

	if heads, ok := headsOf("XLP"); !ok || heads != 5 {
		t.Errorf("the XL+ has %d heads, %v; want the XL's 5", heads, ok)
	}

	if got, ok := buildVolumeOf("6.1.0"); !ok || got != (buildVolume{x: 300, y: 300, z: 405}) {
		t.Errorf("the HT90 has volume %+v, %v", got, ok)
	}
}

// A path on the HT90's drive goes to the machine under the folder it shows the
// drive as, and every path the machine reports on it, a job's included, comes
// back under the drive's name. Another machine's paths are left alone.
func TestAnHT90sDrivePathsAreTranslatedBothWays(t *testing.T) {
	t.Parallel()

	ht90 := &Session{identity: connectorapi.Identity{Model: "HT90"}}

	for caller, machine := range map[string]string{
		"usb":              "/local/usb",
		"usb/farm/a.gcode": "/local/usb/farm/a.gcode",
		"/usb/a.gcode":     "/local/usb/a.gcode",
		"local/a.gcode":    "local/a.gcode",
		"usbstick/a.gcode": "usbstick/a.gcode",
	} {
		if got := ht90.machinePath(caller); got != machine {
			t.Errorf("machinePath(%q) = %q, want %q", caller, got, machine)
		}
	}

	for machine, host := range map[string]string{
		"/local/usb/Rocket.gcode": "usb/Rocket.gcode",
		"local/usb":               "usb",
		"/local/a.gcode":          "local/a.gcode",
		"/local/usbx/a.gcode":     "local/usbx/a.gcode",
	} {
		if got := ht90.hostPath(machine); got != host {
			t.Errorf("hostPath(%q) = %q, want %q", machine, got, host)
		}
	}

	mk4 := &Session{identity: connectorapi.Identity{Model: "MK4"}}
	if got := mk4.machinePath("usb/a.gcode"); got != "usb/a.gcode" {
		t.Errorf("an MK4's path became %q", got)
	}
}
