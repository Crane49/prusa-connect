<!--
  The chips with a filament picker of the shape an extension's picker has: a
  search block, a list that scrolls, the picked material and a row of buttons.
  Only the list gives way when the room runs out. The heights are the ones
  measured on the Materials picker under a finger.
-->
<script lang="ts">
  import type { ComponentProps } from 'svelte';

  import TelemetryChips from '../shell/printer-detail/telemetry-chips.svelte';
  import type { FilamentPickerRequest } from '../shell/printer-detail/types';

  let {
    ...rest
  }: Omit<ComponentProps<typeof TelemetryChips>, 'filamentPicker'> = $props();

  const ROWS = [1, 2, 3, 4, 5];
  let picked = $state<number>();
</script>

<TelemetryChips {...rest}>
  {#snippet filamentPicker(request: FilamentPickerRequest)}
    <div data-material-picker class="flex min-h-0 flex-col">
      <div class="search shrink-0">Search and filters</div>
      <div data-part="picker-list" class="min-h-0 overflow-y-auto">
        {#each ROWS as row (row)}
          <button
            type="button"
            class="row block w-full"
            aria-pressed={picked === row}
            onclick={() => (picked = row)}
          >
            Material {row}
          </button>
        {/each}
      </div>
      {#if picked !== undefined}
        <div class="picked shrink-0">Material {picked} is picked</div>
      {/if}
      <div class="buttons flex shrink-0 items-center justify-end gap-2">
        <button type="button" onclick={request.onclose}>
          Cancel the pick
        </button>
        <button type="button">Change to the pick</button>
      </div>
    </div>
  {/snippet}
</TelemetryChips>

<style>
  .search {
    block-size: 169px;
  }

  .row {
    block-size: 56px;
  }

  .picked {
    block-size: 106px;
  }

  .buttons {
    block-size: 59px;
  }
</style>
