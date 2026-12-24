<!--
  The map of the network (ADR-20261222-ayn rules 13 to 17), drawn from
  `mapLayoutOf`. The line of a connection has the colour, the pattern and the
  mark of its state over its whole length. A click selects a server and moves
  nothing. Only the cards near the visible part are in the DOM, because a
  server can lose hundreds of connections at once.
-->
<script lang="ts">
  import MinusIcon from '@lucide/svelte/icons/minus';
  import PlusIcon from '@lucide/svelte/icons/plus';
  import { formatNumber, translateFor } from '@prusa/connect-ui/i18n';
  import { Button, ListingNoMatch } from '@prusa/connect-ui/primitives';
  import { type Snippet, tick } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import ConnectionMark from './connection-mark.svelte';
  import MapCard from './map-card.svelte';
  import {
    type MapEdge,
    mapLayoutOf,
    type MapNode,
    type MapState,
    mapWindowOf,
    neighbourOf,
  } from './map-layout';
  import { isTroubled, type Network, SELF } from './network';
  import type { NetworkView } from './network-view.svelte';
  import type { PrintersByServer } from './printers';

  const {
    network,
    view,
    printers,
    now,
    complete,
    onOpenGroup,
    drawer,
  }: {
    network: Network;
    view: NetworkView;
    /** Undefined until the printers are read. */
    printers: PrintersByServer | undefined;
    /** The time the last contacts are counted from. */
    now: number;
    /** Whether the servers further below are read. */
    complete: boolean;
    /** Called with the key of the server whose group a person opened. */
    onOpenGroup: (above: string) => void;
    /** The panel of the selected server, drawn over the end of the map. */
    drawer?: Snippet<[onclose: () => void]> | undefined;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  // The room around the drawing, in the pixels of the page.
  const MARGIN = 24;
  // Two cards side by side with their gap. Below that they stand in a column.
  const ROW_WIDTH = 640;
  const ZOOM = { least: 40, most: 150, step: 10, smallestFit: 70 };

  const troubled = $derived(isTroubled(network));

  let canvas = $state<HTMLElement>();
  let left = $state(0);
  let top = $state(0);
  let width = $state(0);
  let height = $state(0);
  let zoom = $state(100);

  const layout = $derived(
    mapLayoutOf(network, {
      isOpen: view.isBranchOpen,
      problems: view.filter.problems,
      narrow: width < ROW_WIDTH,
      printers,
    }),
  );
  const selected = $derived(
    network.servers.has(view.selected) ? view.selected : SELF,
  );
  const isSelected = (node: MapNode): boolean =>
    node.kind !== 'group' && node.server.key === selected;

  let focused = $state<string>();
  // One card takes the Tab key: the last focused one, else the selected one,
  // else this server.
  const tabStop = $derived(
    layout.nodes.find(({ key }) => key === focused)?.key ??
      layout.nodes.find(isSelected)?.key ??
      SELF,
  );

  const scale = $derived(zoom / 100);
  const percent = $derived(formatNumber(scale, { style: 'percent' }));
  // CSS centres the drawing. This is where that puts it, for the part of it
  // that is worth having in the DOM.
  const start = $derived(Math.max(MARGIN, (width - layout.width * scale) / 2));
  const drawn = $derived(
    mapWindowOf(
      layout,
      {
        left: (left - start) / scale,
        top: (top - MARGIN) / scale,
        width: width / scale,
        height: height / scale,
      },
      [tabStop, layout.nodes.find(isSelected)?.key],
    ),
  );
  // What a person can lose is drawn over what works.
  const edges = $derived(
    [...drawn.edges].sort(
      (a, b) => Number(a.state === 'lost') - Number(b.state === 'lost'),
    ),
  );

  const cardOf = (key: string): HTMLElement | null | undefined =>
    canvas?.querySelector<HTMLElement>(`[data-node="${CSS.escape(key)}"]`);

  /** The page itself keeps the cards readable. A person may ask for less. */
  const fit = (least: number): void => {
    const room =
      Math.min(
        (width - 2 * MARGIN) / layout.width,
        (height - 2 * MARGIN) / layout.height,
      ) * 100;
    zoom = Math.min(
      100,
      Math.max(least, Math.floor(room / ZOOM.step) * ZOOM.step),
    );
  };
  const showSelected = async (inline: ScrollLogicalPosition): Promise<void> => {
    await tick();
    const key = layout.nodes.find(isSelected)?.key ?? SELF;
    cardOf(key)?.scrollIntoView({ block: 'nearest', inline });
  };

  // Once the page has given the map its size, and once more when the servers
  // further below are there. A later change leaves the zoom to the person.
  let fitted: 'part' | 'whole' | undefined;
  let chosen = false;
  $effect(() => {
    if (chosen || fitted === 'whole' || width === 0 || height === 0) return;
    const now = complete ? 'whole' : 'part';
    if (fitted === now) return;
    fitted = now;
    fit(ZOOM.smallestFit);
    void showSelected('center');
  });

  const zoomTo = (next: number): void => {
    chosen = true;
    zoom = Math.min(ZOOM.most, Math.max(ZOOM.least, next));
  };

  const activate = (node: MapNode): void => {
    focused = node.key;
    if (node.kind === 'group') {
      onOpenGroup(node.above.key);

      return;
    }
    view.select(node.server.key);
    // The panel may cover the card a person just chose.
    void showSelected('nearest');
  };

  const focusCard = async (key: string | undefined): Promise<void> => {
    if (key === undefined) return;
    focused = key;
    await tick();
    cardOf(key)?.focus();
  };

  // The panel leaves the page with the focus in it.
  const closeDrawer = (): void => {
    view.closeDetail();
    void focusCard(layout.nodes.find(isSelected)?.key ?? tabStop);
  };

  const press = (event: KeyboardEvent, node: MapNode): void => {
    // A shortcut of the browser, such as Alt+Left for the page before.
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    let key: string | undefined;
    switch (event.key) {
      case 'ArrowUp':
      case 'ArrowDown':
      case 'ArrowLeft':
      case 'ArrowRight':
        key = neighbourOf(layout, node.key, event.key);
        break;
      case 'Home':
        key = layout.nodes[0]?.key;
        break;
      case 'End':
        key = layout.nodes.at(-1)?.key;
        break;
      case 'Escape':
        if (!view.detail) return;
        view.closeDetail();
        key = node.key;
        break;
      default:
        return;
    }
    event.preventDefault();
    void focusCard(key);
  };

  const LINES: Record<MapState, string> = {
    connected: 'stroke-success-text',
    lost: 'stroke-destructive network-line-lost',
    waiting: 'stroke-warning-text network-line-waiting',
    removed: 'stroke-muted-foreground network-line-removed',
    unknown: 'stroke-muted-foreground network-line-unknown',
  };
  // The bright colour of a state is too weak on a light page, and its dark one
  // hardly reads as green or yellow. So the bright one runs inside the dark one.
  const CORES: Partial<Record<MapState, string>> = {
    connected: 'stroke-success',
    waiting: 'stroke-warning network-line-waiting',
  };
  // Few networks have a removed server, so its line is explained only there.
  const legend = $derived<readonly MapState[]>([
    'connected',
    'lost',
    'waiting',
    ...(layout.edges.some(({ state }) => state === 'removed')
      ? (['removed'] as const)
      : []),
    'unknown',
  ]);
</script>

{#snippet line({
  key,
  path,
  state,
}: Pick<MapEdge, 'path' | 'state'> & Partial<Pick<MapEdge, 'key'>>)}
  <path
    d={path}
    class={['network-line', LINES[state]]}
    data-edge={key}
    data-state={state}
  />
  {#if CORES[state]}
    <path d={path} class={['network-line-core', CORES[state]]} />
  {/if}
{/snippet}

{#if view.filter.problems && !troubled}
  <ListingNoMatch
    heading={t(`${KEY}.noMatch.heading`)}
    headingLevel="h2"
    description={t(`${KEY}.noMatch.none`)}
    onClear={() => {
      view.clear();
    }}
  />
{:else}
  <div class="flex min-w-0 flex-col gap-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap gap-1">
        <Button
          size="sm"
          variant="ghost"
          onclick={() => {
            chosen = true;
            view.showOverview();
            fit(ZOOM.smallestFit);
            void showSelected('center');
          }}
        >
          {t(`${KEY}.map.overview`)}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          onclick={() => {
            view.expandAll(network);
          }}
        >
          {t(`${KEY}.map.expandAll`)}
        </Button>
      </div>
      <div class="flex items-center gap-1">
        <Button
          size="icon-sm"
          variant="ghost"
          label={t(`${KEY}.map.zoomOut`)}
          disabled={zoom <= ZOOM.least}
          onclick={() => {
            zoomTo(zoom - ZOOM.step);
          }}
        >
          <MinusIcon aria-hidden="true" />
        </Button>
        <Button
          size="sm"
          variant="ghost"
          aria-label={t(`${KEY}.map.fullSize`, { percent })}
          onclick={() => {
            zoomTo(100);
          }}
        >
          <span class="tabular-nums">{percent}</span>
        </Button>
        <Button
          size="icon-sm"
          variant="ghost"
          label={t(`${KEY}.map.zoomIn`)}
          disabled={zoom >= ZOOM.most}
          onclick={() => {
            zoomTo(zoom + ZOOM.step);
          }}
        >
          <PlusIcon aria-hidden="true" />
        </Button>
        <Button
          size="sm"
          variant="ghost"
          onclick={() => {
            chosen = true;
            fit(ZOOM.least);
          }}
        >
          {t(`${KEY}.map.fit`)}
        </Button>
      </div>
    </div>

    <ul
      class="flex flex-wrap items-center gap-x-5 gap-y-2 text-xs text-muted-foreground"
      aria-label={t(`${KEY}.map.legend`)}
    >
      {#each legend as state (state)}
        <li class="flex items-center gap-2">
          <span class="flex items-center">
            <svg width="28" height="6" aria-hidden="true" fill="none">
              {@render line({ path: 'M0 3H28', state })}
            </svg>
            <ConnectionMark {state} />
          </span>
          {t(`${KEY}.state.${state}`)}
        </li>
      {/each}
    </ul>

    <div
      class={[
        'network-map rounded-card relative overflow-hidden border border-border',
        drawer && 'network-map-covered',
      ]}
    >
      <div
        bind:this={canvas}
        bind:clientWidth={width}
        bind:clientHeight={height}
        onscroll={(event) => {
          left = event.currentTarget.scrollLeft;
          top = event.currentTarget.scrollTop;
        }}
        class="network-map-canvas flex size-full overflow-auto bg-muted/30"
        role="group"
        aria-label={t(`${KEY}.map`)}
        style:--margin={MARGIN}
        style:--width={layout.width}
        style:--height={layout.height}
        style:--zoom={scale}
      >
        <div class="network-map-place">
          <div class="network-map-drawing relative">
            <svg
              class="absolute inset-0 overflow-visible"
              width={layout.width}
              height={layout.height}
              aria-hidden="true"
              fill="none"
            >
              {#each edges as edge (edge.key)}
                {@render line(edge)}
              {/each}
            </svg>
            {#each edges as edge (edge.key)}
              <span
                class="network-map-mark absolute"
                style:--x={edge.mark.x}
                style:--y={edge.mark.y}
              >
                <ConnectionMark state={edge.state} />
              </span>
            {/each}
            {#each drawn.nodes as node (node.key)}
              <MapCard
                {node}
                {printers}
                {now}
                selected={isSelected(node)}
                tabbable={node.key === tabStop}
                onactivate={() => {
                  activate(node);
                }}
                ontoggle={() => {
                  focused = node.key;
                  if (node.kind === 'server') view.toggleBranch(node.server);
                }}
                onkeydown={(event: KeyboardEvent) => {
                  press(event, node);
                }}
              />
            {/each}
          </div>
        </div>
        {#if drawer}
          <!-- Lets a person scroll the end of the map out from under the panel. -->
          <div class="network-map-spare shrink-0"></div>
        {/if}
      </div>
      {#if drawer}
        <div
          role="presentation"
          onkeydown={(event) => {
            if (event.key !== 'Escape' || event.defaultPrevented) return;
            event.preventDefault();
            closeDrawer();
          }}
          class="network-map-drawer rounded-card absolute overflow-y-auto border border-border bg-card p-4 shadow-lg"
        >
          {@render drawer(closeDrawer)}
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .network-map {
    --drawer: min(24rem, 100% - 2rem);

    /* The free height of the page under its header and over the canvas. */
    block-size: clamp(
      24rem,
      100svh - var(--app-header-height, 0px) - 19rem,
      64rem
    );
  }

  .network-map-canvas {
    background-image: radial-gradient(var(--color-border) 1px, transparent 1px);
    background-size: 16px 16px;
    scroll-padding: calc(var(--margin) * 1px);
  }

  .network-map-covered .network-map-canvas {
    scroll-padding-inline-end: calc(var(--drawer) + 2rem);
  }

  .network-map-place {
    --drawn: calc(var(--width) * var(--zoom) * 1px);
    --edge: calc(var(--margin) * 1px);

    flex-shrink: 0;
    box-sizing: content-box;
    inline-size: var(--drawn);
    block-size: calc(var(--height) * var(--zoom) * 1px);
    margin-inline-start: max(0px, (100% - var(--drawn)) / 2 - var(--edge));
    padding: var(--edge);
  }

  .network-map-drawing {
    inline-size: calc(var(--width) * 1px);
    block-size: calc(var(--height) * 1px);
    zoom: var(--zoom);
  }

  .network-map-mark {
    inset-block-start: calc((var(--y) - 10) * 1px);
    inset-inline-start: calc((var(--x) - 10) * 1px);
  }

  .network-map-drawer {
    inset-block: 1rem;
    inset-inline-end: 1rem;
    inline-size: var(--drawer);
  }

  .network-map-spare {
    inline-size: calc(var(--drawer) + 1rem);
  }

  .network-line {
    stroke-width: 4.5px;
  }

  .network-line-core {
    stroke-width: 2.5px;
  }

  .network-line-lost {
    stroke-width: 3.5px;
    stroke-dasharray: 9 5;
  }

  .network-line-waiting {
    stroke-dasharray: 14 4 3 4;
  }

  .network-line-unknown {
    stroke-width: 3.5px;
    stroke-dasharray: 0.1 7;
    stroke-linecap: round;
  }

  .network-line-removed {
    stroke-width: 3px;
    stroke-dasharray: 2 8;
  }
</style>
