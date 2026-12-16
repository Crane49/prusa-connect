import { afterEach, describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import Textarea from './textarea.svelte';

afterEach(() => {
  delete document.documentElement.dataset.textSize;
});

// iOS zooms the page when a field under 16px is focused. A finger gets at
// least 16px at every text size a reader can pick.
describe('Textarea under a finger', () => {
  it.each(['small', 'normal', 'large'])(
    'types at 16px or more at the %s text size',
    async (size) => {
      if (size !== 'normal') document.documentElement.dataset.textSize = size;
      await render(Textarea, { props: { 'aria-label': 'Printer notes' } });

      const field = document.querySelector('[data-slot="textarea"]');
      if (field === null) throw new Error('no textarea rendered');

      expect(
        parseFloat(getComputedStyle(field).fontSize),
      ).toBeGreaterThanOrEqual(16);
    },
  );
});
