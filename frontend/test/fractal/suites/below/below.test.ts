// The printers of the servers below are printers of hq: its API lists them
// among its own, each with the path of the server that holds it, and its
// Printers page shows them with that path. A printer retired below, or under a
// server whose admission hq takes away, leaves hq (ADR-20261219-5m2,
// ADR-20261219-3jt).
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
let brno: Server;
let zabovresky: Server;

beforeAll(async () => {
  browser = await chromium.launch();
  hq = await server(tree, 'hq');
  brno = await server(tree, 'brno');
  zabovresky = await server(tree, 'zabovresky');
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

/** The id the server `at` has for the printer with this serial number. */
const idOn = async (at: Server, serial: string): Promise<string> => {
  const page = await at.core.listDevices({ query: { limit: 100 } });
  const id = (page.items ?? []).find((one) => one.serial === serial)?.id;
  if (id === undefined) throw new Error(`${at.name} lists no ${serial}`);

  return id;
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

  it('list the files of their storages on hq, once their server lets hq operate them', async () => {
    // brno lists a folder to hq only when hq may operate the printer.
    const onBrno = await idOn(brno, 'BRNO1-0000');
    await brno.core.writeGrant({
      path: { object_type: 'device', object_id: onBrno },
      body: { relation: 'operator', subject: 'node:hq' },
    });

    const onHq = await idOn(hq, 'BRNO1-0000');
    await expect
      .poll(async () => {
        const storages = await hq.core.listDeviceStorages({
          path: { device_id: onHq },
        });

        return (storages.items ?? []).map((one) => one.name);
      }, SETTLE)
      .toEqual(['usb']);

    // The simulator holds examples/benchy.bgcode on its USB drive. hq keeps
    // the first listing it reads of the folder, and reads it again when the
    // store of the printer changes below.
    await expect
      .poll(async () => {
        const listing = await hq.core.listDeviceFiles({
          path: { device_id: onHq },
          query: { path: 'usb/examples' },
        });

        return (listing.items ?? []).map((one) => one.path);
      }, SETTLE)
      .toEqual(['usb/examples/benchy.bgcode']);
  });

  it('record a print hq starts and stops with its file and how it ended', async () => {
    // hq may operate the printer since the case above.
    const onHq = await idOn(hq, 'BRNO1-0000');
    const send = (verb: string, args?: Record<string, string>) =>
      hq.core.sendDeviceCommand({
        path: { device_id: onHq },
        body: { verb, key: crypto.randomUUID(), ...(args ? { args } : {}) },
      });

    await send('core.command.set_printer_ready');
    await expect
      .poll(
        async () =>
          (await hq.core.getDevice({ path: { device_id: onHq } })).state[
            '/state'
          ],
        SETTLE,
      )
      .toBe('READY');

    // hq records a print it sees running under its number, and the job has
    // an id once the row is written. A print stopped before then reaches hq
    // only as ended, and hq opens no row for it.
    await send('core.command.start_print', { path: '/usb/tangle.bgcode' });
    await expect
      .poll(async () => {
        const { job } = await hq.core.getDevice({ path: { device_id: onHq } });

        return [job?.path, job?.running, Boolean(job?.id)];
      }, SETTLE)
      .toEqual(['/usb/tangle.bgcode', true, true]);

    await send('core.command.stop_print');
    await expect
      .poll(async () => {
        const page = await hq.core.listJobs({ query: { limit: 1 } });
        const job = page.items?.[0];

        return [job?.display_name, job?.outcome, job?.state];
      }, SETTLE)
      .toEqual(['tangle.bgcode', 'cancelled', 'STOPPED']);
  });

  // The cases below take printers away, so they run last.
  it('leave hq when the server that holds one retires it', async () => {
    await zabovresky.core.retireDevice({
      path: { device_id: await idOn(zabovresky, 'ZAB1-0000') },
    });

    await expect
      .poll(async () => listed(), SETTLE)
      .toEqual([
        ['BRNO1-0000', 'brno'],
        ['PRAHA1-0000', 'praha'],
      ]);
  });

  it('leave hq when hq takes the admission of their server away', async () => {
    await hq.core.revokeLinkNode({ path: { name: 'fractal', id: 'praha' } });

    await expect
      .poll(async () => listed(), SETTLE)
      .toEqual([['BRNO1-0000', 'brno']]);
    expect(await denied(tree)).toEqual([]);
  });
});
