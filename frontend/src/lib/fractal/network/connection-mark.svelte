<!--
  The mark of one connection state, 20 px wide. The map, its legend and the
  rows of the tree draw the same one, so a state looks the same everywhere. A
  state that needs a person is a filled disc, so it stands out without colour.
-->
<script lang="ts">
  import type { MapState } from './map-layout';

  const { state }: { state: MapState } = $props();

  const DISCS: Record<MapState, string> = {
    connected: 'fill-card stroke-success-text',
    lost: 'fill-destructive stroke-destructive',
    waiting: 'fill-warning stroke-warning-text',
    removed: 'fill-muted-foreground stroke-muted-foreground',
    unknown: 'fill-card stroke-muted-foreground',
  };
  const GLYPHS: Record<MapState, { path: string; stroke: string }> = {
    connected: {
      path: 'M6.2 10.3l2.5 2.5 5-5.4',
      stroke: 'stroke-success-text',
    },
    lost: {
      path: 'M7 7l6 6m0-6l-6 6',
      stroke: 'stroke-destructive-foreground',
    },
    waiting: { path: 'M10 5.5V10l3 2', stroke: 'stroke-warning-foreground' },
    removed: { path: 'M6 10h8', stroke: 'stroke-card' },
    unknown: {
      path: 'M7.9 7.9a2.1 2.1 0 1 1 3 1.9c-.6.3-.9.7-.9 1.3m0 2.7v.1',
      stroke: 'stroke-muted-foreground',
    },
  };
</script>

<svg
  viewBox="0 0 20 20"
  width="20"
  height="20"
  aria-hidden="true"
  class="shrink-0"
  data-mark={state}
>
  <circle cx="10" cy="10" r="9" stroke-width="1.5" class={DISCS[state]} />
  <path
    d={GLYPHS[state].path}
    fill="none"
    stroke-width="1.8"
    stroke-linecap="round"
    stroke-linejoin="round"
    class={GLYPHS[state].stroke}
  />
</svg>
