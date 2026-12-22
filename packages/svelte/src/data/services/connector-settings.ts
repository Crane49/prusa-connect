// The requests about the settings of each printer connection. A service names
// the SDK operation and its parameters and keeps no state (svelte-data.md).
// See ADR-20261221-rzv.
import type { PrusaConnect } from '@prusa/connect';

/** What the connector settings store needs of the SDK, and no more. */
export type ConnectorSettingsClient = Pick<
  PrusaConnect,
  'listConnectorSettings' | 'putConnectorSettings'
>;

/** Every connector with its settings, as `list-connector-settings` answers them. */
export type ConnectorSettingsPage = Awaited<
  ReturnType<PrusaConnect['listConnectorSettings']>
>;

/** One declared connector and each setting its driver declares. */
export type ConnectorSettingsRow = NonNullable<
  ConnectorSettingsPage['items']
>[number];

/** One setting, with where its value comes from: file or stored. */
export type ConnectorSettingValue = NonNullable<
  ConnectorSettingsRow['settings']
>[number];

/** Every connector and its settings. */
export const readConnectorSettings = (
  client: ConnectorSettingsClient,
): Promise<ConnectorSettingsPage> => client.listConnectorSettings();

/**
 * Replaces the settings stored for one connector, fenced on the version last
 * read. The answer is every connector as the next read would give it.
 */
export const writeConnectorSettings = (
  client: ConnectorSettingsClient,
  name: string,
  settings: Record<string, unknown>,
  version: string,
): Promise<ConnectorSettingsPage> =>
  client.putConnectorSettings({
    path: { name },
    header: { 'If-Match': `"${version}"` },
    body: { settings },
  });
