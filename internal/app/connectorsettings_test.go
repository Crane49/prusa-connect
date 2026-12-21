package app

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/extension"
)

// settingsOptions is a driver's declared options, shaped like the Formlabs
// driver's website keys.
func settingsOptions() []extension.Option {
	return []extension.Option{
		{Key: "dashboard_client_id", Type: extension.OptionString},
		{Key: "website_api", Type: extension.OptionBool, Default: "false"},
		{Key: "website_email", Type: extension.OptionString},
		{Key: "website_password", Type: extension.OptionSecret},
		{Key: "poll_interval", Type: extension.OptionDuration, Default: "10s"},
	}
}

func rawJSON(text string) json.RawMessage { return json.RawMessage(text) }

// TestTheFileWinsOverAStoredSetting holds ADR-20261221-rzv rule 2: a stored key
// is added only where the file sets nothing, and a key the driver does not
// declare is never added.
func TestTheFileWinsOverAStoredSetting(t *testing.T) {
	t.Parallel()

	file := rawJSON(`{"dashboard_client_id":"from-file","website_api":false}`)
	stored := map[string]json.RawMessage{
		"website_api":   rawJSON(`true`),
		"website_email": rawJSON(`"operator@example.com"`),
		"not_declared":  rawJSON(`1`),
	}

	merged, used, err := withStoredSettings(file, stored, settingsOptions())
	require.NoError(t, err)

	var block map[string]any
	require.NoError(t, json.Unmarshal(merged, &block))

	require.Equal(t, false, block["website_api"], "the file's value was replaced by the stored one")
	require.Equal(t, "operator@example.com", block["website_email"])
	require.Equal(t, "from-file", block["dashboard_client_id"])
	require.NotContains(t, block, "not_declared", "a key the driver does not declare reached the driver")
	require.Equal(t, map[string]json.RawMessage{"website_email": rawJSON(`"operator@example.com"`)}, used)
}

func TestNoStoredSettingsLeavesTheFileAsItIs(t *testing.T) {
	t.Parallel()

	file := rawJSON(`{"website_api":true}`)

	merged, used, err := withStoredSettings(file, nil, settingsOptions())
	require.NoError(t, err)
	require.Equal(t, file, merged)
	require.Empty(t, used)
}

// TestAStoredCredentialIsKeptByTheMarker holds rule 5 on the write side.
func TestAStoredCredentialIsKeptByTheMarker(t *testing.T) {
	t.Parallel()

	stored := map[string]json.RawMessage{"website_password": rawJSON(`"the-password"`)}

	next, err := nextSettings(settingsOptions(), map[string]json.RawMessage{}, stored, map[string]json.RawMessage{
		"website_password": rawJSON(`"xxxxx"`),
		"website_api":      rawJSON(`true`),
	})
	require.NoError(t, err)
	require.Equal(t, rawJSON(`"the-password"`), next["website_password"])
	require.Equal(t, rawJSON(`true`), next["website_api"])
}

func TestTheMarkerWithNothingStoredIsRefused(t *testing.T) {
	t.Parallel()

	_, err := nextSettings(settingsOptions(), map[string]json.RawMessage{}, nil, map[string]json.RawMessage{
		"website_password": rawJSON(`"xxxxx"`),
	})
	requireFaultCode(t, err, httpfault.CodeRequestInvalid())
}

// TestAWriteIsHeldToTheDriversOptionsAndTheFile holds rule 1 and rule 2 on
// the write side.
func TestAWriteIsHeldToTheDriversOptionsAndTheFile(t *testing.T) {
	t.Parallel()

	file := map[string]json.RawMessage{"dashboard_client_id": rawJSON(`"from-file"`)}

	for name, sent := range map[string]map[string]json.RawMessage{
		"an undeclared key":         {"not_declared": rawJSON(`1`)},
		"a key the file sets":       {"dashboard_client_id": rawJSON(`"other"`)},
		"a bool that is not a bool": {"website_api": rawJSON(`"yes"`)},
		"a duration that is not":    {"poll_interval": rawJSON(`"soon"`)},
	} {
		_, err := nextSettings(settingsOptions(), file, nil, sent)
		require.Error(t, err, name)
		requireFaultCode(t, err, httpfault.CodeRequestInvalid())
	}
}

func TestNullAndEmptyLeaveAKeyOut(t *testing.T) {
	t.Parallel()

	next, err := nextSettings(settingsOptions(), map[string]json.RawMessage{},
		map[string]json.RawMessage{"website_email": rawJSON(`"old@example.com"`)},
		map[string]json.RawMessage{"website_email": rawJSON(`""`), "website_api": rawJSON(`null`)})
	require.NoError(t, err)
	require.Empty(t, next)
}

// TestARestartIsNeededWhenTheStoredSettingsMoved holds rule 6.
func TestARestartIsNeededWhenTheStoredSettingsMoved(t *testing.T) {
	t.Parallel()

	require.True(t, sameSettings(nil, map[string]json.RawMessage{}))
	require.True(t, sameSettings(
		map[string]json.RawMessage{"website_api": rawJSON(`true`)},
		map[string]json.RawMessage{"website_api": rawJSON(` true `)}))
	require.False(t, sameSettings(
		map[string]json.RawMessage{"website_api": rawJSON(`true`)},
		map[string]json.RawMessage{"website_api": rawJSON(`false`)}))
	require.False(t, sameSettings(map[string]json.RawMessage{"website_api": rawJSON(`true`)}, nil))
}
