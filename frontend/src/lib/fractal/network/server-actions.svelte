<!--
  What a person can do with a server below (ADR-20261222-ayn rule 19). This
  server decides only about the servers directly below it, so for one further
  below the panel names the server that can.
-->
<script lang="ts">
  import type { Link } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Button,
    ConfirmDialog,
    FaultAlert,
  } from '@prusa/connect-ui/primitives';
  import { onDestroy } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import { restoreFocus } from '../focus';
  import { setupFaultTextOf } from '../wizard/setup-fault';
  import JoinDecision from './join-decision.svelte';
  import { aboveOf, type Network, type NetworkServer } from './network';
  import { nameOf } from './words';

  const {
    network,
    server,
    link,
    ondecided,
  }: {
    network: Network;
    server: NetworkServer;
    link: Link;
    /** Called once this server took a decision about it. */
    ondecided?: (() => void) | undefined;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  const name = $derived(nameOf(server));
  const deciding = $derived(link.deciding(server.name));
  const refused = $derived(link.refusalOf(server.name));
  const refusal = $derived(
    refused === undefined ? undefined : setupFaultTextOf(refused),
  );

  let removal = $state<HTMLElement>();
  const remove = async (): Promise<void> => {
    if (await link.revoke(server.name)) {
      ondecided?.();

      return;
    }
    await restoreFocus(() => removal?.querySelector('button'));
  };

  // A person who comes back to this server has read the refusal before.
  onDestroy(() => {
    link.dismissRefusal(server.name);
  });

  const note = $derived.by(() => {
    if (server.relation === 'deeper') {
      const above = aboveOf(network, server);

      return t(`${KEY}.deeper.note`, {
        name: above === undefined ? '' : nameOf(above),
      });
    }
    if (server.state === 'removed') return t(`${KEY}.removed.note`);

    return server.state === 'waiting' && !link.access.operate
      ? t(`${KEY}.waiting.note`)
      : undefined;
  });
  const mayDecide = $derived(
    server.relation === 'direct' &&
      link.access.operate &&
      server.state !== 'removed',
  );
</script>

{#if note !== undefined}
  <p class="text-sm text-muted-foreground" data-part="note">{note}</p>
{/if}

{#if mayDecide && server.state === 'waiting'}
  <JoinDecision {server} {link} {ondecided} />
{:else if mayDecide}
  <div
    bind:this={removal}
    class="border-t border-border pt-4"
    data-part="actions"
  >
    <ConfirmDialog
      title={t(`${KEY}.remove.title`, { name })}
      description={t(`${KEY}.remove.note`)}
      confirmLabel={t(`${KEY}.remove`)}
      onConfirm={() => void remove()}
    >
      {#snippet trigger({ props })}
        <Button
          {...props}
          variant="destructive"
          pending={deciding === 'revoke'}
          disabled={deciding !== undefined}
        >
          {t(`${KEY}.remove`)}
        </Button>
      {/snippet}
    </ConfirmDialog>
  </div>
{/if}

<FaultAlert fault={refusal} />
