import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import SourcePath from './source-path.svelte';

describe('SourcePath', () => {
  it('joins the servers from this one down', async () => {
    const screen = await render(SourcePath, {
      path: ['brno', 'zabovresky'],
    });
    const line = screen.container.querySelector('[data-slot="source-path"]');

    expect(line?.textContent.trim()).toBe('Server brno › zabovresky');
    expect(line?.getAttribute('title')).toBe(
      'A printer of the server brno › zabovresky',
    );
    await expectNoViolations(screen.container);
  });

  it.each([[undefined], [null], [[]]])(
    'draws nothing for a printer of this server (%j)',
    async (path) => {
      const screen = await render(SourcePath, { path });

      expect(
        screen.container.querySelector('[data-slot="source-path"]'),
      ).toBeNull();
    },
  );

  it('names the servers to a screen reader', async () => {
    const screen = await render(SourcePath, { path: ['brno'] });

    await expect
      .element(screen.getByText('Server', { exact: true }))
      .toHaveClass('sr-only');
  });
});
