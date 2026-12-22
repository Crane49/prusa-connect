<!--
  The same facts as the table, stacked, for a container too narrow to hold
  eight columns without wrapping every cell.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  import { PRINTER_STATE_LABEL_KEY } from '../../domain';
  import { formatUnit, t } from '../../i18n';
  import {
    Badge,
    DataRow,
    PrinterIcon,
    SourcePath,
    type DataRowValue,
  } from '../../primitives';
  import {
    jobFallbackOf,
    notReportingTitleOf,
    stateBadgeVariant,
  } from './presentation';
  import StateLabel from './state-label.svelte';
  import type { PrinterFieldId, PrinterRow } from './types';

  let {
    rows,
    shows,
    rowEnd,
  }: {
    rows: readonly PrinterRow[];
    shows: (field: PrinterFieldId) => boolean;
    /** The device-row slot's outlet (ADR-20261112-62y). */
    rowEnd?: Snippet<[deviceId: string]> | undefined;
  } = $props();

  const stateOf = (row: PrinterRow): string | undefined => {
    if (row.retired) return t('printers.retired');

    return shows('state') ? t(PRINTER_STATE_LABEL_KEY[row.state]) : undefined;
  };

  const secondaries = (
    row: PrinterRow,
    status: Snippet,
    source: Snippet,
  ): DataRowValue[] => [
    stateOf(row) === undefined ? undefined : status,
    row.source === undefined ? undefined : source,
    shows('job') ? (row.jobName ?? jobFallbackOf(row)) : undefined,
    shows('progress') && row.progress !== null
      ? formatUnit(row.progress, '%')
      : undefined,
    shows('material') ? row.material : undefined,
  ];
</script>

<div class="rounded-md border border-border">
  {#each rows as row (row.id)}
    {#snippet status()}
      <span class="inline-flex min-w-28">
        <Badge
          variant={row.retired ? 'secondary' : stateBadgeVariant(row.state)}
          title={row.retired ? undefined : notReportingTitleOf(row)}
          class="font-mono uppercase"
        >
          <StateLabel
            label={stateOf(row) ?? ''}
            since={row.retired ? undefined : notReportingTitleOf(row)}
          />
        </Badge>
      </span>
    {/snippet}
    {#snippet source()}
      <SourcePath path={row.source} />
    {/snippet}
    <DataRow
      href={row.detailHref}
      primary={row.name}
      secondaryValues={secondaries(row, status, source)}
      class="min-h-18"
    >
      {#snippet leading()}
        <PrinterIcon
          model={row.artwork}
          reported={row.model}
          class="size-14 shrink-0"
        />
      {/snippet}
      {#snippet actions()}
        <!-- A module's control for this printer (ADR-20261112-62y). -->
        {@render rowEnd?.(row.id)}
      {/snippet}
    </DataRow>
  {/each}
</div>
