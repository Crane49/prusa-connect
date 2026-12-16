<!--
  What an extension that knows spools registers as its `filament-picker`: one
  spool, which hands back a type and a colour, or the list of filament types
  it was given when it has nothing to offer.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    deviceId,
    toolId,
    onpick,
    fallback,
  }: {
    deviceId: string;
    toolId: string;
    onpick: (pick: { type: string; color?: string }) => void;
    fallback: Snippet;
  } = $props();
</script>

{#if toolId === '0'}
  <button
    type="button"
    data-device={deviceId}
    onclick={() => {
      onpick({ type: 'PETG', color: '#FF8000' });
    }}
  >
    Orange spool
  </button>
{:else}
  {@render fallback()}
{/if}
