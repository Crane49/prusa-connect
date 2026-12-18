// The stacked shape names an installed module with a link to its detail page.
import { describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import type { ResourceInstance } from '@prusa/connect-ui/data';

import type { ModuleCatalogue } from '../../stores/module-catalogue.svelte';
import type { ExtensionRow } from '../rows';
import ExtensionsListing from './extensions-listing.svelte';

const rowOf = (installed: boolean, summary = ''): ExtensionRow =>
  ({
    key: installed ? 'github.com/acme/spools' : 'github.com/acme/other',
    module: installed ? 'github.com/acme/spools' : 'github.com/acme/other',
    namespace: installed ? 'com.github.aux.acme.spools' : undefined,
    title: installed ? 'Spools' : 'Other',
    summary,
    author: '',
    source: 'local',
    state: installed ? 'installed' : 'available',
    version: '1.0.0',
    platforms: [],
    permissions: [],
    pages: [],
    instance: installed
      ? ({
          kind: 'asset',
          name: 'spools',
          namespace: 'com.github.aux.acme.spools',
          enabled: true,
          source: 'overlay',
          module: { asked: {} },
          status: { state: 'ready' },
        } as unknown as ResourceInstance)
      : undefined,
  }) as unknown as ExtensionRow;

const catalogue = {
  mayConfigure: () => true,
  acting: undefined,
  writing: undefined,
} as unknown as ModuleCatalogue;

describe('the stacked extensions listing', () => {
  it('links an installed row title to its detail page and leaves an available one plain', async () => {
    await render(ExtensionsListing, {
      props: {
        rows: [rowOf(true), rowOf(false)],
        view: 'rows',
        catalogue,
        shows: () => true,
        go: vi.fn(),
        ask: vi.fn(),
      },
    });

    await expect
      .element(page.getByRole('link', { name: 'Spools' }))
      .toHaveAttribute(
        'href',
        expect.stringContaining('com.github.aux.acme.spools'),
      );
    await expect
      .element(page.getByRole('link', { name: 'Other' }))
      .not.toBeInTheDocument();
  });

  // A phone shows the rows, and a description is a sentence, so a row shows
  // all of it. Cut to one line it ended in an ellipsis that nothing opened.
  it('shows the whole description of a row on a phone', async () => {
    const summary =
      'Lets PrusaSlicer 2.4 and later send sliced files straight to this server and shows every printer in the list.';
    await page.viewport(390, 844);
    await render(ExtensionsListing, {
      props: {
        rows: [rowOf(true, summary), rowOf(false, summary)],
        view: 'rows',
        catalogue,
        shows: () => true,
        go: vi.fn(),
        ask: vi.fn(),
      },
    });

    const shown = page.getByText(summary).elements();
    expect(shown).toHaveLength(2);
    for (const text of shown) {
      const row = text.closest('[data-slot="data-row"]')!;
      // Nothing between the text and its row may cut it, on either axis.
      for (
        let box: HTMLElement | null = text as HTMLElement;
        box !== null && box !== row.parentElement;
        box = box.parentElement
      ) {
        expect(box.scrollWidth, box.className).toBeLessThanOrEqual(
          box.clientWidth,
        );
        expect(box.scrollHeight, box.className).toBeLessThanOrEqual(
          box.clientHeight + 1,
        );
      }
    }
    expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(
      window.innerWidth,
    );
    // The description stays out of the link's name.
    await expect
      .element(page.getByRole('link', { name: 'Spools', exact: true }))
      .toBeInTheDocument();
  });
});
