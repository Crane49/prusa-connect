package xbuddy

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/prusa3d/prusa-connect/internal/printer/profile"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
)

// The machines this dialect reaches that the recorded firmware matrix does not
// carry. The matrix behind internal/printer/profile was extracted from the
// shipping connector's Buddy builder, so a Prusa machine that dials this wire
// with other firmware, such as the Prusa Pro HT90 on the Prusa Connect SDK, has
// no row there. It is declared here, by the driver that talks to it, and never
// added to that generated file.

// derivedProfile is a capability profile written as another model's profile
// less what the machine does not have. The base is the recorded model closest
// to the machine, and every subtraction is a verb or feature the public
// command matrix (docs/src/content/docs/prusa-command-architecture.md) names
// as another machine's own. Subtracting is the safe direction: the worst a
// wrong row here does is withhold a capability, never offer one the base
// machine does not have.
type derivedProfile struct {
	// Model is the machine's name, as its slicer profile's printer_model and
	// this driver's device record give it.
	Model string
	// DisplayName is what the machine is sold as.
	DisplayName string
	// DeviceTypeID is the code the machine registers with where a model name
	// is expected. The driver files the machine under Model when it reports
	// this code.
	DeviceTypeID string
	// Base is the recorded model whose profile this one starts from.
	Base string
	// Firmware is the range of firmware the profile covers. The machine's
	// firmware is versioned apart from Buddy's, and no difference between two
	// of its versions is recorded, so the range is open.
	Firmware profile.Range
	// Without is what the base offers and this machine does not: a verb with
	// every argument under it, or a feature.
	Without []connectorapi.Capability
}

// derivedProfiles is the table. The HT90 is enclosed like the CORE One and
// sets its chamber temperature from its first release, so it starts from the
// CORE One's profile. It is not a Buddy board: object cancelling is Buddy's,
// and the add-on power and the chamber fan and light are the CORE One's own.
//
//nolint:gochecknoglobals // a fixed table, read-only.
var derivedProfiles = []derivedProfile{
	{
		Model:        "HT90",
		DisplayName:  "Prusa Pro HT90",
		DeviceTypeID: "6.1.0",
		Base:         "CoreOne",
		Firmware:     profile.Range{From: "0.0.0"},
		Without: []connectorapi.Capability{
			"core.command.cancel_object",
			"core.command.uncancel_object",
			"core.command.set_addon_power",
			"core.command.set_chamber_fan_target",
			"core.command.set_chamber_led_intensity",
			"core.feature.set_addon_params",
		},
	},
}

// ErrNoBaseProfile reports a derived profile whose base the recorded matrix
// does not carry.
var ErrNoBaseProfile = errors.New("xbuddy: a derived profile names a base no profile carries")

// driverProfiles is the recorded matrix with this driver's own rows added,
// validated as one registry. It is built once: the table and the embedded file
// are both fixed.
//
//nolint:gochecknoglobals // one immutable value, built once.
var driverProfiles = sync.OnceValues(func() (profile.Registry, error) {
	registry, err := profile.Builtin()
	if err != nil {
		return profile.Registry{}, fmt.Errorf("xbuddy: the recorded profiles: %w", err)
	}

	for _, row := range derivedProfiles {
		base, found := baseProfile(registry, row.Base)
		if !found {
			return profile.Registry{}, fmt.Errorf("%w: %s from %s", ErrNoBaseProfile, row.Model, row.Base)
		}

		registry.Profiles = append(registry.Profiles, profile.Profile{
			Model:                row.Model,
			DeviceTypeID:         row.DeviceTypeID,
			FirmwareDeviceTypeID: row.DeviceTypeID,
			Firmware:             row.Firmware,
			Capabilities:         without(base.Capabilities, row.Without),
		})
	}

	if invalid := profile.Validate(registry); invalid != nil {
		return profile.Registry{}, fmt.Errorf("xbuddy: the driver's own profiles: %w", invalid)
	}

	return registry, nil
})

func baseProfile(registry profile.Registry, model string) (profile.Profile, bool) {
	for _, candidate := range registry.Profiles {
		if candidate.Model == model {
			return candidate, true
		}
	}

	return profile.Profile{}, false
}

// without is a copy of set less each named key and every argument under it.
func without(set connectorapi.Set, dropped []connectorapi.Capability) connectorapi.Set {
	out := set.Clone()

	for key := range out {
		for _, drop := range dropped {
			if key == drop || strings.HasPrefix(key.String(), drop.String()+"#") {
				delete(out, key)
			}
		}
	}

	return out
}

// declaredModels are the rows this driver adds to the device-model vocabulary:
// the machines it carries a profile for that the core's catalogue does not
// name.
func declaredModels() []connectorapi.DeviceModel {
	out := make([]connectorapi.DeviceModel, 0, len(derivedProfiles))

	for _, row := range derivedProfiles {
		out = append(out, connectorapi.DeviceModel{Model: row.Model, DisplayName: row.DisplayName, Vendor: Vendor})
	}

	return out
}

// modelOf is the model a machine is filed under. A machine that registers with
// a device type code instead of a model name, such as 7.1.0 for a CORE One
// or 6.1.0 for an HT90, is filed under the model that code names in this
// driver's profiles, which is the name its slicer profile and every page use.
// Any other spelling is kept as the machine wrote it.
func modelOf(reported string) string {
	registry, err := driverProfiles()
	if err != nil {
		return reported
	}

	trimmed := strings.TrimSpace(reported)

	for _, candidate := range registry.Profiles {
		if candidate.DeviceTypeID != "" && candidate.DeviceTypeID == trimmed {
			return candidate.Model
		}
	}

	return reported
}

// profiledModel is the model a spelling is filed under in this driver's
// profiles, through the same rules the profile lookup uses: an alias row such
// as the XL+'s XLP files it under the XL, so the XL's tables answer for it. A
// spelling no profile reaches is kept as written.
func profiledModel(reported string) string {
	trimmed := strings.TrimSpace(reported)

	registry, err := driverProfiles()
	if err != nil {
		return trimmed
	}

	if model, ok := registry.Canonical(trimmed); ok {
		return model
	}

	return trimmed
}
