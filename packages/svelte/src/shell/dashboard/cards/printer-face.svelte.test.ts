import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import { fakeDevice } from '../../../test/fakes';
import { dashboardContextOver, fakeCore } from '../fixtures';
import TileStory from '../tile-story.svelte';
import PrinterTile from './printer-tile.svelte';

describe('PrinterFace', () => {
  // On a narrow tile the server path gives way first, and the model and the
  // path share a baseline.
  it('keeps the model whole beside a long server path on a narrow tile', async () => {
    const { context } = dashboardContextOver(fakeCore().client, [
      {
        ...fakeDevice('remote', 'Workshop printer'),
        model: 'CORE One',
        source: {
          module: 'fractal',
          path: ['brno', 'zabovresky', 'dilna-sever', 'hala-b'],
        },
        state: { '/state': 'IDLE' },
      },
    ]);
    const screen = await render(TileStory, {
      props: {
        context,
        tile: PrinterTile,
        type: 'printer',
        config: { device: 'remote' },
      },
    });
    screen.container.style.inlineSize = '13rem';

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
});
