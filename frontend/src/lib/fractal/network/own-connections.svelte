<!--
  The two directions this server connects in, in its own panel
  (ADR-20261222-ayn rule 20): under a server above, and for the servers below.
  An action the wizard did not hand in has no button.
-->
<script lang="ts">
  import type { LinkInstance } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Button,
    KeyValueList,
    type KeyValueRow,
  } from '@prusa/connect-ui/primitives';
  import type { Snippet } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import { handedOutOf } from '../fingerprint';
  import Fingerprint from '../fingerprint.svelte';
  import { aboveNameOf } from '../wizard/names';
  import { portRowsOf } from '../wizard/ports';
  import type { NetworkActions } from './actions';
  import { aboveOf, type Network } from './network';
  import { authorityNameOf, nameOf } from './words';

  const {
    network,
    reading,
    actions = {},
    children,
  }: {
    network: Network;
    reading: LinkInstance;
    actions?: NetworkActions | undefined;
    /** What stands between the connections and the way out of the network. */
    children?: Snippet;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  const above = $derived(aboveOf(network, network.self));
  // A link that does not run reports no server above. Its step still says that
  // this server is set up under one.
  const joined = $derived(
    above !== undefined ||
      (reading.procedure?.step ?? 'not_configured') !== 'not_configured',
  );

  // Nothing is connected yet, so the only acts are those on the request.
  const asking = $derived(above?.state === 'waiting');

  const fingerprint = $derived(handedOutOf(reading.procedure));
  const address = $derived(reading.procedure?.address ?? '');
  const onaccept = $derived(
    reading.accepting ? actions.onChangeSettings : actions.onAccept,
  );
  const given = $derived<KeyValueRow[]>([
    ...(address === ''
      ? []
      : [
          {
            id: 'address',
            label: t(`${KEY}.accept.address.label`),
            value: address,
            mono: true,
            wrap: true,
            copyable: true,
          },
        ]),
    ...portRowsOf(reading.procedure?.ports ?? []),
  ]);
</script>

<section class="flex flex-col gap-3" data-part="above">
  <h3 class="text-sm font-medium">{t(`${KEY}.above.heading`)}</h3>
  <p class="text-sm wrap-anywhere text-muted-foreground">
    {above === undefined ? t(`${KEY}.above.none`) : nameOf(above)}
  </p>
  {#if actions.onJoin !== undefined || (joined && actions.onChangeAccess !== undefined)}
    <div class="flex flex-wrap gap-2">
      {#if joined && !asking && actions.onChangeAccess}
        <Button variant="secondary" size="sm" onclick={actions.onChangeAccess}>
          {t(`${KEY}.changeAccess.label`, { above: aboveNameOf(reading) })}
        </Button>
      {/if}
      {#if actions.onJoin}
        <Button variant="secondary" size="sm" onclick={actions.onJoin}>
          {t(asking ? `${KEY}.above.request.show` : `${KEY}.wizard.join.title`)}
        </Button>
      {/if}
      {#if asking && actions.onDisconnect}
        <Button variant="secondary" size="sm" onclick={actions.onDisconnect}>
          {t(`${KEY}.wizard.join.cancel`)}
        </Button>
      {/if}
    </div>
  {/if}
</section>

{#if !reading.accepting || given.length > 0 || onaccept}
  <section class="flex flex-col gap-3" data-part="accept">
    <h3 class="text-sm font-medium">{t(`${KEY}.accept.heading`)}</h3>
    {#if !reading.accepting}
      <p class="text-sm text-muted-foreground">{t(`${KEY}.accept.none`)}</p>
    {:else}
      {#if given.length > 0}
        <KeyValueList rows={given} />
      {/if}
      {#if fingerprint !== undefined}
        <Fingerprint server={authorityNameOf(reading)} value={fingerprint} />
      {/if}
    {/if}
    {#if onaccept}
      <div>
        <Button variant="secondary" size="sm" onclick={onaccept}>
          {t(
            reading.accepting
              ? `${KEY}.accept.change`
              : `${KEY}.wizard.accept.title`,
          )}
        </Button>
      </div>
    {/if}
  </section>
{/if}

{@render children?.()}

{#if joined && !asking && actions.onDisconnect}
  <div class="border-t border-border pt-4" data-part="disconnect">
    <Button variant="destructive" onclick={actions.onDisconnect}>
      {t(`${KEY}.disconnect`)}
    </Button>
  </div>
{/if}
