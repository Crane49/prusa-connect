import { afterEach, describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import Input from './input.svelte';

afterEach(() => {
  delete document.documentElement.dataset.textSize;
});

// iOS zooms the page when a field under 16px is focused, and keeps the page
// zoomed after the person signs in. A finger gets at least 16px at every text
// size a reader can pick; a pointer keeps the 14px of the control scale.
describe('Input under a finger', () => {
  it.each(['small', 'normal', 'large'])(
    'types at 16px or more at the %s text size',
    async (size) => {
      if (size !== 'normal') document.documentElement.dataset.textSize = size;
      await render(Input, { props: { 'aria-label': 'Printer name' } });

      const field = document.querySelector('[data-slot="input"]');
      if (field === null) throw new Error('no input rendered');

      expect(
        parseFloat(getComputedStyle(field).fontSize),
      ).toBeGreaterThanOrEqual(16);
    },
  );
});
