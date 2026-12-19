<!--
  The resin side of a resin printer: the printer's own status word, the resin
  in the tank, how much is left in each cartridge, and the layer the print is
  on. Nothing is drawn for a printer that reports no resin, which is every
  filament printer. The values come from the record and are overlaid with the
  live stream, so the layer moves while the page is open.
-->
<script lang="ts">
  import {
    cartridgeFill,
    resinOf,
    type Device,
    type Resin,
  } from '../../../domain';
  import { formatNumber, t } from '../../../i18n';
  import { Card, CardContent, Progress } from '../../../primitives';
  import type { TelemetrySource } from '../types';

  let {
    device,
    telemetry,
  }: {
    device: Device;
    telemetry?: TelemetrySource | undefined;
  } = $props();

  const RESIN_ROOT = '/formlabs/';
  const PERCENT = 100;

  /** The record's tree with every live resin reading laid over it. */
  const live = $derived.by((): Device => {
    const paths = (telemetry?.paths ?? []).filter((path) =>
      path.startsWith(RESIN_ROOT),
    );
    const removed = new Set(
      paths.filter((path) => telemetry?.removed?.(path) === true),
    );
    const state: Record<string, unknown> = Object.fromEntries(
      Object.entries(device.state).filter(([path]) => !removed.has(path)),
    );

    for (const path of paths) {
      const value = telemetry?.value(path);
      if (!removed.has(path) && value !== undefined) state[path] = value;
    }

    return { ...device, state };
  });

  const resin: Resin | undefined = $derived(resinOf(live));

  const millilitres = (value: number): string =>
    formatNumber(value, {
      style: 'unit',
      unit: 'milliliter',
      unitDisplay: 'short',
      maximumFractionDigits: 0,
    });
</script>

{#if resin}
  <Card density="panel" data-part="printer-resin">
    <CardContent class="flex flex-col gap-4">
      <h3 class="text-sm font-semibold">
        {t('printerDetailStatus.resin.heading')}
      </h3>

      <dl class="flex flex-col gap-2 text-sm">
        {#if resin.status}
          <div class="flex flex-wrap justify-between gap-x-4">
            <dt class="text-muted-foreground">
              {t('printerDetailStatus.resin.status')}
            </dt>
            <dd>{resin.status}</dd>
          </div>
        {/if}
        {#if resin.tankMaterial}
          <div class="flex flex-wrap justify-between gap-x-4">
            <dt class="text-muted-foreground">
              {t('printerDetailStatus.resin.tank')}
            </dt>
            <dd class="flex flex-wrap gap-x-3">
              <span class="font-mono">{resin.tankMaterial}</span>
              {#if resin.tankLayers !== undefined}
                <span class="text-muted-foreground">
                  {t('printerDetailStatus.resin.tankLayers', {
                    count: resin.tankLayers,
                  })}
                </span>
              {/if}
            </dd>
          </div>
        {/if}
        {#if resin.printMaterial}
          <div class="flex flex-wrap justify-between gap-x-4">
            <dt class="text-muted-foreground">
              {t('printerDetailStatus.resin.printMaterial')}
            </dt>
            <dd>{resin.printMaterial}</dd>
          </div>
        {/if}
      </dl>

      {#if resin.layer !== undefined && resin.layerCount !== undefined && resin.layerCount > 0}
        <p class="text-sm tabular-nums">
          {t('printerDetailStatus.resin.layer', {
            layer: formatNumber(resin.layer),
            count: formatNumber(resin.layerCount),
          })}
        </p>
      {/if}

      {#each resin.cartridges as cartridge (cartridge.id)}
        {@const fill = cartridgeFill(cartridge)}
        <div class="flex flex-col gap-2 rounded-sm bg-surface px-3 py-2">
          <div
            class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1"
          >
            <span class="flex gap-x-3 text-sm">
              {t('printerDetailStatus.resin.cartridge')}
              {#if cartridge.material}
                <span class="font-mono text-muted-foreground"
                  >{cartridge.material}</span
                >
              {/if}
            </span>
            <span class="font-mono text-xs text-muted-foreground tabular-nums">
              {#if cartridge.remainingMl !== undefined && cartridge.volumeMl !== undefined}
                {t('printerDetailStatus.resin.left', {
                  left: millilitres(cartridge.remainingMl),
                  total: millilitres(cartridge.volumeMl),
                })}
              {:else}
                {t('printerDetailStatus.resin.amountUnknown')}
              {/if}
            </span>
          </div>
          {#if fill !== undefined}
            <Progress
              value={fill * PERCENT}
              aria-label={t('printerDetailStatus.resin.cartridgeFill', {
                material: cartridge.material ?? cartridge.id,
              })}
              size="sm"
            />
          {/if}
        </div>
      {/each}

      {#if resin.cartridges.length > 0}
        <p class="text-xs text-muted-foreground">
          {t('printerDetailStatus.resin.lastReported')}
        </p>
      {/if}
    </CardContent>
  </Card>
{/if}
