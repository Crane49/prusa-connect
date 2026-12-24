import { beforeEach, describe, expect, it, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { cleanup, render } from 'vitest-browser-svelte';

import {
  devicesOf,
  LARGE_LINK,
  largeNodes,
  linkOf,
  nodeOf,
  NODES,
  NOW,
} from '../../../test/fractal-samples';
import { networkOf } from './network';
import NetworkMap from './network-map.svelte';
import { NetworkView } from './network-view.svelte';
import { printersByServerOf } from './printers';

const draw = async (network = networkOf(linkOf(), NODES), complete = true) => {
  const view = new NetworkView();
  const onOpenGroup = vi.fn();
  const { rerender } = await render(NetworkMap, {
    props: {
      network,
      view,
      printers: printersByServerOf(devicesOf(NODES)),
      now: NOW,
      complete,
      onOpenGroup,
    },
  });

  return { view, onOpenGroup, rerender };
};

/** A top server that lost every one of 400 servers directly below. */
const LOST = networkOf(
  linkOf({
    node_id: 'hq',
    node_path: 'hq',
    uplink: { state: 'not_configured' },
    nodes: Array.from({ length: 400 }, (_, at) =>
      nodeOf(`lost-${String(at)}`, {
        path: `hq/lost-${String(at)}`,
        alive: false,
      }),
    ),
  }),
  undefined,
);

const card = (name: RegExp) => page.getByRole('button', { name });
const cards = (): (string | null)[] =>
  [...document.querySelectorAll('[data-node]')].map((one) =>
    one.getAttribute('data-node'),
  );
const lineTo = (key: string): string | null | undefined =>
  document
    .querySelector(`[data-edge="${CSS.escape(key)}"]`)
    ?.getAttribute('data-state');

describe('NetworkMap', () => {
  beforeEach(async () => {
    await page.viewport(1280, 900);
  });

  // ADR-20261222-ayn rule 16.
  it('names each server with its connection and printers by state', async () => {
    await draw();

    await expect
      .element(card(/^brno, This server/))
      .toHaveAttribute('aria-current', 'true');
    await expect
      .element(card(/^workshop, Connection lost · 42 minutes ago/))
      .toHaveAccessibleName(/1 printer, 1 not reporting$/);
    await expect
      .element(card(/^lab, Connected, 1 connection lost/))
      .toHaveAccessibleName(
        /3 printers, 1 printing, 1 ready, 1 not reporting$/,
      );
  });

  // Rule 14.
  it('draws the line to each server in the state of its connection', async () => {
    await draw();
    await expect.element(card(/^lab,/)).toBeVisible();

    expect(lineTo('lab')).toBe('connected');
    expect(lineTo('workshop')).toBe('lost');
    expect(lineTo('zlin')).toBe('waiting');
    expect(lineTo('lab/shelf')).toBe('lost');
    await expect
      .element(page.getByRole('list', { name: 'What the lines mean' }))
      .toMatchTextContent(
        /Connected.*Connection lost.*Waiting for approval.*State not known/s,
      );
  });

  it('explains the line of a removed server while one is on the map', async () => {
    const legend = page.getByRole('list', { name: 'What the lines mean' });
    await draw();
    await expect.element(legend).toBeVisible();
    await expect
      .element(legend.getByText('Removed', { exact: true }))
      .not.toBeInTheDocument();
    cleanup();

    await draw(
      networkOf(
        linkOf({
          nodes: [
            nodeOf('lab'),
            nodeOf('plzen', { admission: 'revoked', alive: false }),
          ],
        }),
        undefined,
      ),
    );
    await expect
      .element(legend.getByText('Removed', { exact: true }))
      .toBeVisible();
  });

  it('counts a removed server as removed and not as one below', async () => {
    const gone = nodeOf('plzen', { admission: 'revoked', alive: false });
    await draw(networkOf(linkOf({ nodes: [nodeOf('lab'), gone] }), undefined));
    await expect.element(card(/^1 server below brno/)).toBeVisible();
    cleanup();

    await draw(networkOf(linkOf({ nodes: [gone] }), undefined));
    await expect.element(card(/^1 removed server below brno/)).toBeVisible();
  });

  // Rule 13.
  it('keeps every server in its place when a person selects one', async () => {
    const { view } = await draw();
    await expect.element(card(/^workshop,/)).toBeVisible();
    const before = cards();
    const place = card(/^lab,/).element().getBoundingClientRect();

    await card(/^workshop,/).click();

    expect(view.selected).toBe('workshop');
    expect(view.detail).toBe(true);
    await expect
      .element(card(/^workshop,/))
      .toHaveAttribute('aria-current', 'true');
    expect(cards()).toEqual(before);
    expect(card(/^lab,/).element().getBoundingClientRect()).toEqual(place);
  });

  it('opens and closes what is below a server', async () => {
    const { view } = await draw();
    const below = card(/^2 servers below lab/);
    // The branch holds a lost connection, so it starts open.
    await expect.element(below).toHaveAttribute('aria-expanded', 'true');

    await below.click();

    await expect.element(below).toHaveAttribute('aria-expanded', 'false');
    await expect.element(card(/^shelf,/)).not.toBeInTheDocument();
    expect(view.selected).toBe('.');

    await page.getByRole('button', { name: 'Expand all' }).click();
    await expect.element(card(/^shelf,/)).toBeInTheDocument();
  });

  it('is larger and smaller by its buttons', async () => {
    await draw();
    await page.getByRole('button', { name: /now at/ }).click();
    await page.getByRole('button', { name: 'Zoom out' }).click();
    const size = page.getByRole('button', { name: /now at 90/ });
    await expect.element(size).toBeVisible();

    await size.click();

    await expect
      .element(page.getByRole('button', { name: /now at 100/ }))
      .toBeVisible();
  });

  it('fits the whole map when a person asks, and less than it chose itself', async () => {
    await page.viewport(640, 900);
    await draw();
    const canvas = page
      .getByRole('group', { name: 'Map of the network' })
      .element();
    const zoom = page.getByRole('button', { name: /now at/ });
    await page.getByRole('button', { name: 'Expand all' }).click();
    await page.getByRole('button', { name: 'Fit', exact: true }).click();

    await expect
      .poll(() => canvas.scrollWidth <= canvas.clientWidth)
      .toBe(true);
    await expect
      .poll(() => canvas.scrollHeight <= canvas.clientHeight)
      .toBe(true);
    await expect.element(zoom).toHaveAccessibleName(/now at [4-6]0/);
  });

  it('fits again once the servers further below are read', async () => {
    await page.viewport(1000, 900);
    const wide = networkOf(
      linkOf({
        nodes: Array.from({ length: 5 }, (_, at) => nodeOf(`s${String(at)}`)),
      }),
      undefined,
    );
    const { rerender } = await draw(
      networkOf(linkOf({ nodes: [nodeOf('s0')] }), undefined),
      false,
    );
    const zoom = page.getByRole('button', { name: /now at/ });
    await expect.element(zoom).toHaveAccessibleName(/now at 100/);

    await rerender({ network: wide, complete: true });
    await expect.element(zoom).toHaveAccessibleName(/now at 70/);

    await rerender({
      network: networkOf(linkOf({ nodes: [nodeOf('s0')] }), undefined),
    });
    await expect.element(zoom).toHaveAccessibleName(/now at 70/);
  });

  it('shows only the servers with a problem and the way to them', async () => {
    const { view } = await draw();
    view.narrow({ problems: true });

    await expect.element(card(/^desk,/)).not.toBeInTheDocument();
    expect(new Set(cards())).toEqual(
      new Set(['.', 'anchor', 'lab', 'lab/shelf', 'workshop', 'zlin']),
    );
  });

  it('says so when no server has a problem', async () => {
    const { view } = await draw(
      networkOf(linkOf({ nodes: [nodeOf('lab')] }), undefined),
    );
    view.narrow({ problems: true });

    await expect
      .element(page.getByText(/^Every connection works/))
      .toBeVisible();
    await page.getByRole('button', { name: /clear/i }).first().click();
    await expect.element(card(/^lab,/)).toBeVisible();
  });

  it('is walked with the keyboard, with one card in the tab order', async () => {
    const { view } = await draw();
    const stops = () => document.querySelectorAll('[data-node][tabindex="0"]');

    card(/^brno,/)
      .element()
      .focus();
    await userEvent.keyboard('{ArrowDown}');
    await expect.element(card(/^lab,/)).toHaveFocus();
    expect(stops()).toHaveLength(1);
    await userEvent.keyboard('{ArrowRight}');
    await expect.element(card(/^workshop,/)).toHaveFocus();

    await userEvent.keyboard('{Enter}');
    expect(view.selected).toBe('workshop');
    await userEvent.keyboard('{Escape}');
    expect(view.detail).toBe(false);
    await expect.element(card(/^workshop,/)).toHaveFocus();
  });

  // Alt+Left, for one, goes a page back.
  it.each([
    '{Alt>}{ArrowDown}{/Alt}',
    '{Control>}{End}{/Control}',
    '{Meta>}{ArrowRight}{/Meta}',
  ])('leaves %s to the browser', async (keys) => {
    await draw();
    card(/^brno,/)
      .element()
      .focus();
    await userEvent.keyboard(keys);

    await expect.element(card(/^brno,/)).toHaveFocus();
  });

  // Rule 15 with svelte-testing.md: every lost server has a card, and only
  // the cards near the visible part are in the DOM.
  it('draws 400 lost servers a screen at a time', async () => {
    const { view } = await draw(LOST);
    const lines = () => document.querySelectorAll('[data-edge]').length;
    const drawnFew = () => {
      expect(cards().length).toBeLessThan(40);
      expect(lines()).toBeLessThan(40);
    };
    await expect.element(card(/^lost-0,/)).toBeInTheDocument();
    drawnFew();

    const scroller = page
      .getByRole('group', { name: 'Map of the network' })
      .element();
    expect(scroller.scrollHeight).toBeGreaterThan(20_000);
    scroller.scrollTop = scroller.scrollHeight / 2;
    await expect.element(card(/^lost-200,/)).toBeInTheDocument();
    await expect.element(card(/^lost-0,/)).not.toBeInTheDocument();
    // The one card in the tab order stays, wherever a person scrolled to.
    await expect.element(card(/^hq, This server/)).toBeInTheDocument();
    drawnFew();

    card(/^hq, This server/)
      .element()
      .focus();
    await userEvent.keyboard('{End}');
    await expect.element(card(/^lost-399,/)).toHaveFocus();
    await expect.element(card(/^lost-399,/)).toBeInViewport();
    drawnFew();
    await userEvent.keyboard('{Enter}');
    expect(view.selected).toBe('lost-399');
  });

  // Rules 14 and 15.
  it('hands the server of an opened group to the page', async () => {
    const { onOpenGroup } = await draw(networkOf(LARGE_LINK, largeNodes(40)));
    await card(/^20 servers below praha/).click();

    await card(/^20 servers, Connected/).click();

    expect(onOpenGroup).toHaveBeenCalledWith('praha');
  });
});
