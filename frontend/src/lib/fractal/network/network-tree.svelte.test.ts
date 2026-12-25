import { beforeEach, describe, expect, it } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import {
  LARGE_LINK,
  largeNodes,
  linkOf,
  nodeOf,
  NODES,
  NOW,
} from '../../../test/fractal-samples';
import { networkOf } from './network';
import NetworkTree from './network-tree.svelte';
import { NetworkView } from './network-view.svelte';

const draw = async (network = networkOf(linkOf(), NODES)) => {
  const view = new NetworkView();
  await render(NetworkTree, {
    props: { network, view, printers: undefined, now: NOW },
  });

  return view;
};

const row = (name: string | RegExp) => page.getByRole('treeitem', { name });
const keys = (): (string | null)[] =>
  page
    .getByRole('treeitem')
    .elements()
    .map((one) => one.getAttribute('data-server'));

describe('NetworkTree', () => {
  // Wide enough for the filter to stand beside the search.
  beforeEach(async () => {
    await page.viewport(1000, 800);
  });

  it('opens with this server and the ones directly below it', async () => {
    await draw();

    await expect.element(row(/^hq/)).toHaveAttribute('aria-level', '1');
    expect(keys()).toEqual(['..', '.', 'lab', 'workshop', 'zlin']);
    await expect.element(row(/^lab/)).toHaveAttribute('aria-expanded', 'false');
    await expect.element(row(/^brno/)).toHaveAttribute('aria-selected', 'true');
  });

  // ADR-20261222-ayn rules 9 to 11.
  it('says on a closed row what is wrong under it', async () => {
    await draw();

    await expect.element(row(/^lab/)).toMatchTextContent(/1 connection lost/);
    await expect
      .element(row(/^lab/))
      .toMatchTextContent(/2 servers · 3 printers/);
    await expect
      .element(row(/^workshop/))
      .toMatchTextContent(/Last contact 42 minutes ago/);
    await expect
      .element(row(/^zlin/))
      .toMatchTextContent(/Waiting for approval/);
  });

  it('is walked with the keyboard, with one row in the tab order', async () => {
    const view = await draw();
    const stops = () =>
      page
        .getByRole('treeitem')
        .elements()
        .filter((one) => one.getAttribute('tabindex') === '0').length;

    row(/^brno/).element().focus();
    await userEvent.keyboard('{ArrowDown}');
    await expect.element(row(/^lab/)).toHaveFocus();
    expect(stops()).toBe(1);

    await userEvent.keyboard('{ArrowRight}{ArrowRight}');
    await expect.element(row(/^desk/)).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    expect(view.selected).toBe('lab/desk');

    await userEvent.keyboard('{ArrowLeft}');
    await expect.element(row(/^lab/)).toHaveFocus();
    await userEvent.keyboard('{ArrowLeft}');
    await expect.element(row(/^desk/)).not.toBeInTheDocument();

    await userEvent.keyboard('{End}');
    await expect.element(row(/^zlin/)).toHaveFocus();
    await userEvent.keyboard('{Home}');
    await expect.element(row(/^hq/)).toHaveFocus();
  });

  it('opens a row from its chevron without selecting it', async () => {
    const view = await draw();
    const chevron = row(/^lab/).element().querySelector('[data-part="toggle"]');
    // WCAG 2.5.8, whatever the density of the page is.
    expect(chevron?.getBoundingClientRect().width).toBeGreaterThanOrEqual(24);
    expect(chevron?.getBoundingClientRect().height).toBeGreaterThanOrEqual(24);
    if (!(chevron instanceof HTMLElement)) throw new Error('no chevron');

    chevron.click();

    await expect.element(row(/^desk/)).toBeVisible();
    expect(view.selected).toBe('.');
  });

  it('leaves the shortcuts of the browser alone', async () => {
    const view = await draw();
    row(/^brno/).element().focus();

    for (const key of ['Alt', 'Control', 'Meta']) {
      const event = new KeyboardEvent('keydown', {
        key: 'ArrowLeft',
        [`${key === 'Control' ? 'ctrl' : key.toLowerCase()}Key`]: true,
        bubbles: true,
        cancelable: true,
      });
      row(/^brno/).element().dispatchEvent(event);
      expect(event.defaultPrevented).toBe(false);
    }

    expect(view.open.has('.')).toBe(true);
  });

  // Rule 12.
  it('leaves only the servers with a problem', async () => {
    const view = await draw();
    view.narrow({ problems: true });

    await expect.element(row(/^shelf/)).toBeVisible();
    expect(keys()).toEqual(['lab/shelf', 'workshop', 'zlin']);
  });

  it('finds a server by its place and offers a way back', async () => {
    await draw();
    const search = page.getByRole('searchbox', { name: 'Search servers' });
    await search.fill('desk');
    await expect
      .element(row(/^desk/))
      .toMatchTextContent(/hq\/brno\/lab\/desk/);

    await search.fill('nothing like it');
    await expect.element(page.getByText('No server matches')).toBeVisible();
    await page.getByRole('button', { name: /clear/i }).first().click();
    await expect.element(row(/^lab/)).toBeVisible();
  });

  it('draws no row for the four hundred servers under closed ones', async () => {
    await draw(networkOf(LARGE_LINK, largeNodes()));

    await expect.element(row(/^praha/)).toMatchTextContent(/200 servers/);
    expect(keys()).toEqual(['.', 'brno', 'praha']);
  });

  describe('with four hundred servers directly below', () => {
    const drawHeadOffice = () =>
      draw(
        networkOf(
          linkOf({
            nodes: Array.from({ length: 400 }, (_, at) =>
              nodeOf(`site-${String(at + 1)}`),
            ),
          }),
          undefined,
        ),
      );
    const focused = () => document.activeElement?.getAttribute('data-server');

    it('holds only the rows near the visible ones in the page', async () => {
      await drawHeadOffice();
      const tree = page.getByRole('tree').element();
      await expect.element(row(/^site-1\b/)).toBeVisible();

      expect(keys().length).toBeLessThan(60);
      // The scrollbar speaks for every row.
      expect(tree.scrollHeight).toBeGreaterThan(400 * 44);
      await expect
        .element(row(/^site-3\b/))
        .toHaveAttribute('aria-setsize', '400');
      await expect
        .element(row(/^site-3\b/))
        .toHaveAttribute('aria-posinset', '3');

      tree.scrollTop = tree.scrollHeight / 2;
      await expect.element(row(/^site-200\b/)).toBeInTheDocument();
      expect(keys()).not.toContain('site-1');
      expect(keys().length).toBeLessThan(60);
    });

    it('draws no more rows while the pane around it is hidden', async () => {
      await drawHeadOffice();
      await expect.element(row(/^site-1\b/)).toBeVisible();
      const tree = page.getByRole('tree').element();
      const drawn = () => tree.querySelectorAll('[role="treeitem"]').length;

      document.body.style.display = 'none';
      await new Promise((done) => setTimeout(done, 200));
      const hidden = drawn();
      document.body.style.display = '';

      expect(hidden).toBeLessThan(60);
      await expect.element(row(/^site-1\b/)).toBeVisible();
    });

    it('is walked with the keyboard to rows that were not drawn', async () => {
      await drawHeadOffice();
      row(/^brno/).element().focus();

      await userEvent.keyboard('{End}');
      await expect.poll(focused).toBe('site-400');
      await expect.element(row(/^site-400\b/)).toBeInViewport();

      await userEvent.keyboard('{ArrowUp}{ArrowUp}');
      await expect.poll(focused).toBe('site-398');

      await userEvent.keyboard('{Home}{ArrowDown}{ArrowDown}');
      await expect.poll(focused).toBe('site-1');
      await expect.element(row(/^site-1\b/)).toBeInViewport();
    });

    it('keeps the focus on a row that scrolls out of sight', async () => {
      await drawHeadOffice();
      row(/^brno/).element().focus();
      await userEvent.keyboard('{ArrowDown}');
      const tree = page.getByRole('tree').element();

      tree.scrollTop = tree.scrollHeight;
      await expect.element(row(/^site-400\b/)).toBeInTheDocument();
      expect(focused()).toBe('site-1');

      await userEvent.keyboard('{ArrowDown}');
      await expect.poll(focused).toBe('site-2');
      await expect.element(row(/^site-2\b/)).toBeInViewport();
    });
  });
});
