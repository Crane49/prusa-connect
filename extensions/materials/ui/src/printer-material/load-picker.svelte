<!--
  The spools in stock, drawn where the app's Filament menu lists filament
  types. The app sends the load: this keeps the person's choice for the
  printer's next load, then hands the app the type and the colour to send, and
  the module puts the choice on the tool when that load ends.

  Where the module can keep no choice, it draws the app's own list of types,
  which the app hands it as `fallback`: a tool that reports no material, a
  printer that is not idle, and a person who may not change the stock.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  import { materialsOn } from '../api';
  import { heldHost } from '../host';
  import { heldList } from '../list.svelte';
  import type { LoadOutcome, LoadPick } from './load-pick';
  import MaterialPicker from './material-picker.svelte';
  import { holdPrinterMaterials } from './printer-material-state.svelte';
  import { takesNextLoad } from './reasons';

  let {
    deviceId,
    toolId,
    action = 'load',
    onpick,
    onbusy,
    onclose,
    fallback,
  }: {
    deviceId: string;
    /** The head or the MMU slot the load goes to, as the tool tree names it. */
    toolId: string;
    /** What the app sends with the pick. An app that does not say loads. */
    action?: 'load' | 'change';
    /**
     * The choice is kept; the app sends the load with this, and answers
     * what became of it.
     */
    onpick: (pick: LoadPick) => Promise<LoadOutcome>;
    /** The choice is being kept, so the app holds its own load buttons. */
    onbusy?: (busy: boolean) => void;
    onclose: () => void;
    fallback: Snippet;
  } = $props();

  const host = heldHost();
  const t = host.t;
  const service = materialsOn(host);
  const inventory = heldList();

  let materials =
    $state.raw<ReturnType<typeof holdPrinterMaterials>['state']>();
  $effect(() => {
    const held = holdPrinterMaterials(host, service, deviceId);
    materials = held.state;
    return () => {
      held.release();
    };
  });

  const printer = $derived(materials?.printer);
  const tool = $derived(printer?.tools.find((item) => item.id === toolId));
  // The core answers whether the person may change the stock after the page
  // is up. Until it has, neither list is drawn: the list of types would be
  // replaced by the spools under the cursor.
  const reading = $derived(
    (printer === undefined &&
      materials?.gone !== true &&
      materials?.fault === undefined) ||
      (!inventory.mayWrite && !inventory.mayOnlyRead),
  );
</script>

{#if reading}
  <p role="status" class="p-4 text-sm text-muted-foreground">
    {t('materials.printer.reading')}
  </p>
{:else if printer && tool && printer.may_operate && inventory.mayWrite && takesNextLoad(printer, tool)}
  {#key `${deviceId} ${toolId}`}
    <MaterialPicker
      {service}
      {deviceId}
      {tool}
      duringLoad={undefined}
      {onclose}
      onassigned={onclose}
      onload={onpick}
      loadAction={action}
      {onbusy}
    />
  {/key}
{:else}
  {@render fallback()}
{/if}
