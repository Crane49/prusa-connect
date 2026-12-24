<!--
  One server on the map (ADR-20261222-ayn rules 13 and 16). `map-layout.ts`
  gives the card its place and its height, so every part here has the height
  that `CARD_PARTS` counts with.
-->
<script lang="ts">
  import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
  import ChevronUpIcon from '@lucide/svelte/icons/chevron-up';
  import ServerIcon from '@lucide/svelte/icons/server';
  import { formatNumber, translateFor } from '@prusa/connect-ui/i18n';
  import { Button } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import { CARD_PARTS, cardLineOf, type MapNode } from './map-layout';
  import PrinterChips from './printer-chips.svelte';
  import { type PrintersByServer, printerSummaryOf } from './printers';
  import { nameOf, problemsText, sinceText } from './words';

  const {
    node,
    printers,
    now,
    selected,
    tabbable,
    onactivate,
    ontoggle,
    onkeydown,
  }: {
    node: MapNode;
    printers: PrintersByServer | undefined;
    /** The time the last contact is counted from. */
    now: number;
    selected: boolean;
    /** Whether the Tab key stops here. One card of the map takes it. */
    tabbable: boolean;
    onactivate: () => void;
    ontoggle: () => void;
    onkeydown: (event: KeyboardEvent) => void;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  const server = $derived(node.kind === 'group' ? undefined : node.server);
  const name = $derived(
    node.kind === 'group'
      ? t(`${KEY}.servers`, { count: node.servers })
      : nameOf(node.server),
  );
  const summary = $derived(
    node.kind === 'server'
      ? printerSummaryOf(node.server, printers)
      : undefined,
  );

  const stateText = $derived.by(() => {
    if (node.kind === 'group') return t(`${KEY}.state.${node.state}`);
    const { state, lastContact, relation } = node.server;
    if (relation === 'self') return t(`${KEY}.relation.self`);
    const text = t(`${KEY}.state.${state ?? 'unknown'}`);

    return state === 'lost' && lastContact !== undefined
      ? `${text} · ${sinceText(lastContact, now)}`
      : text;
  });
  const line = $derived.by(() => {
    if (node.kind === 'group') return stateText;
    if (node.kind === 'anchor') {
      return node.further.length === 0
        ? t(`${KEY}.relation.above`)
        : t(`${KEY}.map.further`, { names: node.further.join(' › ') });
    }
    if (cardLineOf(node.server) === undefined) return '';
    const below = problemsText(node.server.counts);
    if (cardLineOf(node.server) === 'below') return below;

    // While the branch is open, the lines below say the same.
    return node.server.relation === 'self' && below !== '' && !node.open
      ? `${stateText} · ${below}`
      : stateText;
  });
  const alarming = $derived(
    node.kind === 'server' &&
      (node.server.state === 'lost' ||
        (node.server.counts.lost > 0 && line !== stateText)),
  );
  const undecided = $derived(
    server?.state === 'waiting' || server?.state === 'removed',
  );

  const dashed = $derived(undecided || node.kind !== 'server');
  const edge = $derived.by(() => {
    if (server?.state === 'lost') return 'border-destructive';

    return dashed ? 'border-muted-foreground' : 'border-border';
  });

  const STATES = ['printing', 'ready', 'notReporting'] as const;
  const printersText = $derived.by(() => {
    if (summary === undefined || undecided) return [];
    const { total, states, lost, unread } = summary;
    if (total === undefined) return [t(`${KEY}.printers.notKnown`)];

    return [
      t(`${KEY}.printers`, { count: total }),
      ...(states === undefined
        ? []
        : STATES.filter((state) => state === 'notReporting' || !lost)
            .filter((state) => states[state] > 0)
            .map((state) =>
              t(`${KEY}.printers.${state}`, { count: states[state] }),
            )),
      ...(unread > 0 ? [t(`${KEY}.printers.unread`, { count: unread })] : []),
    ];
  });
  const label = $derived(
    [
      name,
      stateText,
      ...(line === stateText || line === '' ? [] : [line]),
      ...printersText,
      ...(node.kind === 'group' ? [t(`${KEY}.map.group`)] : []),
    ].join(', '),
  );

  // The head of the page counts no removed server either.
  const below = $derived.by(() => {
    if (node.kind !== 'server') return '';
    const { children } = node.server;
    const kept = children.filter(({ state }) => state !== 'removed').length;

    return kept === 0
      ? t(`${KEY}.map.removed`, { count: children.length })
      : t(`${KEY}.servers`, { count: kept });
  });

  const press = (event: KeyboardEvent): void => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      onactivate();
    } else {
      onkeydown(event);
    }
  };
</script>

<div
  class={[
    'network-card rounded-card absolute flex flex-col border bg-card text-card-foreground shadow-sm',
    dashed && 'border-dashed',
    selected ? 'border-primary ring-1 ring-primary' : edge,
  ]}
  style:--x={node.x}
  style:--y={node.y}
  style:--card-width={node.width}
  style:--card-height={node.height}
  style:--padding={CARD_PARTS.padding}
  style:--footer={CARD_PARTS.footer}
  data-card={node.key}
>
  <div
    role="button"
    tabindex={tabbable ? 0 : -1}
    aria-label={label}
    aria-current={selected ? 'true' : undefined}
    data-node={node.key}
    class="network-card-body rounded-card flex min-h-0 flex-1 cursor-pointer flex-col outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
    onclick={onactivate}
    onkeydown={press}
  >
    <span class="network-card-name flex items-center gap-2 text-sm font-medium">
      <ServerIcon
        aria-hidden="true"
        class={[
          'size-4 shrink-0',
          selected ? 'text-primary' : 'text-muted-foreground',
        ]}
      />
      <span class="min-w-0 truncate" title={name}>{name}</span>
      {#if summary?.total !== undefined && !undecided}
        <span class="ms-auto text-base tabular-nums">
          {formatNumber(summary.total)}
        </span>
      {/if}
    </span>
    {#if line !== ''}
      <span
        class={[
          'network-card-line truncate text-xs',
          alarming ? 'text-destructive-text' : 'text-muted-foreground',
        ]}
        title={line}
      >
        {line}
      </span>
    {/if}
    {#if summary !== undefined && !undecided}
      <PrinterChips {summary} />
    {/if}
    {#if node.kind === 'group'}
      <span
        class="mt-auto border-t border-border pt-1 text-center text-xs text-link"
      >
        {t(`${KEY}.map.group`)}
      </span>
    {/if}
  </div>
  {#if node.kind === 'server' && node.shape.footer}
    <div
      class="network-card-footer flex items-center justify-center border-t border-border"
    >
      <Button
        variant="ghost"
        size="sm"
        tabindex={tabbable ? 0 : -1}
        aria-expanded={node.open}
        aria-label={t(`${KEY}.map.below`, {
          servers: below,
          name,
        })}
        onclick={ontoggle}
      >
        {#if node.open}
          <ChevronUpIcon aria-hidden="true" />
        {:else}
          <ChevronDownIcon aria-hidden="true" />
        {/if}
        {below}
      </Button>
    </div>
  {/if}
</div>

<style>
  .network-card {
    inset-block-start: calc(var(--y) * 1px);
    inset-inline-start: calc(var(--x) * 1px);
    inline-size: calc(var(--card-width) * 1px);
    block-size: calc(var(--card-height) * 1px);
  }

  .network-card-body {
    padding: calc(var(--padding) * 1px);
  }

  .network-card-name {
    flex-shrink: 0;
    block-size: 24px;
  }

  .network-card-line {
    flex-shrink: 0;
    block-size: 20px;
    line-height: 20px;
  }

  .network-card-footer {
    flex-shrink: 0;
    block-size: calc(var(--footer) * 1px);
  }
</style>
