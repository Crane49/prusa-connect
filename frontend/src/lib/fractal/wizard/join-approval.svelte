<!--
  The request on its way: this server connects, then waits until a person
  approves it on the server above, or says why it does not work. The state
  comes from the link, which the page reads again by itself.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Collapsible,
    CollapsibleContent,
    CollapsibleTrigger,
    FaultAlert,
    Spinner,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import Fingerprint from '../fingerprint.svelte';
  import { linkFaultOf } from '../network/uplink-fault';
  import type { JoinFlow } from './join-flow.svelte';
  import { ownNameOf } from './names';

  const { flow, helpAfterMs }: { flow: JoinFlow; helpAfterMs: number } =
    $props();

  const t = translateFor(APP_NAMESPACE);
  const NETWORK = 'app.fractal.network';
  const KEY = `${NETWORK}.wizard.join`;

  const HELP = ['page', 'address', 'ports'] as const;

  const server = $derived(ownNameOf(flow.link));
  const page = $derived(t('app.nav.fractal'));
  const waiting = $derived(flow.outcome === 'waiting_for_approval');
  const failed = $derived(
    flow.outcome === 'refused' || flow.outcome === 'unreachable'
      ? flow.outcome
      : undefined,
  );
  const uplinkFault = $derived(linkFaultOf(flow.link));
  // A refusal the page does not know leaves the link connecting, so the reason
  // is told before the link gives up.
  const hindrance = $derived(
    failed === undefined && !waiting && uplinkFault !== 'joining'
      ? uplinkFault
      : undefined,
  );
  const reason = $derived(flow.link?.procedure?.reason);

  let helpOpen = $state(false);
  // The timer is the outside world, so it lives in an effect with its cleanup.
  $effect(() => {
    if (failed !== undefined) return;
    const timer = setTimeout(() => {
      helpOpen = true;
    }, helpAfterMs);

    return () => {
      clearTimeout(timer);
    };
  });
</script>

<div class="flex flex-col gap-4" aria-live="polite">
  {#if failed !== undefined}
    <FaultAlert
      folded
      fault={{
        code: undefined,
        title: t(`${KEY}.${failed}.title`, { address: flow.address }),
        action: t(
          `${NETWORK}.fault.${uplinkFault ?? (failed === 'refused' ? 'denied' : 'unreachable')}`,
          { address: flow.address },
        ),
        detail: reason,
      }}
    />
  {:else}
    <div
      class="flex items-start gap-3 rounded-md border border-dashed border-border p-4"
      data-part="listening"
    >
      <Spinner size="md" tone="primary" class="mt-0.5" />
      <div class="flex min-w-0 flex-col gap-1">
        <p class="font-medium wrap-anywhere">
          {waiting
            ? t(`${KEY}.waiting`, { server })
            : t(`${KEY}.joining`, { address: flow.address })}
        </p>
        {#if hindrance !== undefined}
          <p class="text-sm">{t(`${NETWORK}.fault.${hindrance}`)}</p>
          {#if reason !== undefined}
            <p class="text-sm wrap-anywhere text-muted-foreground">{reason}</p>
          {/if}
        {/if}
        <p class="text-sm text-muted-foreground">
          {t(`${KEY}.mayLeave`, { page })}
        </p>
      </div>
    </div>
  {/if}
  {#if waiting && flow.link?.public_key !== undefined}
    <p class="text-sm">{t(`${KEY}.compared`, { address: flow.address })}</p>
    <Fingerprint {server} value={flow.link.public_key} />
  {/if}
</div>

{#if failed === undefined}
  <Collapsible bind:open={helpOpen} data-part="waiting-help">
    <CollapsibleTrigger variant="inline"
      >{t(`${KEY}.help.title`)}</CollapsibleTrigger
    >
    <CollapsibleContent>
      <ul class="flex list-inside list-disc flex-col gap-2 pt-3 text-sm">
        {#each HELP as item (item)}
          <li>
            {t(`${KEY}.help.${item}`, { address: flow.address, server, page })}
          </li>
        {/each}
      </ul>
    </CollapsibleContent>
  </Collapsible>
{/if}
