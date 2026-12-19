package install

import (
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v3"
)

// DevicesBlock is a link module's devices block as its manifest wrote it
// (ADR-20261219-5m2 rule 1). The baseline is JSON with connectorapi's names,
// read and written through JSON in both files as DriverBlock is.
type DevicesBlock struct {
	// Baseline is a connectorapi.Set in JSON.
	Baseline json.RawMessage `json:"baseline" yaml:"baseline"`
}

// devicesJSON is DevicesBlock with no methods, so encoding it does not recurse.
type devicesJSON DevicesBlock

// MarshalYAML writes the block as the tree its JSON makes.
func (d DevicesBlock) MarshalYAML() (any, error) {
	raw, err := json.Marshal(devicesJSON(d))
	if err != nil {
		return nil, fmt.Errorf("encode the devices block: %w", err)
	}

	var tree any
	if err = json.Unmarshal(raw, &tree); err != nil {
		return nil, fmt.Errorf("encode the devices block: %w", err)
	}

	return tree, nil
}

// UnmarshalYAML reads the block through its JSON.
func (d *DevicesBlock) UnmarshalYAML(node *yaml.Node) error {
	var tree any
	if err := node.Decode(&tree); err != nil {
		return fmt.Errorf("read the devices block: %w", err)
	}

	raw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("read the devices block: %w", err)
	}

	var held devicesJSON
	if err = json.Unmarshal(raw, &held); err != nil {
		return fmt.Errorf("read the devices block: %w", err)
	}

	*d = DevicesBlock(held)

	return nil
}
