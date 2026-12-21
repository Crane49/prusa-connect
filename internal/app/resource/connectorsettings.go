package resource

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
)

// connectorSettingsObject names the object in a refusal a client reads.
const connectorSettingsObject = "connector_settings"

// ConnectorSettings is the settings stored for every connector, by instance
// name and then by key. It checks no access: the start reads it before any
// caller exists. A key the driver does not declare may be in it, written by
// hand, and the caller drops it.
func (s *Store) ConnectorSettings() (map[string]map[string]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	overlay, err := s.readOverlay()
	if err != nil {
		return nil, err
	}

	return cloneConnectorSettings(overlay.Connectors), nil
}

// ReadConnectorSettings is the stored settings and the overlay's version, for
// a caller who may configure connectors. It takes configure_resource on the
// driver kind, the grant endpoint writes take. A caller without it gets the
// refusal for settings that do not exist, so the answer shows nothing about
// the configuration.
func (s *Store) ReadConnectorSettings(
	ctx context.Context, principal string,
) (map[string]map[string]json.RawMessage, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.authorizeConnectorSettings(ctx, principal); err != nil {
		return nil, "", err
	}

	read, err := readInputs(s.paths)
	if err != nil {
		return nil, "", s.internal("read the configuration", err)
	}

	doc, err := document(read)
	if err != nil {
		return nil, "", s.internal("parse the configuration", err)
	}

	overlay, err := parseOverlay(read.overlay)
	if err != nil {
		return nil, "", s.internal("parse the overlay", err)
	}

	return cloneConnectorSettings(overlay.Connectors), doc.Version, nil
}

// RecordConnectorSettings replaces the settings stored for one connector and
// changes no other member of the file. An empty map removes them. The caller
// has checked each key against the driver's options and built the driver with
// them. It answers the overlay's new version.
func (s *Store) RecordConnectorSettings(
	ctx context.Context, principal, name string, settings map[string]json.RawMessage, pre httpapi.Precondition,
) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.authorizeConnectorSettings(ctx, principal); err != nil {
		return "", err
	}

	read, err := readInputs(s.paths)
	if err != nil {
		return "", s.internal("read the configuration", err)
	}

	doc, err := document(read)
	if err != nil {
		return "", s.internal("parse the configuration", err)
	}

	if !pre.Holds(true, doc.Version) {
		return "", httpfault.VersionConflict(httpfault.Reference(connectorSettingsObject, name), doc.Version)
	}

	overlay, err := parseOverlay(read.overlay)
	if err != nil {
		return "", s.internal("parse the overlay", err)
	}

	if pre.DryRun {
		return doc.Version, nil
	}

	next := overlay
	next.Connectors = cloneConnectorSettings(overlay.Connectors)

	if len(settings) == 0 {
		delete(next.Connectors, name)
	} else {
		if next.Connectors == nil {
			next.Connectors = map[string]map[string]json.RawMessage{}
		}

		next.Connectors[name] = maps.Clone(settings)
	}

	if len(next.Connectors) == 0 {
		next.Connectors = nil
	}

	return s.commit(ctx, next, read)
}

// authorizeConnectorSettings needs configure_resource on the driver kind.
func (s *Store) authorizeConnectorSettings(ctx context.Context, principal string) error {
	who, err := s.subject(principal)
	if err != nil {
		return err
	}

	writes, err := s.writable(ctx, who, endpointKind)
	if err != nil {
		return err
	}

	if !writes {
		return httpfault.ResourceNotFound(httpfault.Reference(connectorSettingsObject, "connectors"))
	}

	return nil
}

func cloneConnectorSettings(in map[string]map[string]json.RawMessage) map[string]map[string]json.RawMessage {
	if in == nil {
		return nil
	}

	out := make(map[string]map[string]json.RawMessage, len(in))
	for name, settings := range in {
		out[name] = maps.Clone(settings)
	}

	return out
}
