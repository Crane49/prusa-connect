package manifest

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// KindLink is the kind of a module that joins this server to other servers.
const KindLink = "link"

// DeviceSource is the devices block of a link module that announces devices
// to the host (ADR-20261219-5m2 rule 1). The host reads it at install and
// never from the process.
type DeviceSource struct {
	// Baseline is a connectorapi.Set in JSON: the verbs any device of the
	// module may accept. The host holds every session to it.
	Baseline json.RawMessage `json:"baseline"`
}

// readDeviceSource reads the top-level devices block, and answers nil for a
// module that has none.
func readDeviceSource(tree map[string]any) (*DeviceSource, error) {
	block, declared, err := node(tree, "", "devices")
	if err != nil || !declared {
		return nil, err
	}

	raw, err := json.Marshal(block)
	if err != nil {
		return nil, fmt.Errorf("%w: devices: %w", ErrInvalid, err)
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	var held DeviceSource
	if err = decoder.Decode(&held); err != nil {
		return nil, fmt.Errorf("%w: devices: %w", ErrInvalid, err)
	}

	if !bytes.HasPrefix(bytes.TrimSpace(held.Baseline), []byte("{")) {
		return nil, fmt.Errorf("%w: devices.baseline is missing, expected a mapping", ErrInvalid)
	}

	return &held, nil
}

// holdDeviceSource keeps the devices block to a link module that runs a
// process, because the process answers the host's calls for each device.
func holdDeviceSource(held Manifest) error {
	switch {
	case held.Devices != nil && held.Kind != KindLink:
		return fmt.Errorf("%w: devices is set and kind is %q, and only a module of kind %s announces devices",
			ErrInvalid, held.Kind, KindLink)
	case held.Devices != nil && held.ContractMajor == 0:
		return fmt.Errorf("%w: devices is set and contract_major is not, and a device is served by the "+
			"module's process", ErrInvalid)
	}

	return nil
}
