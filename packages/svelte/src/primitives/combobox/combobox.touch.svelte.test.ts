import { afterEach, describe, expect, it } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import Combobox from './combobox.svelte';

afterEach(() => {
  delete document.documentElement.dataset.textSize;
});

// iOS zooms the page when a field under 16px takes focus.
describe('Combobox under a finger', () => {
  it.each(['small', 'normal', 'large'])(
    'types at 16px or more at the %s text size',
    async (size) => {
      if (size !== 'normal') document.documentElement.dataset.textSize = size;
      await render(Combobox, {
        props: {
          items: [{ value: '1', label: 'Shelf A' }],
          value: undefined,
          onPick: () => undefined,
          label: 'Location',
        },
      });

      const field = page.getByRole('combobox', { name: 'Location' }).element();

      expect(
        parseFloat(getComputedStyle(field).fontSize),
      ).toBeGreaterThanOrEqual(16);
    },
  );
});
