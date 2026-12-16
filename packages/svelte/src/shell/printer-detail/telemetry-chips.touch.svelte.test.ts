import { describe, expect, it, onTestFinished, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { fakeDevice } from '../../test/fakes';
import FilamentPickerShape from '../../test/filament-picker-shape.svelte';
import { openSurface } from '../../test/open-surface';
import type { TelemetrySource } from './types';

const silent: TelemetrySource = {
  value: () => undefined,
  points: () => [],
};

/** A head that holds PLA, on a printer that changes filament by type. */
const loaded = {
  ...fakeDevice('printer-1', 'COREONE'),
  capabilities: [
    'core.command.load_filament',
    'core.command.load_filament#filament',
    'core.command.unload_filament',
    'core.command.change_filament',
    'core.command.change_filament#filament',
  ],
  state: {
    '/state': 'IDLE',
    '/tools/0/material_package_instance/package/material/abbreviation': 'PLA',
  },
};

/** Whether the element, scrolled into view, is what a finger lands on. */
const reached = (element: Element): boolean => {
  element.scrollIntoView({ block: 'nearest' });
  const box = element.getBoundingClientRect();
  const hit = document.elementFromPoint(
    box.left + box.width / 2,
    box.top + box.height / 2,
  );

  return hit !== null && element.contains(hit);
};

describe('TelemetryChips on a phone', () => {
  // The menu's title, its hint and its two buttons stand around the picker,
  // and a phone has no room for all of it. The chips of a printer's page lie
  // under its picture and its name, so the menu opens a third of the way down.
  it('scrolls the Filament menu, so the picker keeps its list and no button lies over another', async () => {
    await page.viewport(390, 844);
    const above = document.createElement('div');
    above.style.blockSize = '245px';
    document.body.prepend(above);
    onTestFinished(async () => {
      above.remove();
      await page.viewport(414, 896);
    });
    await render(FilamentPickerShape, {
      props: {
        telemetry: silent,
        device: loaded,
        commands: { onCommand: vi.fn() },
      },
    });

    await page.getByRole('button', { name: 'Material Load / unload' }).click();
    const surface = await openSurface();
    const menu = surface.element();
    const list = menu.querySelector('[data-part="picker-list"]');
    const button = (name: string) =>
      surface.getByRole('button', { name, exact: true }).element();
    /** The rows of the list that are whole inside the menu, unscrolled. */
    const rowsSeen = (): number => {
      const frame = menu.getBoundingClientRect();
      const within = list?.getBoundingClientRect();

      return [...(list?.children ?? [])].filter((row) => {
        const box = row.getBoundingClientRect();

        return (
          within !== undefined &&
          box.top >= within.top &&
          box.bottom <= Math.min(within.bottom, frame.bottom)
        );
      }).length;
    };

    await expect.poll(rowsSeen).toBeGreaterThanOrEqual(3);

    await surface.getByRole('button', { name: 'Material 2' }).click();
    await expect
      .element(surface.getByText('Material 2 is picked'))
      .toBeInTheDocument();

    // The picker's own buttons end above the menu's Unload.
    expect(
      button('Change to the pick').getBoundingClientRect().bottom,
    ).toBeLessThanOrEqual(
      button('Unload filament').getBoundingClientRect().top,
    );
    // A script scrolls a box that clips what overflows it, and a finger does
    // not, so the menu has to say that it scrolls.
    expect(menu.scrollHeight).toBeGreaterThan(menu.clientHeight);
    expect(getComputedStyle(menu).overflowY).toBe('auto');
    for (const name of [
      'Let the printer pick',
      'Material 1',
      'Material 5',
      'Cancel the pick',
      'Change to the pick',
      'Unload filament',
    ]) {
      expect(reached(button(name)), name).toBe(true);
    }
  });
});
