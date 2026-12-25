<!--
  The servers of the network by their place (ADR-20261222-ayn rules 10 to 12).
  Only the open rows near the visible part are in the DOM, so a server with
  hundreds under it costs a few rows. A search or the problem filter draws the
  matching servers as one flat list with their places.
-->
<script lang="ts">
  import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
  import ServerIcon from '@lucide/svelte/icons/server';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    ListingNoMatch,
    ListingSearch,
    ListingToolbar,
  } from '@prusa/connect-ui/primitives';
  import { onMount, tick } from 'svelte';
  import { SvelteMap } from 'svelte/reactivity';

  import { APP_NAMESPACE } from '../../i18n';
  import ConnectionBadge from './connection-badge.svelte';
  import {
    isNarrowed,
    matchesOf,
    type Network,
    type NetworkRow,
    rowsOf,
    SELF,
  } from './network';
  import type { NetworkView } from './network-view.svelte';
  import { type PrintersByServer, printerSummaryOf } from './printers';
  import ProblemBadges from './problem-badges.svelte';
  import { rowWindowOf } from './row-window';
  import { nameOf, sinceText, underText } from './words';

  const {
    network,
    view,
    printers,
    now,
  }: {
    network: Network;
    view: NetworkView;
    /** Undefined until the printers are read. */
    printers: PrintersByServer | undefined;
    /** The time the last contacts are counted from. */
    now: number;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  const narrowed = $derived(isNarrowed(view.filter));
  const rows = $derived(
    narrowed ? matchesOf(network, view.filter) : rowsOf(network, view.open),
  );
  const selected = $derived(
    network.servers.has(view.selected) ? view.selected : SELF,
  );

  // A row further below stays this far in, so its name keeps its room.
  const DEEPEST_INDENT = 6;

  let list = $state<HTMLElement>();
  let focused = $state<string>();
  // One row takes the Tab key: the last focused one, else the selected one,
  // else the first.
  const tabStop = $derived(
    [focused, selected].find((key) =>
      rows.some(({ server }) => server.key === key),
    ) ?? rows[0]?.server.key,
  );

  // CSS cannot leave a row out of the DOM, so the script reads the scroll
  // position and the height of each row. A row that was never drawn counts as
  // one line: the touch target and the gap under it.
  const ONE_LINE = 48;
  let scrollTop = $state(0);
  let viewport = $state(0);
  const heights = new SvelteMap<string, number>();
  const heightOf = (key: string): number => heights.get(key) ?? ONE_LINE;
  const keepHeight =
    (key: string) =>
    (height: number): void => {
      // A row in a hidden pane has no height to keep.
      if (height > 0) heights.set(key, height);
    };
  const drawn = $derived(
    rowWindowOf({
      heights: rows.map(({ server }) => heightOf(server.key)),
      scrollTop,
      viewport,
      pinned: rows.findIndex(({ server }) => server.key === tabStop),
    }),
  );
  const drawnRows = $derived(
    drawn.rows.flatMap(({ at, skipped }) => {
      const row = rows[at];

      return row === undefined ? [] : [{ at, skipped, row }];
    }),
  );

  const focusRow = async (at: number): Promise<void> => {
    const row = rows[Math.min(Math.max(at, 0), rows.length - 1)];
    if (row === undefined) return;
    focused = row.server.key;
    await tick();
    list
      ?.querySelector<HTMLElement>('[role="treeitem"][tabindex="0"]')
      ?.focus();
  };

  onMount(() => {
    const key = view.takeFocus();
    const at = rows.findIndex(({ server }) => server.key === key);
    if (at >= 0) void focusRow(at);
  });

  // The keys of the tree pattern (WAI-ARIA APG, "Tree View").
  const press = (event: KeyboardEvent, row: NetworkRow, at: number): void => {
    // A shortcut of the browser, such as Alt+Left for the page before.
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    const { key } = row.server;
    const parent = rows
      .slice(0, at)
      .map(({ depth }) => depth)
      .lastIndexOf(row.depth - 1);
    const act: Record<string, () => void> = {
      ArrowDown: () => void focusRow(at + 1),
      ArrowUp: () => void focusRow(at - 1),
      Home: () => void focusRow(0),
      End: () => void focusRow(rows.length - 1),
      ArrowRight: () => {
        if (row.open === false) view.toggle(key);
        else if (row.open === true) void focusRow(at + 1);
      },
      ArrowLeft: () => {
        if (row.open === true) view.toggle(key);
        else if (parent >= 0) void focusRow(parent);
      },
      Enter: () => {
        view.select(key);
      },
      ' ': () => {
        view.select(key);
      },
    };
    const run = act[event.key];
    if (run === undefined) return;
    event.preventDefault();
    run();
  };
</script>

<div class="flex min-h-0 flex-col gap-3">
  <ListingToolbar>
    {#snippet search()}
      <ListingSearch
        value={view.filter.search}
        onValue={(search: string) => {
          view.narrow({ search });
        }}
        label={t(`${KEY}.search`)}
        placeholder={t(`${KEY}.search`)}
      />
    {/snippet}
  </ListingToolbar>

  {#if rows.length === 0}
    <ListingNoMatch
      heading={t(`${KEY}.noMatch.heading`)}
      headingLevel="h2"
      description={view.filter.search.trim() === ''
        ? t(`${KEY}.noMatch.none`)
        : undefined}
      onClear={() => {
        view.clear();
      }}
    />
  {:else}
    <div
      bind:this={list}
      bind:clientHeight={viewport}
      onscroll={(event) => {
        scrollTop = event.currentTarget.scrollTop;
      }}
      role="tree"
      aria-label={t(`${KEY}.tree`)}
      class="network-tree flex flex-col overflow-y-auto p-1"
    >
      {#each drawnRows as { at, skipped, row } (row.server.key)}
        {@const { server, depth, open } = row}
        {#if skipped > 0}
          <div
            role="presentation"
            class="network-tree-skipped"
            style:--skipped={skipped}
          ></div>
        {/if}
        <div
          role="presentation"
          class="shrink-0 pb-1"
          bind:offsetHeight={() => heightOf(server.key), keepHeight(server.key)}
        >
          <div
            role="treeitem"
            aria-level={depth + 1}
            aria-posinset={row.position}
            aria-setsize={row.siblings}
            aria-expanded={open}
            aria-selected={server.key === selected}
            tabindex={server.key === tabStop ? 0 : -1}
            data-server={server.key}
            class={[
              'rounded-button flex min-h-touch-target shrink-0 cursor-pointer items-center gap-2 border-s-2 py-1.5 ps-1 pe-3 outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset',
              server.key === selected
                ? 'border-primary bg-accent'
                : 'border-transparent',
            ]}
            onclick={() => {
              focused = server.key;
              view.select(server.key);
            }}
            onkeydown={(event) => {
              press(event, row, at);
            }}
          >
            {#each { length: Math.min(depth, DEEPEST_INDENT) }, level (level)}
              <span
                aria-hidden="true"
                class="-my-1.5 flex w-6 shrink-0 justify-center self-stretch"
              >
                <span class="border-s border-border"></span>
              </span>
            {/each}
            {#if open === undefined}
              <span class="network-tree-toggle"></span>
            {:else}
              <!-- The keyboard opens a row with the arrow keys, so the chevron
                   is for the pointer alone. -->
              <span
                role="presentation"
                data-part="toggle"
                class="network-tree-toggle flex items-center justify-center rounded-sm text-muted-foreground hover:text-foreground"
                onclick={(event) => {
                  event.stopPropagation();
                  view.toggle(server.key);
                }}
              >
                <ChevronRightIcon
                  aria-hidden="true"
                  class={[
                    'size-4 transition-transform motion-reduce:transition-none',
                    open && 'rotate-90',
                  ]}
                />
              </span>
            {/if}
            <span
              class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1 text-sm"
            >
              <!-- Together, so a row that wraps keeps the icon at the name. -->
              <span class="flex min-w-0 items-center gap-2">
                <ServerIcon
                  aria-hidden="true"
                  class="size-4 shrink-0 text-muted-foreground"
                />
                <span class="min-w-0 font-medium wrap-anywhere">
                  {nameOf(server)}
                </span>
              </span>
              <ConnectionBadge {server} quiet />
              {#if server.state === 'lost' && server.lastContact !== undefined}
                <span class="text-xs text-muted-foreground">
                  {t(`${KEY}.lastContact`, {
                    time: sinceText(server.lastContact, now),
                  })}
                </span>
              {/if}
              {#if narrowed && server.place !== server.name}
                <span class="text-xs wrap-anywhere text-muted-foreground">
                  {server.place}
                </span>
              {/if}
              {#if server.relation !== 'above'}
                <span
                  class="ms-auto flex flex-wrap items-center justify-end gap-2 text-xs text-muted-foreground"
                >
                  {#if open !== true}
                    <ProblemBadges counts={server.counts} />
                  {/if}
                  {#if server.state !== 'waiting' && server.state !== 'removed'}
                    {underText(
                      server.counts.servers,
                      printerSummaryOf(server, printers).total,
                    )}
                  {/if}
                </span>
              {/if}
            </span>
          </div>
        </div>
      {/each}
      {#if drawn.rest > 0}
        <div
          role="presentation"
          class="network-tree-skipped"
          style:--skipped={drawn.rest}
        ></div>
      {/if}
    </div>
  {/if}
</div>

<style>
  /* The free height of the page under its header, the counts and the search. */
  .network-tree {
    max-block-size: clamp(
      24rem,
      100svh - var(--app-header-height, 0px) - 17rem,
      64rem
    );
  }

  /* In pixels, because the spacing scale gets smaller with the density, and a
     target has to stay large enough to hit. */
  .network-tree-toggle {
    flex-shrink: 0;
    inline-size: 24px;
    block-size: 24px;
  }

  @media (pointer: coarse) {
    .network-tree-toggle {
      inline-size: 40px;
      block-size: 40px;
    }
  }

  /* Stands where the rows that are not in the DOM would be. */
  .network-tree-skipped {
    flex-shrink: 0;
    block-size: calc(var(--skipped) * 1px);
  }
</style>
