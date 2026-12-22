<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import type { ConnectorSettingsRow } from '../../data';
  import ConnectorSettingsSection from './connector-settings-section.svelte';
  import type { ConnectorSettingsSource } from './types';

  const { Story } = defineMeta({
    title: 'Parts/Screen components/Settings Server/Connections',
    component: ConnectorSettingsSection,
  });

  const formlabs = (restartNeeded: boolean): ConnectorSettingsRow => ({
    name: 'formlabs',
    type: 'formlabs',
    summary:
      'A Formlabs resin printer, read through PreFormServer and, optionally, the Formlabs Dashboard.',
    restart_needed: restartNeeded,
    settings: [
      {
        key: 'dashboard_client_id',
        type: 'string',
        required: false,
        summary: 'The client id of a Formlabs Dashboard API client.',
        secret: false,
        source: 'file',
        value: 'GoWjExampleClientId0123456789abcd',
      },
      {
        key: 'website_api',
        type: 'bool',
        required: false,
        default: 'false',
        summary:
          "Pre-release: also read the running print from the Formlabs website's undocumented API.",
        secret: false,
        source: 'stored',
        value: true,
      },
      {
        key: 'website_email',
        type: 'string',
        required: false,
        summary: 'The email of the Formlabs website login.',
        secret: false,
        source: 'stored',
        value: 'operator@example.com',
      },
      {
        key: 'website_password',
        type: 'secret',
        required: false,
        summary: 'The password of that login.',
        secret: true,
        source: 'stored',
        value: 'xxxxx',
      },
    ],
  });

  const sourceOf = (
    over: Partial<ConnectorSettingsSource> = {},
  ): ConnectorSettingsSource => ({
    rows: [formlabs(false)],
    loaded: true,
    loadError: undefined,
    saving: undefined,
    faultFor: undefined,
    fault: undefined,
    conflict: false,
    save: () => Promise.resolve(true),
    load: () => Promise.resolve(),
    ...over,
  });
</script>

<Story name="Formlabs Login Stored" asChild>
  <ConnectorSettingsSection source={sourceOf()} />
</Story>

<Story name="Waiting For A Restart" asChild>
  <ConnectorSettingsSection source={sourceOf({ rows: [formlabs(true)] })} />
</Story>

<Story name="Loading" asChild>
  <ConnectorSettingsSection source={sourceOf({ rows: [], loaded: false })} />
</Story>

<Story name="No Connection Declared" asChild>
  <ConnectorSettingsSection source={sourceOf({ rows: [] })} />
</Story>
