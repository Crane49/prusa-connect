<!--
  The settings each printer connection's driver declares, such as the
  Formlabs website login. A setting config.yaml sets is shown and not
  editable, because the file wins. A stored change takes effect at the next
  restart, so a connection whose stored settings are not in use yet says so
  and points at the restart on the Overview tab. ADR-20261221-rzv.
-->
<script lang="ts">
  import { describeFault, t } from '../../i18n';
  import { FaultAlert, RowList, Skeleton } from '../../primitives';
  import ModuleSettingsForm from '../extension-detail/module-settings-form.svelte';
  import type { ResourceOption } from '../extension-detail/module-settings';
  import type { ConnectorSettingsRow, ConnectorSettingValue } from '../../data';
  import type { ConnectorSettingsSectionProps } from './types';

  let { source }: ConnectorSettingsSectionProps = $props();

  const loadFault = $derived(
    source.loadError === undefined
      ? undefined
      : describeFault(source.loadError),
  );

  const fromFile = (row: ConnectorSettingsRow): ConnectorSettingValue[] =>
    (row.settings ?? []).filter((setting) => setting.source === 'file');

  // The form edits what the file does not set, in the order the driver
  // declares it.
  const editable = (row: ConnectorSettingsRow): ResourceOption[] =>
    (row.settings ?? [])
      .filter((setting) => setting.source !== 'file')
      .map((setting) => ({
        key: setting.key,
        type: setting.type,
        required: setting.required,
        summary: setting.summary,
        secret: setting.secret,
        ...(setting.default === undefined ? {} : { default: setting.default }),
      }));

  // What the server holds for the form: the stored values, a credential as
  // the marker, which the form keeps unless the person types a new one.
  const storedOf = (row: ConnectorSettingsRow): Record<string, unknown> =>
    Object.fromEntries(
      (row.settings ?? [])
        .filter((setting) => setting.source === 'stored')
        .map((setting) => [setting.key, setting.value]),
    );

  // A long value with no space, no @ and no address in it reads as an id,
  // such as an API client id: the page shows its start, so a screenshot of
  // the settings does not carry it whole. The server still answers it in
  // full to a person who may read it, because it is not a credential.
  const ID_LIKE = /^[^\s@/:]{16,}$/;
  const ID_SHOWN = 4;

  const shown = (setting: ConnectorSettingValue): string => {
    if (setting.secret) return t('connectorSettings.secretSet');
    if (typeof setting.value !== 'string') return JSON.stringify(setting.value);

    return ID_LIKE.test(setting.value)
      ? `${setting.value.slice(0, ID_SHOWN)}…`
      : setting.value;
  };
</script>

<div
  class="flex flex-col gap-section-gap p-panel-padding-mobile @lg/pane:p-panel-padding"
  data-part="connector-settings"
>
  <p class="max-w-3xl text-caption text-muted-foreground">
    {t('connectorSettings.note')}
  </p>

  {#if !source.loaded && loadFault === undefined}
    <div aria-busy="true" aria-label={t('connectorSettings.loading')}>
      <Skeleton class="h-24 w-full" />
    </div>
  {:else if source.loaded}
    {#if source.rows.length === 0}
      <p class="text-caption text-muted-foreground" data-part="no-connectors">
        {t('connectorSettings.none')}
      </p>
    {/if}

    {#each source.rows as row (row.name)}
      <section
        class="flex flex-col gap-3"
        data-part="connector"
        data-connector={row.name}
        aria-labelledby="connector-{row.name}"
      >
        <header class="flex flex-col gap-0.5">
          <h3 id="connector-{row.name}" class="text-base font-semibold">
            {t('connectorSettings.title', { name: row.name, type: row.type })}
          </h3>
          {#if row.summary !== ''}
            <p class="text-caption text-muted-foreground">{row.summary}</p>
          {/if}
        </header>

        {#if row.restart_needed}
          <p
            class="rounded-md border border-border px-4 py-3 text-sm"
            data-part="restart-needed"
            role="status"
          >
            {t('connectorSettings.restartNeeded')}
          </p>
        {/if}

        {#if fromFile(row).length > 0}
          <div class="flex flex-col gap-1">
            <p class="text-caption text-muted-foreground">
              {t('connectorSettings.fromFile')}
            </p>
            <RowList>
              <ul>
                {#each fromFile(row) as setting (setting.key)}
                  <li
                    class="flex flex-wrap items-baseline gap-x-3 gap-y-1 border-b border-border px-4 py-2 text-sm last:border-b-0"
                    data-part="file-setting"
                    data-key={setting.key}
                  >
                    <span class="font-mono">{setting.key}</span>
                    <span
                      class="min-w-0 flex-1 font-mono break-all text-muted-foreground"
                    >
                      {shown(setting)}
                    </span>
                  </li>
                {/each}
              </ul>
            </RowList>
          </div>
        {/if}

        {#if editable(row).length > 0}
          <ModuleSettingsForm
            options={editable(row)}
            config={storedOf(row)}
            saving={source.saving === row.name}
            fault={source.faultFor === row.name ? source.fault : undefined}
            conflict={source.faultFor === row.name && source.conflict}
            onsave={(config: Record<string, unknown>) =>
              source.save(row.name, config)}
            onreload={() => {
              void source.load();
            }}
          />
        {/if}
      </section>
    {/each}
  {/if}

  <FaultAlert fault={loadFault} />
</div>
