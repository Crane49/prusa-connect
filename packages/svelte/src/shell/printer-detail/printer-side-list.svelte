<!--
  Every printer beside the one this page is about, for a window with room for
  both: a tablet, or a phone that folds, opened.

  Each row is a link, so a printer opens in a new tab the way any other does.
  The list scrolls inside itself and stays in view while the page moves. It
  draws only what tells one printer from another and says how each is doing;
  the printers page has the rest.
-->
<script lang="ts">
  import { PRINTER_STATE_LABEL_KEY } from '../../domain';
  import { formatUnit, t } from '../../i18n';
  import { Badge, PrinterIcon, SourcePath } from '../../primitives';
  import { printerRowOf, stateBadgeVariant } from '../printers/presentation';
  import type { PrinterSideListProps } from './types';

  let {
    printers,
    chosenId,
    hrefOf,
    class: className,
  }: PrinterSideListProps = $props();

  const rows = $derived(printers.map((device) => printerRowOf(device)));

  // A long list opens on the printer of this page. The list is scrolled and
  // not the row, because `scrollIntoView` would move the page as well.
  const openOnChosen = (list: HTMLElement): void => {
    const chosen = list.querySelector<HTMLElement>('[aria-current]');
    if (chosen === null) return;
    const row = chosen.getBoundingClientRect();
    const frame = list.getBoundingClientRect();
    if (row.bottom > frame.bottom) list.scrollTop += row.top - frame.top;
  };
</script>

<nav
  aria-label={t('printerDetail.switcher.label')}
  data-slot="printer-side-list"
  class={['side-list overflow-y-auto overscroll-contain', className]}
  {@attach openOnChosen}
>
  <ul class="flex flex-col gap-1">
    {#each rows as row (row.id)}
      {@const chosen = row.id === chosenId}
      <li>
        <a
          href={hrefOf(row.id)}
          aria-current={chosen ? 'page' : undefined}
          class={[
            'flex min-h-touch-target items-center gap-2 rounded-sm border px-2 py-2 text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset',
            chosen
              ? 'border-selected bg-card'
              : 'border-transparent hover:bg-accent',
          ]}
        >
          <!-- Decoration here: the link's own words name the printer. -->
          <PrinterIcon
            aria-hidden="true"
            model={row.artwork}
            reported={row.model}
            class="size-10 shrink-0"
          />
          <span class="flex min-w-0 flex-1 flex-col items-start gap-1">
            <span class="max-w-full truncate font-semibold" title={row.name}
              >{row.name}</span
            >
            <SourcePath path={row.source} class="max-w-full" />
            <span class="flex w-full items-center justify-between gap-2">
              <Badge variant={stateBadgeVariant(row.state)}>
                {t(PRINTER_STATE_LABEL_KEY[row.state])}
              </Badge>
              {#if row.jobRunning && row.progress !== null}
                <span class="text-xs text-muted-foreground tabular-nums"
                  >{formatUnit(row.progress, '%')}</span
                >
              {/if}
            </span>
          </span>
        </a>
      </li>
    {/each}
  </ul>
</nav>

<style>
  /* The header's and the phone bar's heights are measured at run time and
     published by the app shell, so they cannot be design tokens. */
  .side-list {
    position: sticky;
    inset-block-start: calc(var(--app-header-height, 0px) + var(--spacing) * 6);
    max-block-size: calc(
      100svh - var(--app-header-height, 0px) -
        var(--app-phone-bar-height, 0px) - var(--spacing) * 12
    );
  }
</style>
