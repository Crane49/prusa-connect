// A file crosses the tree over Fractal alone. hq shares a folder, and a person
// on the page of zabovresky, two servers below hq, prints a file from it on a
// printer of zabovresky. zabovresky fetches the file from the port files of
// brno, the server above it, and brno fetches it from the port files of hq.
//
// The router of each site lets a server below open the NATS ports and the
// port files of the server above, and nothing else, so no other way is open
// for the file. The rules for the port files count the bytes they let
// through, so the case reads from them that the whole file came back across
// both borders, and after the case no router may have dropped anything.
import type { Browser } from 'playwright';
import { chromium } from 'playwright';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import {
  type Server,
  server,
  SETTLE,
  signedInPage,
  until,
} from '../../servers.ts';
import { denied, passedThrough } from '../../tree.ts';
import tree from './suite.ts';

/**
 * The file hq shares, in the folder prints of its storage local. It is large
 * beside what the listings of the folders take, so the bytes a router let
 * through say whether the file was among them.
 */
const SHARED = {
  storage: 'local',
  folder: 'prints',
  name: 'cube.gcode',
  bytes: `G28 ; a cube for the workshop\n${'G1 X10 Y10 E0.5\n'.repeat(8192)}`,
} as const;

/** The printer of zabovresky that prints it. */
const PRINTER = 'ZAB1-0000';

let browser: Browser;

beforeAll(async () => {
  browser = await chromium.launch();
});

afterAll(async () => {
  await browser.close();
});

afterEach(async () => {
  expect(await denied(tree)).toEqual([]);
});

/** The names in the folder `SHARED.folder` of hq, as `at` reads it. */
const sharedNames = async (at: Server): Promise<string[]> => {
  const stores = await at.fractal.listFractalStores();
  const store = stores.items.find(
    (one) => one.node === 'hq' && one.instance === SHARED.storage,
  );
  const root = store?.props?.rootHash;
  if (typeof root !== 'string') return [];

  const top = await at.fractal.readFractalStoreListing({
    path: { node: 'hq', instance: SHARED.storage, identity: root },
  });
  const folder = top.entries.find((one) => one.name === SHARED.folder);
  if (folder === undefined) return [];

  const inside = await at.fractal.readFractalStoreListing({
    path: { node: 'hq', instance: SHARED.storage, identity: folder.identity },
  });

  return inside.entries.map((one) => one.name);
};

/** What the printer with this serial reports it is doing, on its own server. */
const stateOf = async (at: Server, serial: string): Promise<unknown> => {
  const devices = await at.core.listDevices();
  const device = (devices.items ?? []).find((one) => one.serial === serial);

  return device?.state['/state'];
};

describe('a file shared over Fractal', () => {
  it('is printed two servers below the one that shares it, and crosses each border over Fractal', async () => {
    const hq = await server(tree, 'hq');
    const zabovresky = await server(tree, 'zabovresky');

    await hq.core.uploadStorageObject({
      path: { storage: SHARED.storage },
      query: { path: `${SHARED.folder}/${SHARED.name}` },
      body: SHARED.bytes,
    });
    await hq.fractal.shareFractalFolder({
      path: { storage: SHARED.storage, path: SHARED.folder },
    });

    // The page reads the shared folders once, when it opens.
    await until(
      `zabovresky reads ${SHARED.name} in the folder hq shares`,
      () => sharedNames(zabovresky),
      (names) => names.includes(SHARED.name),
    );

    const fromHq = await passedThrough(tree, 'hq', 'brno-files-up');
    const fromBrno = await passedThrough(tree, 'brno', 'zabovresky-files-up');

    // The step under test, the way a person does it.
    const page = await signedInPage(browser, zabovresky);
    await page.goto(`${zabovresky.url}/storage`);
    await page
      .getByRole('button', { name: SHARED.folder, exact: true })
      .click();
    await page
      .getByRole('button', { name: `Print ${SHARED.name}`, exact: true })
      .click();
    const dialog = page.getByRole('dialog');
    await dialog
      .getByRole('group', { name: 'Printers' })
      .getByRole('checkbox')
      .check();
    await dialog.getByRole('button', { name: 'Print', exact: true }).click();
    await page.getByText('Sent to 1 printer').waitFor({ timeout: 30_000 });
    await page.context().close();

    await expect
      .poll(async () => stateOf(zabovresky, PRINTER), SETTLE)
      .toBe('PRINTING');

    // brno fetched the file from hq, and zabovresky from brno, each over the
    // port files of the server above.
    const size = new TextEncoder().encode(SHARED.bytes).length;
    expect(
      (await passedThrough(tree, 'hq', 'brno-files-up')).back - fromHq.back,
    ).toBeGreaterThanOrEqual(size);
    expect(
      (await passedThrough(tree, 'brno', 'zabovresky-files-up')).back -
        fromBrno.back,
    ).toBeGreaterThanOrEqual(size);
  });
});
