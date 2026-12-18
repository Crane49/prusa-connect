<!--
  The chips with the filament picker an extension would draw. The picker gets
  the list of filament types as a snippet, and a test cannot write a snippet
  that draws another one.
-->
<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte';

  import type { SendOutcome } from '../data';
  import TelemetryChips from '../shell/printer-detail/telemetry-chips.svelte';
  import type {
    FilamentPick,
    FilamentPickerRequest,
  } from '../shell/printer-detail/types';

  let {
    pick,
    write,
    onoutcome,
    ...rest
  }: Omit<ComponentProps<typeof TelemetryChips>, 'filamentPicker'> & {
    /** What the one row of the picker hands back. Absent, it offers nothing. */
    pick?: FilamentPick | undefined;
    /**
     * The write the picker makes before it hands the pick over. Absent, it
     * hands the pick over at once.
     */
    write?: Promise<void> | undefined;
    /** What became of the pick, for the test to read. */
    onoutcome?: ((outcome: SendOutcome) => void) | undefined;
  } = $props();

  // A picker keeps what it was handed when it started its write, as a
  // component does over an await.
  const choose = async (request: FilamentPickerRequest): Promise<void> => {
    if (pick === undefined) return;
    const { onpick, onbusy } = request;
    if (write !== undefined) {
      onbusy(true);
      await write;
      onbusy(false);
    }
    const outcome = await onpick(pick);
    onoutcome?.(outcome);
  };
</script>

<TelemetryChips {...rest}>
  {#snippet filamentPicker(request: FilamentPickerRequest, fallback: Snippet)}
    {#if pick}
      <button
        type="button"
        data-tool={request.toolId}
        data-action={request.action}
        onclick={() => {
          void choose(request);
        }}
      >
        Orange spool
      </button>
      <button type="button" onclick={request.onclose}>Close the picker</button>
    {:else}
      {@render fallback()}
    {/if}
  {/snippet}
</TelemetryChips>
