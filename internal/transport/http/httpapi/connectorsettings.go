package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
)

// The connector settings paths. A connector is addressed by the instance name
// it is declared under in core.connectors.
const (
	connectorSettingsPath    = "/api/v1/connector-settings"
	connectorSettingsOnePath = connectorSettingsPath + "/{name}"
)

// ConnectorSettingsStore is the settings a person may store for each declared
// connector from the web app. It is satisfied by the composition root, which
// holds the connectors this process built and the machine-owned overlay. See
// ADR-20261221-rzv.
type ConnectorSettingsStore interface {
	// ConnectorSettings is every declared connector with its settings.
	ConnectorSettings(ctx context.Context, principal string) (ConnectorSettingsListing, error)
	// StoreConnectorSettings replaces the settings stored for one connector.
	// It answers every connector as the next read would.
	StoreConnectorSettings(
		ctx context.Context, principal, name string, settings map[string]json.RawMessage, pre Precondition,
	) (ConnectorSettingsListing, error)
}

// ConnectorSettingsListing is the connectors and the version of the overlay
// their stored settings were read from.
type ConnectorSettingsListing struct {
	Items   []ConnectorSettingsRow `json:"items"   doc:"Every connector declared under core.connectors, in the order of their names."`
	Version string                 `json:"version" doc:"The version of the overlay the stored settings were read from. A write quotes it in If-Match."`
}

// ConnectorSettingsRow is one declared connector and each setting its driver
// declares.
type ConnectorSettingsRow struct {
	Name          string                  `json:"name"           doc:"The instance name the connector is declared under in core.connectors."`
	Type          string                  `json:"type"           doc:"The driver type, as core.connectors.<name>.type names it."`
	Summary       string                  `json:"summary"        doc:"What the driver says it does."`
	Settings      []ConnectorSettingValue `json:"settings"       doc:"Each setting the driver declares, in the order it declares them."`
	RestartNeeded bool                    `json:"restart_needed" doc:"True when the stored settings differ from the ones the running connector was built with. A stored change takes effect at the next start."`
}

// ConnectorSettingValue is one setting a driver declares, with where its
// value comes from.
type ConnectorSettingValue struct {
	Key      string          `json:"key"               doc:"The key as an operator writes it, in lower_snake_case."`
	Type     string          `json:"type"              doc:"The shape of the value: string, int, number, bool, duration, url, secret, list or object."`
	Required bool            `json:"required"          doc:"Whether the driver refuses to start without it."`
	Default  string          `json:"default,omitempty" doc:"What a missing optional key means, as an operator would write it."`
	Summary  string          `json:"summary"           doc:"One line saying what the key does."`
	Secret   bool            `json:"secret"            doc:"Whether the value is a credential. A credential is never read back: a stored one reads as xxxxx."`
	Source   string          `json:"source,omitempty"  doc:"Where the value in use comes from: file when the configuration file sets it, which wins and cannot be changed here, or stored when it was stored here. Absent for a key set nowhere, which takes its default." enum:"file,stored"`
	Value    json.RawMessage `json:"value,omitempty"   doc:"The value in use, as JSON. Absent for a key set nowhere, and xxxxx for a credential that is set."`
}

type connectorSettingsOutput struct {
	ETag string `header:"ETag" doc:"The version of the overlay, the one the body names."`
	Body ConnectorSettingsListing
}

// ConnectorSettingsRef is the connector a path names. It is exported because
// Huma binds parameters by reflection and cannot write into an unexported
// embedded field.
type ConnectorSettingsRef struct {
	Name string `path:"name" maxLength:"63" doc:"The connector's instance name." example:"formlabs"`
}

type putConnectorSettingsInput struct {
	ConnectorSettingsRef

	IfMatch string `header:"If-Match" doc:"The ETag last read, quotes included."`
	DryRun  bool   `                  doc:"Check the settings, building the driver with them, without storing them." query:"dry_run" example:"true"`

	Body struct {
		Settings map[string]json.RawMessage `json:"settings" doc:"Every setting to store, by key. A key left out, or sent as null, is not stored. xxxxx for a credential keeps the one stored. A key the configuration file sets is refused."`
	}
}

// registerConnectorSettings publishes the connector settings a person may
// store from the web app.
func registerConnectorSettings(api huma.API, store ConnectorSettingsStore) {
	register(api, huma.Operation{
		OperationID: "list-connector-settings",
		Method:      http.MethodGet,
		Path:        connectorSettingsPath,
		Summary:     "The settings of each connector",
		Description: "Every connector declared under core.connectors, with each setting its driver " +
			"declares and where the value in use comes from. A key the configuration file sets wins " +
			"and is listed with source file. A credential is never read back. It takes " +
			"configure_resource on the driver kind, the grant connector endpoint writes take.",
		Tags:   []string{"resources"},
		Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, _ *struct{}) (*connectorSettingsOutput, error) {
		if store == nil {
			return nil, httpfault.ResourceNotFound(httpfault.Reference("connector_settings", "connectors"))
		}

		listing, err := store.ConnectorSettings(ctx, principalFrom(ctx))
		if err != nil {
			return nil, err
		}

		return connectorSettingsAnswer(listing)
	})

	register(api, huma.Operation{
		OperationID: "put-connector-settings",
		Method:      http.MethodPut,
		Path:        connectorSettingsOnePath,
		Summary:     "Store the settings of one connector",
		Description: "Stores the settings in the machine-owned overlay and answers every connector, as " +
			"the listing does. They take effect at the next " +
			"start, because a connector is built once; restart_needed says so until then. Each key " +
			"must be one the driver declares and the configuration file does not set. The driver is " +
			"built with the new settings first, without connecting, and a setting it refuses is " +
			"refused here and not stored. A credential is never read back: send xxxxx to keep the " +
			"one stored. If-Match is required, because the overlay has other writers. It takes " +
			"configure_resource on the driver kind.",
		Tags:          []string{"resources"},
		DefaultStatus: http.StatusOK,
		Errors:        mutationErrors,
	}, func(ctx context.Context, in *putConnectorSettingsInput) (*connectorSettingsOutput, error) {
		if store == nil {
			return nil, httpfault.ResourceNotFound(httpfault.Reference("connector_settings", in.Name))
		}

		pre, err := precondition(in.IfMatch, "", in.DryRun)
		if err != nil {
			return nil, err
		}

		listing, err := store.StoreConnectorSettings(ctx, principalFrom(ctx), in.Name, in.Body.Settings, pre)
		if err != nil {
			return nil, err
		}

		return connectorSettingsAnswer(listing)
	})
}

// connectorSettingsAnswer frames a listing, with its version as the ETag too.
func connectorSettingsAnswer(listing ConnectorSettingsListing) (*connectorSettingsOutput, error) {
	if listing.Items == nil {
		listing.Items = []ConnectorSettingsRow{}
	}

	out := &connectorSettingsOutput{Body: listing}

	if listing.Version != "" {
		etag, err := validatedETag(listing.Version)
		if err != nil {
			return nil, err
		}

		out.ETag = etag
	}

	return out, nil
}
