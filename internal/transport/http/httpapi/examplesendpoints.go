package httpapi

import "encoding/json"

// connectorEndpointExamples are the worked examples for the addresses this
// server dials. They are in this file because examples.go is at the length
// limit this project holds a source file to.
func connectorEndpointExamples() map[string]operationExample {
	return map[string]operationExample{
		"list-connector-settings": {Response: ConnectorSettingsListing{
			Items: []ConnectorSettingsRow{exampleConnectorSettings()}, Version: "v7",
		}},

		"put-connector-settings": {
			Headers: map[string]string{"If-Match": ifMatchVersion},
			Request: map[string]any{"settings": map[string]any{
				"website_api": true, "website_email": "operator@example.com", "website_password": "xxxxx",
			}},
			Response: ConnectorSettingsListing{
				Items: []ConnectorSettingsRow{exampleConnectorSettings()}, Version: "v8",
			},
		},

		"list-connector-endpoints": {Response: map[string]any{
			"items": []ConnectorEndpoint{exampleConnectorEndpoint()},
		}},

		"put-connector-endpoint": {
			Headers:  map[string]string{"If-Match": ifMatchVersion},
			Request:  connectorEndpointBody{EndpointSpec: exampleConnectorEndpoint().EndpointSpec},
			Response: exampleConnectorEndpoint(),
		},
	}
}

// exampleConnectorEndpoint is one declared address: a Moonraker host on the
// workshop network, switched on, with one dialect option.
func exampleConnectorEndpoint() ConnectorEndpoint {
	return ConnectorEndpoint{
		Connector: "moonraker",
		Address:   "192.168.1.42:7125",
		Enabled:   true,
		Options:   map[string]string{"api_key": "none"},
		Name:      exampleEndpointName,
		Version:   "v7",
	}
}

// exampleConnectorSettings is a Formlabs connector whose Dashboard client is
// in the configuration file and whose website login was stored here.
func exampleConnectorSettings() ConnectorSettingsRow {
	return ConnectorSettingsRow{
		Name:    "formlabs",
		Type:    "formlabs",
		Summary: "A Formlabs resin printer, read through PreFormServer and, optionally, the Formlabs Dashboard.",
		Settings: []ConnectorSettingValue{
			{
				Key: "dashboard_client_id", Type: "string", Source: "file", Value: json.RawMessage(`"an id"`),
				Summary: "The client id of a Formlabs Dashboard API client. Empty reads no Dashboard.",
			},
			{
				Key: "website_api", Type: "bool", Default: "false", Source: "stored", Value: json.RawMessage(`true`),
				Summary: "Pre-release: also read the running print from the Formlabs website's undocumented API.",
			},
			{
				Key: "website_password", Type: "secret", Secret: true, Source: "stored",
				Value: json.RawMessage(`"xxxxx"`), Summary: "The password of that login.",
			},
		},
		RestartNeeded: true,
	}
}
