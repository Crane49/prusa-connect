<!--
  The printers of this server the server above may control. Only the rows near
  the visible part are in the DOM, so a server with thousands of printers
  costs a few rows.
-->
<script lang="ts">
  import type { Fleet } from '@prusa/connect-ui/data';
  import { describeFault, translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    Button,
    Checkbox,
    FaultAlert,
    Label,
    ListingSearch,
    ListingSkeleton,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import { rowWindowOf } from '../network/row-window';
  import { MAX_PRINTERS, ownPrintersOf } from './printers';

  const {
    fleet,
    chosen,
    onChoose,
  }: {
    fleet: Pick<Fleet, 'devices' | 'loaded' | 'error' | 'load'>;
    /** The ids of the ticked printers. */
    chosen: readonly string[];
    onChoose: (ids: string[]) => void;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.printers';

  let search = $state('');
  const printers = $derived(ownPrintersOf(fleet.devices));
  const shown = $derived.by(() => {
    const words = search.trim().toLowerCase();

    return printers.filter(({ name, serial }) =>
      `${name} ${serial}`.toLowerCase().includes(words),
    );
  });

  // The ticks the search hides still count, so the line says how many.
  const hidden = $derived.by(() => {
    const visible = new Set(shown.map(({ id }) => id));
    const ticked = new Set(chosen);

    return printers.filter(({ id }) => ticked.has(id) && !visible.has(id))
      .length;
  });

  // A name is cut to one line, so every row has the height of a touch target.
  let rowHeight = $state(44);
  let scrollTop = $state(0);
  let viewport = $state(0);
  let focused = $state<string>();
  const drawn = $derived(
    rowWindowOf({
      heights: shown.map(() => rowHeight),
      scrollTop,
      viewport,
      pinned: shown.findIndex(({ id }) => id === focused),
    }),
  );
  const rows = $derived(
    drawn.rows.flatMap(({ at, skipped }) => {
      const printer = shown[at];

      return printer === undefined ? [] : [{ at, skipped, printer }];
    }),
  );

  const tick = (id: string, on: boolean): void => {
    onChoose(on ? [...chosen, id] : chosen.filter((one) => one !== id));
  };
</script>

{#snippet retry()}
  <Button variant="secondary" size="sm" onclick={() => void fleet.load()}>
    {t('app.fractal.network.retry')}
  </Button>
{/snippet}

{#if !fleet.loaded && fleet.error !== undefined}
  <FaultAlert fault={describeFault(fleet.error)} actions={retry} />
{:else if !fleet.loaded}
  <ListingSkeleton label={t(`${KEY}.loading`)} rows={3} />
{:else if printers.length === 0}
  <p class="text-sm text-muted-foreground">{t(`${KEY}.none`)}</p>
{:else}
  <div class="flex flex-col gap-2">
    <ListingSearch
      value={search}
      onValue={(next: string) => {
        search = next;
      }}
      label={t(`${KEY}.search`)}
      placeholder={t(`${KEY}.search`)}
    />
    <p role="status" class="text-xs text-muted-foreground">
      {#if shown.length === 0}
        <span class="block">{t(`${KEY}.noMatch`)}</span>
      {/if}
      {#if hidden > 0}
        <span class="block">
          {t(`${KEY}.chosenHidden`, { count: chosen.length, hidden })}
        </span>
      {:else if shown.length > 0}
        {t(`${KEY}.chosen`, { count: chosen.length })}
      {/if}
    </p>
    {#if chosen.length > MAX_PRINTERS}
      <Alert variant="warning">
        <AlertDescription>
          {t(`${KEY}.tooMany`, { count: chosen.length, limit: MAX_PRINTERS })}
        </AlertDescription>
      </Alert>
    {/if}
    {#if shown.length > 0}
      <div
        role="group"
        aria-label={t(`${KEY}.label`)}
        class="flex max-h-56 flex-col overflow-y-auto rounded-sm border border-border"
        bind:clientHeight={viewport}
        onscroll={(event) => {
          scrollTop = event.currentTarget.scrollTop;
        }}
      >
        {#each rows as { skipped, printer } (printer.id)}
          {#if skipped > 0}
            <div class="skipped" style:--skipped={skipped}></div>
          {/if}
          <div class="shrink-0" bind:offsetHeight={rowHeight}>
            <Label class="min-h-touch-target px-3">
              <Checkbox
                checked={chosen.includes(printer.id)}
                onCheckedChange={(on: boolean) => {
                  tick(printer.id, on);
                }}
                onfocus={() => {
                  focused = printer.id;
                }}
              />
              <span class="min-w-0 truncate" title={printer.name}>
                {printer.name}
              </span>
            </Label>
          </div>
        {/each}
        {#if drawn.rest > 0}
          <div class="skipped" style:--skipped={drawn.rest}></div>
        {/if}
      </div>
    {/if}
  </div>
{/if}

<style>
  /* Stands where the rows that are not in the DOM would be. */
  .skipped {
    flex-shrink: 0;
    block-size: calc(var(--skipped) * 1px);
  }
</style>
