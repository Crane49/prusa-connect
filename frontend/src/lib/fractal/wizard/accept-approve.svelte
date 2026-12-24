<!--
  The servers that ask, as they arrive. The link is read again after each
  event about it, so nothing here asks the server on a timer.
-->
<script lang="ts">
  import CircleCheckIcon from '@lucide/svelte/icons/circle-check';
  import type { Link } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Button, Spinner } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import { PATHS } from '../../routes';
  import { restoreFocus } from '../focus';
  import type { AcceptFlow } from './accept-flow.svelte';
  import RequestCard from './request-card.svelte';

  const {
    flow,
    link,
    heading,
  }: {
    flow: AcceptFlow;
    link: Link;
    /** The heading of the step. */
    heading: HTMLElement | undefined;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.accept.approve';

  // Nobody approves here while every new server is let in.
  const open = $derived(flow.asksFirst === false);
  const waitingFor = $derived(flow.hasServers ? 'waitingMore' : 'waiting');
</script>

<div class="flex flex-col gap-4" aria-live="polite" data-part="requests">
  {#each flow.arrived as server (server.id)}
    <div
      class="flex items-start gap-3 rounded-md border border-border bg-success-surface p-4"
      data-part="approved"
    >
      <CircleCheckIcon
        aria-hidden="true"
        class="size-6 shrink-0 text-success-text"
      />
      <div class="flex min-w-0 flex-col gap-1">
        <p class="font-medium wrap-anywhere">
          {t(`${KEY}.${server.alive ? 'connected' : 'approved'}`, {
            server: server.id,
          })}
        </p>
        {#if !server.alive}
          <p class="text-sm text-muted-foreground">
            {t(`${KEY}.approved.note`)}
          </p>
        {/if}
      </div>
    </div>
  {/each}

  {#each flow.waiting as server (server.id)}
    <RequestCard
      {link}
      {server}
      onreject={() => {
        flow.stay();
      }}
      ondecided={() => void restoreFocus(() => heading)}
    />
  {/each}

  {#if flow.waiting.length === 0}
    <div
      class="flex items-start gap-3 rounded-md border border-dashed border-border p-4"
      data-part="listening"
    >
      <Spinner size="md" tone="primary" class="mt-0.5" />
      <div class="flex flex-col gap-1">
        <p class="font-medium">
          {t(`${KEY}.${open ? 'waiting.open' : waitingFor}`)}
        </p>
        <p class="text-sm text-muted-foreground">
          {t(`${KEY}.waiting.note${open ? '.open' : ''}`)}
        </p>
      </div>
    </div>
  {/if}
</div>

<div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
  <span class="text-muted-foreground">{t(`${KEY}.storage`)}</span>
  <Button variant="link">
    {#snippet child({ props })}
      <a {...props} href={PATHS.storage}>{t(`${KEY}.storage.open`)}</a>
    {/snippet}
  </Button>
</div>
