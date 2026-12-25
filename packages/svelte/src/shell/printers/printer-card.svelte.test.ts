import { describe, expect, it } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import PrinterCard from './printer-card.svelte';
// Not exported from the package: the test reaches for the fixture under
// `src/test`, which `package.json` keeps out of the published files.
import PrinterCardWithEmptyLine from '../../test/printer-card-with-empty-line.svelte';
import PrinterCardWithLine from '../../test/printer-card-with-line.svelte';
import type { PrinterRow } from './types';

const row = (over: Partial<PrinterRow> = {}): PrinterRow => ({
  id: 'p1',
  name: 'MK4S #1234',
  model: 'MK4S',
  artwork: 'mk4s',
  state: 'PRINTING',
  tier: 'normal',
  jobName: 'bracket.bgcode',
  progress: 42,
  nozzle: 215,
  nozzleTarget: 230,
  bed: 60,
  bedTarget: 60,
  chamber: undefined,
  chamberTarget: undefined,
  material: 'PETG',
  statusNote: undefined,
  statusAction: undefined,
  severity: undefined,
  retired: undefined,
  removable: true,
  detailHref: '/printers/p1',
  ...over,
});

const everything = () => true;

const openActions = async (): Promise<string[]> => {
  await page.getByRole('button', { name: 'Actions for MK4S #1234' }).click();
  await expect
    .poll(() => document.body.querySelectorAll('[role="menuitem"]').length)
    .toBeGreaterThan(0);

  return [...document.body.querySelectorAll('[role="menuitem"]')].map((item) =>
    item.textContent.trim(),
  );
};

describe('PrinterCard', () => {
  it('names the printer and links to it', async () => {
    await render(PrinterCard, { props: { row: row(), shows: everything } });

    await expect
      .element(page.getByRole('link', { name: 'MK4S #1234' }))
      .toHaveAttribute('href', '/printers/p1');
  });

  // A Form Studio 1 has no nozzle, bed or filament, so its boxes are resin.
  it('draws a resin printer with its resin, cartridge and layer', async () => {
    const { container } = await render(PrinterCard, {
      props: {
        row: row({
          nozzle: undefined,
          bed: undefined,
          material: undefined,
          resin: {
            material: 'Alpha Grey V1',
            cartridgeLeft: 62,
            layer: 6,
            layerCount: 577,
          },
        }),
        shows: everything,
      },
    });

    await expect.element(page.getByText('Alpha Grey V1')).toBeVisible();
    await expect.element(page.getByText('62%')).toBeVisible();
    await expect.element(page.getByText('6 / 577')).toBeVisible();
    expect(container.textContent).toContain('Resin left in the cartridge');
    expect(container.textContent).not.toContain('Nozzle');
    expect(container.textContent).not.toContain('PETG');
  });

  it('draws a dash for a resin reading the printer did not give', async () => {
    const { container } = await render(PrinterCard, {
      props: { row: row({ resin: {} }), shows: everything },
    });

    expect(
      [...container.querySelectorAll('dd')].map((box) =>
        box.textContent.trim(),
      ),
    ).toEqual(['—', '—', '—']);
  });

  it('names the server below that holds a printer, and none for its own', async () => {
    const screen = await render(PrinterCard, {
      props: {
        row: row({ source: ['brno', 'zabovresky'] }),
        shows: everything,
      },
    });

    await expect.element(screen.getByText('brno › zabovresky')).toBeVisible();
    await expectNoViolations(screen.container);
  });

  // The path gives way first, and the model and the path share a baseline.
  it('keeps the model whole beside a long server path on a narrow card', async () => {
    const screen = await render(PrinterCard, {
      props: {
        row: row({
          name: 'Workshop printer',
          model: 'CORE One',
          source: ['brno', 'zabovresky', 'dilna-sever', 'hala-b'],
        }),
        shows: everything,
      },
    });
    screen.container.style.inlineSize = '15rem';

    const model = screen.getByText('CORE One', { exact: true }).element();
    const path = screen.container.querySelector<HTMLElement>(
      '[data-slot="source-path"] [data-part="source-path-text"]',
    )!;
    await expect.poll(() => path.scrollWidth > path.clientWidth).toBe(true);
    expect(model.scrollWidth).toBeLessThanOrEqual(model.clientWidth);
    expect(
      Math.abs(
        model.getBoundingClientRect().bottom -
          path.getBoundingClientRect().bottom,
      ),
    ).toBeLessThan(1);
  });

  it('draws no server for a printer of this server', async () => {
    const screen = await render(PrinterCard, {
      props: { row: row(), shows: everything },
    });

    expect(
      screen.container.querySelector('[data-slot="source-path"]'),
    ).toBeNull();
  });

  it('says since when a printer that is not reporting was last heard', async () => {
    await render(PrinterCard, {
      props: {
        row: row({
          state: 'OFFLINE',
          tier: 'not-reporting',
          notReportingSince: '2026-12-19T08:30:00.000Z',
        }),
        shows: everything,
      },
    });

    const label = page.getByText('Offline', { exact: true });
    await expect.element(label).toBeVisible();
    expect(label.element().closest('[title]')?.getAttribute('title')).toMatch(
      /^Not reporting since /,
    );
    // A title reaches a pointer only, so a screen reader is told in text.
    await expect
      .element(page.getByText(/^Not reporting since /))
      .toHaveClass('sr-only');
  });

  it('draws the job and how far it has got', async () => {
    await render(PrinterCard, { props: { row: row(), shows: everything } });

    await expect.element(page.getByText('bracket.bgcode')).toBeVisible();
    await expect.element(page.getByText('42%')).toBeVisible();
  });

  // Where the card shows the state, its Idle says there is no job and the
  // line goes; a card without the state says it on the line.
  it('says there is no job rather than leaving the line empty', async () => {
    const idle = row({ jobName: undefined, progress: null, state: 'IDLE' });
    const shown = await render(PrinterCard, {
      props: { row: idle, shows: everything },
    });
    await expect.element(page.getByText('Idle', { exact: true })).toBeVisible();
    await expect.element(page.getByText('No print running')).not.toBeVisible();
    await shown.unmount();

    await render(PrinterCard, {
      props: { row: idle, shows: (field) => field !== 'state' },
    });
    await expect.element(page.getByText('No print running')).toBeVisible();
  });

  it('says a silent printer cannot tell how its print stands', async () => {
    await render(PrinterCard, {
      props: {
        row: row({
          jobName: undefined,
          progress: null,
          nozzle: undefined,
          bed: undefined,
          state: 'OFFLINE',
        }),
        shows: everything,
      },
    });

    await expect
      .element(page.getByText('Print status unavailable'))
      .toBeVisible();
  });

  // A CORE One reports the air inside it. A printer with no chamber gets no
  // box, so its card shows no dash for a reading it never has.
  it('shows the chamber only for a printer that has one', async () => {
    const shown = await render(PrinterCard, {
      props: {
        row: row({ chamber: 38, chamberTarget: 45 }),
        shows: everything,
      },
    });
    await expect.element(page.getByText('Chamber')).toBeInTheDocument();
    expect(shown.container.textContent).toMatch(/38°\s*\/45°/);
    await shown.unmount();

    const { container } = await render(PrinterCard, {
      props: { row: row(), shows: everything },
    });
    expect(container.textContent).not.toContain('Chamber');
  });

  it('drops a field the reader put away', async () => {
    const { container } = await render(PrinterCard, {
      props: { row: row(), shows: (field) => field !== 'job' },
    });

    expect(container.textContent).not.toContain('bracket.bgcode');
  });

  it('tints a card whose printer is broken', async () => {
    const { container } = await render(PrinterCard, {
      props: {
        row: row({ state: 'ERROR', tier: 'critical' }),
        shows: everything,
      },
    });

    const card = container.querySelector('[data-slot="printer-card"]');
    expect(card?.className).toContain('border-destructive');
  });

  it('offers removal of a printer the reader may remove', async () => {
    await render(PrinterCard, { props: { row: row(), shows: everything } });

    expect(await openActions()).toEqual([
      'Pause',
      'Stop print',
      'Remove printer',
    ]);
  });

  it('offers no removal of a printer the reader may not remove', async () => {
    await render(PrinterCard, {
      props: { row: row({ removable: false }), shows: everything },
    });

    expect(await openActions()).toEqual(['Pause', 'Stop print']);
  });

  it('says a server below keeps a printer of it that is removed here', async () => {
    await render(PrinterCard, {
      props: {
        row: row({ state: 'READY', source: ['brno', 'zabovresky'] }),
        shows: everything,
      },
    });

    await openActions();
    await page.getByRole('menuitem', { name: 'Remove printer' }).click();

    await expect
      .element(
        page.getByText('The server brno › zabovresky keeps it', {
          exact: false,
        }),
      )
      .toBeVisible();
  });

  it('offers neither Pause nor Stop for a printer that is ready', async () => {
    await render(PrinterCard, {
      props: { row: row({ state: 'READY' }), shows: everything },
    });

    expect(await openActions()).toEqual(['Remove printer']);
  });

  it('has nothing axe refuses', async () => {
    const { container } = await render(PrinterCard, {
      props: { row: row(), shows: everything },
    });

    await expectNoViolations(container);
  });

  it('draws the line snippet under the status with the row id', async () => {
    await render(PrinterCardWithLine, {
      props: { row: row(), shows: everything },
    });
    await expect
      .element(page.getByTestId('card-line'))
      .toHaveTextContent(row().id);
  });

  // I3: no module registers a line for most cards, and the wrapper must not
  // reserve space until one does.
  it('adds no space when the line snippet has no registrations', async () => {
    const without = await render(PrinterCard, {
      props: { row: row(), shows: everything },
    });
    const withoutHeight = without.container
      .querySelector('[data-slot="printer-card"]')
      ?.getBoundingClientRect().height;

    const withEmpty = await render(PrinterCardWithEmptyLine, {
      props: { row: row(), shows: everything },
    });
    const withEmptyHeight = withEmpty.container
      .querySelector('[data-slot="printer-card"]')
      ?.getBoundingClientRect().height;

    expect(withEmptyHeight).toBe(withoutHeight);
  });
});
