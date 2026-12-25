<!--
  Everything technical about the selected server, closed until a person asks
  for it (ADR-20261222-ayn rules 21 and 22).
-->
<script lang="ts">
  import type { LinkInstance } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Button,
    Collapsible,
    CollapsibleContent,
    CollapsibleTrigger,
    CopyButton,
    KeyValueList,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import type { FractalInterfaces } from '../../stores/fractal-network.svelte';
  import Fingerprint from '../fingerprint.svelte';
  import {
    diagnosticRows,
    diagnosticsJson,
    faultCodeHref,
    fingerprintsOf,
  } from './diagnostics';
  import type { NetworkServer } from './network';
  import ServerInterfaces from './server-interfaces.svelte';
  import { nameOf } from './words';

  const {
    server,
    link,
    interfaces,
    documentation,
    mayOperate,
  }: {
    server: NetworkServer;
    link: LinkInstance;
    interfaces: FractalInterfaces;
    /** Where the documentation of this server is, with a slash at the end. */
    documentation: string | undefined;
    mayOperate: boolean;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.diagnostics';

  let open = $state(false);
  const rows = $derived(diagnosticRows(server, link));
  const fingerprints = $derived(fingerprintsOf(server, link));
  const code = $derived(
    rows.some(({ id }) => id === 'above.fault')
      ? link.uplink?.fault_code
      : undefined,
  );
  // A server that waits or was removed has reported nothing here.
  const reports = $derived(
    mayOperate &&
      server.place !== '' &&
      server.state !== 'waiting' &&
      server.state !== 'removed',
  );
</script>

<Collapsible bind:open>
  <CollapsibleTrigger variant="row">{t(KEY)}</CollapsibleTrigger>
  <CollapsibleContent>
    {#if open}
      <div class="flex flex-col gap-4 pt-3">
        <KeyValueList {rows} />
        {#each fingerprints as { id, ...shown } (id)}
          <Fingerprint {...shown} />
        {/each}
        {#if code !== undefined && documentation !== undefined}
          <div>
            <Button variant="link">
              {#snippet child({ props }: { props: Record<string, unknown> })}
                <a
                  {...props}
                  href={faultCodeHref(documentation, code)}
                  target="_blank"
                  rel="noreferrer"
                >
                  {t(`${KEY}.explain`, { code })}
                </a>
              {/snippet}
            </Button>
          </div>
        {/if}
        <div class="flex items-center gap-2 text-sm">
          <CopyButton
            value={() =>
              diagnosticsJson(
                server,
                link,
                interfaces.place === server.place ? interfaces.items : [],
              )}
            label={t(`${KEY}.copy`)}
          />
          <span aria-hidden="true">{t(`${KEY}.copy`)}</span>
        </div>
        {#if reports}
          <!-- It reads when it mounts, and this server gets another place when
               it joins another server. -->
          {#key server.place}
            <ServerInterfaces
              {interfaces}
              place={server.place}
              name={nameOf(server)}
            />
          {/key}
        {/if}
      </div>
    {/if}
  </CollapsibleContent>
</Collapsible>
