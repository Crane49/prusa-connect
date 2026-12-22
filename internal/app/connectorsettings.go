package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/internal/app/config"
	"github.com/prusa3d/prusa-connect/internal/app/resource"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/extension"
)

// The connector settings a person stores in the web app, in the overlay. A
// key the operator's file sets wins, a credential is never read back, and a
// change takes effect at the next start. ADR-20261221-rzv has the rules.

// secretKept is what a read answers for a stored credential, and what a write
// sends to keep it. It is the marker every other credential read answers.
const secretKept = resource.RedactedValue

// The sources a setting's value comes from.
const (
	settingFromFile   = "file"
	settingFromStored = "stored"
)

// connectorSettingsStore is the part of the resource store that keeps the
// stored settings.
type connectorSettingsStore interface {
	ReadConnectorSettings(ctx context.Context, principal string) (map[string]map[string]json.RawMessage, string, error)
	RecordConnectorSettings(
		ctx context.Context, principal, name string, settings map[string]json.RawMessage, pre httpapi.Precondition,
	) (string, error)
}

// connectorSettings answers the connector settings page. It holds what this
// process built: the registry, the declarations and the stored settings each
// connector was built with, so it can say when a restart is needed.
type connectorSettings struct {
	store     connectorSettingsStore
	types     *connectorapi.Registry
	declared  []config.NamedConnector
	builtWith map[string]map[string]json.RawMessage
}

var _ httpapi.ConnectorSettingsStore = (*connectorSettings)(nil)

func newConnectorSettings(store connectorSettingsStore, plane connectorPlane) *connectorSettings {
	return &connectorSettings{
		store: store, types: plane.types, declared: plane.declared, builtWith: plane.builtWith,
	}
}

// ConnectorSettings is httpapi.ConnectorSettingsStore.
func (c *connectorSettings) ConnectorSettings(
	ctx context.Context, principal string,
) (httpapi.ConnectorSettingsListing, error) {
	stored, version, err := c.store.ReadConnectorSettings(ctx, principal)
	if err != nil {
		return httpapi.ConnectorSettingsListing{}, err
	}

	listing := httpapi.ConnectorSettingsListing{Items: []httpapi.ConnectorSettingsRow{}, Version: version}

	for _, declared := range c.declared {
		row, rowErr := c.row(declared, stored[declared.Name])
		if rowErr != nil {
			return httpapi.ConnectorSettingsListing{}, rowErr
		}

		listing.Items = append(listing.Items, row)
	}

	return listing, nil
}

// StoreConnectorSettings is httpapi.ConnectorSettingsStore.
func (c *connectorSettings) StoreConnectorSettings(
	ctx context.Context, principal, name string, settings map[string]json.RawMessage, pre httpapi.Precondition,
) (httpapi.ConnectorSettingsListing, error) {
	// The read is the access check, and it gives what a credential keeps.
	stored, _, err := c.store.ReadConnectorSettings(ctx, principal)
	if err != nil {
		return httpapi.ConnectorSettingsListing{}, err
	}

	declared, ok := c.find(name)
	if !ok {
		return httpapi.ConnectorSettingsListing{}, httpfault.ResourceNotFound(
			httpfault.Reference("connector_settings", name))
	}

	registration, err := c.types.Lookup(connectorapi.TypeName(declared.Connector.Type))
	if err != nil {
		return httpapi.ConnectorSettingsListing{}, httpfault.Unexpected("find the connector's driver").Wrap(err)
	}

	fileBlock, err := connectorBlock(declared)
	if err != nil {
		return httpapi.ConnectorSettingsListing{}, httpfault.Unexpected("read the connector's config block").Wrap(err)
	}

	next, err := nextSettings(declaredOptions(registration), fileBlock, stored[name], settings)
	if err != nil {
		return httpapi.ConnectorSettingsListing{}, err
	}

	if err = checkBuilds(registration, declared, fileBlock, next); err != nil {
		return httpapi.ConnectorSettingsListing{}, err
	}

	if _, err = c.store.RecordConnectorSettings(ctx, principal, name, next, pre); err != nil {
		return httpapi.ConnectorSettingsListing{}, err
	}

	return c.ConnectorSettings(ctx, principal)
}

func (c *connectorSettings) find(name string) (config.NamedConnector, bool) {
	for _, declared := range c.declared {
		if declared.Name == name {
			return declared, true
		}
	}

	return config.NamedConnector{}, false
}

// row is one connector as the page reads it.
func (c *connectorSettings) row(
	declared config.NamedConnector, stored map[string]json.RawMessage,
) (httpapi.ConnectorSettingsRow, error) {
	registration, err := c.types.Lookup(connectorapi.TypeName(declared.Connector.Type))
	if err != nil {
		return httpapi.ConnectorSettingsRow{}, httpfault.Unexpected("find the connector's driver").Wrap(err)
	}

	fileBlock, err := connectorBlock(declared)
	if err != nil {
		return httpapi.ConnectorSettingsRow{}, httpfault.Unexpected("read the connector's config block").Wrap(err)
	}

	options := declaredOptions(registration)
	usable := usableStored(stored, options, fileBlock)

	row := httpapi.ConnectorSettingsRow{
		Name:          declared.Name,
		Type:          declared.Connector.Type,
		Summary:       registration.Descriptor().Doc().Summary,
		Settings:      make([]httpapi.ConnectorSettingValue, 0, len(options)),
		RestartNeeded: !sameSettings(usable, c.builtWith[declared.Name]),
	}

	for _, option := range options {
		value := httpapi.ConnectorSettingValue{
			Key: option.Key, Type: string(option.Type), Required: option.Required,
			Default: option.Default, Summary: option.Summary, Secret: option.Type == extension.OptionSecret,
		}

		switch held, inFile := fileBlock[option.Key]; {
		case inFile:
			value.Source, value.Value = settingFromFile, held
		default:
			if kept, isStored := usable[option.Key]; isStored {
				value.Source, value.Value = settingFromStored, kept
			}
		}

		if value.Secret && value.Value != nil {
			value.Value = json.RawMessage(`"` + secretKept + `"`)
		}

		row.Settings = append(row.Settings, value)
	}

	return row, nil
}

// declaredOptions is the options a driver declares, by key.
func declaredOptions(registration connectorapi.Registration) []extension.Option {
	return registration.Descriptor().Doc().Options
}

// connectorBlock is the connector's config block from the operator's file, by
// key. An empty block is an empty map.
func connectorBlock(declared config.NamedConnector) (map[string]json.RawMessage, error) {
	raw, err := declared.Connector.Settings()
	if err != nil {
		return nil, err
	}

	return blockOf(raw)
}

func blockOf(raw json.RawMessage) (map[string]json.RawMessage, error) {
	block := map[string]json.RawMessage{}
	if len(raw) == 0 {
		return block, nil
	}

	if err := json.Unmarshal(raw, &block); err != nil {
		return nil, fmt.Errorf("the config block is not an object: %w", err)
	}

	return block, nil
}

// usableStored is the stored settings that are added at start: keys the
// driver declares and the file does not set.
func usableStored(
	stored map[string]json.RawMessage, options []extension.Option, fileBlock map[string]json.RawMessage,
) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}

	for _, option := range options {
		value, ok := stored[option.Key]
		if !ok {
			continue
		}

		if _, inFile := fileBlock[option.Key]; inFile {
			continue
		}

		out[option.Key] = value
	}

	return out
}

// withStoredSettings adds the stored settings to a connector's settings from
// the file, where the file does not set the key. It answers the merged block
// and the stored keys it added.
func withStoredSettings(
	fileSettings json.RawMessage, stored map[string]json.RawMessage, options []extension.Option,
) (json.RawMessage, map[string]json.RawMessage, error) {
	if len(stored) == 0 {
		return fileSettings, nil, nil
	}

	block, err := blockOf(fileSettings)
	if err != nil {
		return nil, nil, err
	}

	used := usableStored(stored, options, block)
	if len(used) == 0 {
		return fileSettings, nil, nil
	}

	merged := maps.Clone(block)
	maps.Copy(merged, used)

	encoded, err := json.Marshal(merged)
	if err != nil {
		return nil, nil, fmt.Errorf("write the stored settings into the config block: %w", err)
	}

	return encoded, used, nil
}

// nextSettings checks a write and answers what is stored after it. A key is
// refused when the driver does not declare it or the file sets it, and a value
// when its JSON kind is not the option's. null and "" leave a key out, and the
// credential marker keeps the stored value.
func nextSettings(
	options []extension.Option,
	fileBlock, stored, sent map[string]json.RawMessage,
) (map[string]json.RawMessage, error) {
	byKey := make(map[string]extension.Option, len(options))
	for _, option := range options {
		byKey[option.Key] = option
	}

	next := map[string]json.RawMessage{}

	for key, value := range sent {
		at := "body.settings." + key

		option, known := byKey[key]
		if !known {
			return nil, httpfault.RequestInvalid(at, "a key the driver declares", "the driver declares no such key")
		}

		if _, inFile := fileBlock[key]; inFile {
			return nil, httpfault.RequestInvalid(at, "a key the configuration file does not set",
				"the configuration file sets it, and the file wins")
		}

		trimmed := bytes.TrimSpace(value)
		if len(trimmed) == 0 || string(trimmed) == "null" || string(trimmed) == `""` {
			continue
		}

		if option.Type == extension.OptionSecret && string(trimmed) == `"`+secretKept+`"` {
			kept, ok := stored[key]
			if !ok {
				return nil, httpfault.RequestInvalid(at, "the credential itself",
					"nothing is stored to keep")
			}

			next[key] = kept

			continue
		}

		if err := checkKind(option, trimmed); err != nil {
			return nil, httpfault.RequestInvalid(at, "a "+string(option.Type), err.Error())
		}

		next[key] = trimmed
	}

	return next, nil
}

// checkKind holds a value to its option's JSON kind. The driver checks the
// value itself when it is built.
func checkKind(option extension.Option, value json.RawMessage) error {
	var decoded any
	if err := json.Unmarshal(value, &decoded); err != nil {
		return fmt.Errorf("not JSON: %w", err)
	}

	if !kindFits(option.Type, decoded) {
		return fmt.Errorf("the value is not a %s", option.Type)
	}

	return nil
}

// kindFits reports whether a decoded JSON value has the kind an option type
// takes.
func kindFits(kind extension.OptionType, decoded any) bool {
	switch kind {
	case extension.OptionBool:
		_, ok := decoded.(bool)

		return ok
	case extension.OptionInt, extension.OptionNumber:
		_, ok := decoded.(float64)

		return ok
	case extension.OptionDuration:
		text, ok := decoded.(string)
		if !ok {
			return false
		}

		_, err := time.ParseDuration(text)

		return err == nil
	case extension.OptionList:
		_, ok := decoded.([]any)

		return ok
	case extension.OptionObject:
		_, ok := decoded.(map[string]any)

		return ok
	case extension.OptionString, extension.OptionURL, extension.OptionSecret:
		text, ok := decoded.(string)

		return ok && strings.TrimSpace(text) != ""
	}

	return false
}

// checkBuilds builds the driver with the file's block and the next stored
// settings, without connecting, so a setting the driver refuses is refused
// before it is stored (ADR-20261221-rzv rule 4).
func checkBuilds(
	registration connectorapi.Registration, declared config.NamedConnector,
	fileBlock, next map[string]json.RawMessage,
) error {
	merged := maps.Clone(fileBlock)
	maps.Copy(merged, next)

	encoded, err := json.Marshal(merged)
	if err != nil {
		return httpfault.Unexpected("write the settings to check").Wrap(err)
	}

	driver, err := registration.Build(connectorapi.Spec{
		Ref: connectorapi.Ref(declared.Name), Type: registration.Qualified(), Config: encoded,
	})
	if err != nil {
		return httpfault.RequestInvalid("body.settings", "settings the driver takes", err.Error())
	}

	if closer, ok := driver.(interface{ Close() error }); ok {
		_ = closer.Close()
	}

	return nil
}

// sameSettings reports whether two stored blocks hold the same values.
func sameSettings(a, b map[string]json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}

	for key, value := range a {
		other, ok := b[key]
		if !ok || !bytes.Equal(compactJSON(value), compactJSON(other)) {
			return false
		}
	}

	return true
}

func compactJSON(raw json.RawMessage) []byte {
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		return raw
	}

	return out.Bytes()
}

// hostSettings adds what the host decides to a connector's settings: the
// admission choice and the listener address.
func hostSettings(
	ctx context.Context, logger *slog.Logger, key string,
	registration connectorapi.Registration, admissionChoice, deviceAddr string,
) func(json.RawMessage) (json.RawMessage, error) {
	return func(settings json.RawMessage) (json.RawMessage, error) {
		withChoice, err := withAdmission(ctx, logger, key,
			registration.Dialect().Admission, settings, admissionChoice)
		if err != nil {
			return nil, err
		}

		return withListenerAddr(ctx, logger, key, withChoice, deviceAddr)
	}
}

// buildDriver builds one connector's driver from its config block with the
// settings stored in the web app added where the file sets nothing
// (ADR-20261221-rzv). A driver that refuses the stored settings is built from
// the file alone, so a stored setting never stops the start. prepare adds what
// the host decides, such as the admission choice. It answers the driver and
// the stored settings it was built with.
func buildDriver(
	ctx context.Context,
	logger *slog.Logger,
	registration connectorapi.Registration,
	declared config.NamedConnector,
	stored map[string]json.RawMessage,
	prepare func(json.RawMessage) (json.RawMessage, error),
) (connectorapi.Driver, map[string]json.RawMessage, error) {
	key := "core.connectors." + declared.Name
	instance := connectorapi.Ref(declared.Name)

	fileSettings, err := declared.Connector.Settings()
	if err != nil {
		return nil, nil, fmt.Errorf("%s.config: %w", key, err)
	}

	withStored, used, err := withStoredSettings(fileSettings, stored, declaredOptions(registration))
	if err != nil {
		return nil, nil, fmt.Errorf("%s.config: %w", key, err)
	}

	build := func(settings json.RawMessage) (connectorapi.Driver, error) {
		prepared, prepareErr := prepare(settings)
		if prepareErr != nil {
			return nil, prepareErr
		}

		driver, buildErr := registration.Build(connectorapi.Spec{
			Ref: instance, Type: registration.Qualified(), Config: prepared,
			Logger: logger.With("connector", instance.String()),
		})
		if buildErr != nil {
			return nil, fmt.Errorf("%s: %w", key, buildErr)
		}

		return driver, nil
	}

	driver, err := build(withStored)
	if err == nil || len(used) == 0 {
		return driver, used, err
	}

	logger.WarnContext(ctx, "the driver refused the settings stored in the web app, so it runs without them",
		"connector", instance.String(), "error", err.Error())

	driver, err = build(fileSettings)

	return driver, nil, err
}

// storedConnectorSettings is the connector settings a person stored in the web
// app, which are added where the file sets nothing. A store that cannot be
// read leaves the file's settings alone, and the log says so.
func storedConnectorSettings(
	ctx context.Context, store interface {
		ConnectorSettings() (map[string]map[string]json.RawMessage, error)
	}, logger *slog.Logger,
) map[string]map[string]json.RawMessage {
	stored, err := store.ConnectorSettings()
	if err != nil {
		logger.WarnContext(ctx, "the connector settings stored in the web app could not be read",
			"error", err.Error())

		return nil
	}

	return stored
}
