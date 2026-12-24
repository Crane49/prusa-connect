<!--
  The printers under one server as counts by what they do (ADR-20261222-ayn
  rule 16). A lost server has no such state to show. A count this server cannot know is said in words, never as a zero.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Badge } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import type { PrinterSummary } from './printers';

  const { summary }: { summary: PrinterSummary } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.printers';

  const states = $derived(summary.states);
  const away = $derived(summary.unread > 0 || (states?.notReporting ?? 0) > 0);
</script>

{#if summary.total === undefined}
  <p class="network-chips text-xs text-muted-foreground">
    {t(`${KEY}.notKnown`)}
  </p>
{:else if summary.total === 0 || (summary.lost && !away)}
  <p class="network-chips text-xs text-muted-foreground">
    {t(KEY, { count: summary.total })}
  </p>
{:else}
  {#if states !== undefined && states.read > 0 && !summary.lost}
    <div class="network-chips">
      <Badge
        size="sm"
        variant={states.printing > 0 ? 'stateActive' : 'secondary'}
        mono
      >
        {t(`${KEY}.printing`, { count: states.printing })}
      </Badge>
      <Badge
        size="sm"
        variant={states.ready > 0 ? 'stateReady' : 'secondary'}
        mono
      >
        {t(`${KEY}.ready`, { count: states.ready })}
      </Badge>
    </div>
  {/if}
  {#if away}
    <div class="network-chips">
      {#if states !== undefined && states.notReporting > 0}
        <Badge size="sm" variant="stateOffline">
          {t(`${KEY}.notReporting`, { count: states.notReporting })}
        </Badge>
      {/if}
      {#if summary.unread > 0}
        <span class="text-xs text-muted-foreground">
          {t(`${KEY}.unread`, { count: summary.unread })}
        </span>
      {/if}
    </div>
  {/if}
{/if}

<style>
  /* The map counts on this height (`CARD_PARTS.chips`). */
  .network-chips {
    display: flex;
    flex-shrink: 0;
    align-items: center;
    gap: 4px;
    block-size: 26px;
    white-space: nowrap;
  }
</style>
