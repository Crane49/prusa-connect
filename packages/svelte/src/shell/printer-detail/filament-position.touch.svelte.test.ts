import { afterEach, describe, expect, it } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import FilamentPosition from './filament-position.svelte';

afterEach(() => {
  delete document.documentElement.dataset.textSize;
});

// iOS zooms the page when a field under 16px takes focus. The picker draws
// its own native fields, so each one is read here.
describe('Filament picker under a finger', () => {
  it.each(['small', 'normal', 'large'])(
    'types at 16px or more in the search, the material and the brand at the %s text size',
    async (textSize) => {
      if (textSize !== 'normal') {
        document.documentElement.dataset.textSize = textSize;
      }
      await render(FilamentPosition, {
        props: {
          deviceId: 'p0',
          toolId: '0',
          position: 'Extruder',
          reported: 'PLA',
        },
      });
      await page.getByRole('button').first().click();

      const size = (el: Element): number =>
        parseFloat(getComputedStyle(el).fontSize);
      const search = page.getByRole('searchbox').element();
      const material = document.querySelector('select');
      const brand = document.querySelector('input[list]');
      if (material === null || brand === null) throw new Error('no picker');

      expect(size(search)).toBeGreaterThanOrEqual(16);
      expect(size(material)).toBeGreaterThanOrEqual(16);
      expect(size(brand)).toBeGreaterThanOrEqual(16);
    },
  );
});
