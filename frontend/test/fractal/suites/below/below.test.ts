// The printers of the servers below are printers of hq: its API lists them
// among its own, each with the path of the server that holds it, and its
// Printers page shows them with that path (ADR-20261219-5m2, ADR-20261219-3jt).
//
// The suite runs over a basic tree of its own, trees/basic.ts: hq above brno
// and praha, and zabovresky below brno, with one printer on each server below
// hq. hq has no printer of its own.
import type { Browser } from 'playwright';
import { chromium } from 'playwright';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { type Server, server, SETTLE, signedInPage } from '../../servers.ts';
import { denied } from '../../tree.ts';
import tree from './suite.ts';

let browser: Browser;
let hq: Server;

beforeAll(async () => {
  browser = await chromium.launch();
  hq = await server(tree, 'hq');
});

afterAll(async () => {
  await browser.close();
});

/** The printers hq lists, as serial and the path of the server that holds it. */
const listed = async (source?: string[]): Promise<[string, string][]> => {
  const page = await hq.core.listDevices({
    query: { limit: 100, ...(source ? { source } : {}) },
  });

  return (page.items ?? [])
    .map((device): [string, string] => [
      device.serial,
      (device.source?.path ?? []).join('/'),
    ])
    .sort();
};

const BELOW: [string, string][] = [
  ['BRNO1-0000', 'brno'],
  ['PRAHA1-0000', 'praha'],
  ['ZAB1-0000', 'brno/zabovresky'],
];

describe('the printers of the servers below hq', () => {
  it('are listed by hq once each, under the path of their server', async () => {
    await expect.poll(async () => listed(), SETTLE).toEqual(BELOW);
    expect(await denied(tree)).toEqual([]);
  });

  it('are filtered by a server together with the servers below it', async () => {
    expect(await listed(['brno'])).toEqual([
      ['BRNO1-0000', 'brno'],
      ['ZAB1-0000', 'brno/zabovresky'],
    ]);
    expect(await listed(['local'])).toEqual([]);
  });

  it('show on the Printers page of hq with the path of their server', async () => {
    const page = await signedInPage(browser, hq);
    await page.goto(`${hq.url}/printers`);

    for (const path of ['brno', 'praha', 'brno › zabovresky']) {
      await expect
        .poll(
          async () =>
            page
              .locator('[data-slot="source-path"]', { hasText: path })
              .count(),
          SETTLE,
        )
        .toBeGreaterThan(0);
    }

    await page.screenshot({
      path: 'test-results/fractal/below-hq.png',
      fullPage: true,
    });
    await page.context().close();
  });
});
