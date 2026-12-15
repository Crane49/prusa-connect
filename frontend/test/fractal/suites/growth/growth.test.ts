// The Fractal tree grows: a printer is added to a server below hq, and a new
// server joins below praha. Each case reads what hq, at the top, learns of it.
//
// The suite runs over a basic tree of its own, trees/basic.ts, which starts
// with hq, brno, praha and zabovresky, and one printer on each server below
// hq. The cases run in order over that one tree, and each leaves its change
// for the ones after it.
//
// Each server is in a site of its own, behind a router that drops whatever the
// rules do not allow, and the rules allow only a server below to open the
// Fractal ports of the server above. So after each case no router may have
// dropped anything: the tree grew over Fractal alone, opened from below.
import type { Browser } from 'playwright';
import { chromium } from 'playwright';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import {
  admitServer,
  approvePrinter,
  printersBelow,
  registrationOf,
  type Server,
  server,
  SETTLE,
  signedInPage,
} from '../../servers.ts';
import { denied, start } from '../../tree.ts';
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

afterEach(async () => {
  expect(await denied(tree)).toEqual([]);
});

/** The serial numbers of the printers hq holds the state of, by node path. */
const atHq = async (): Promise<Record<string, string>> =>
  Object.fromEntries(await printersBelow(hq));

describe('a Fractal tree of four servers', () => {
  it('holds the state of every printer below hq, under the path of its server', async () => {
    const held = Object.entries(await atHq());

    expect(held).toHaveLength(3);
    expect(held).toEqual(
      expect.arrayContaining([
        [expect.stringMatching(/^hq\/brno\/[^/]+$/), 'BRNO1-0000'],
        [expect.stringMatching(/^hq\/praha\/[^/]+$/), 'PRAHA1-0000'],
        [expect.stringMatching(/^hq\/brno\/zabovresky\/[^/]+$/), 'ZAB1-0000'],
      ]),
    );
  });

  it('lets a person approve a new printer on the page of its server, and hq learns of it', async () => {
    const brno = await server(tree, 'brno');
    await start(tree, 'fractal-brno-printer-2');
    const code = await registrationOf(brno, 'BRNO2-0000');

    // The step under test, the way a person does it.
    const page = await signedInPage(browser, brno);
    await page.goto(`${brno.url}/printers/add`);
    await page
      .getByRole('button', { name: new RegExp(`^Approve .*, code ${code}$`) })
      .click();
    await page
      .getByText(/is approved and is connecting/)
      .waitFor({ timeout: 30_000 });
    await page.context().close();

    await expect
      .poll(async () => Object.values(await atHq()), SETTLE)
      .toContain('BRNO2-0000');
    expect(Object.entries(await atHq())).toContainEqual([
      expect.stringMatching(/^hq\/brno\/[^/]+$/),
      'BRNO2-0000',
    ]);
  });

  it('admits a new server below praha, and hq learns of its printer', async () => {
    const praha = await server(tree, 'praha');
    await start(tree, 'fractal-vinohrady');
    const vinohrady = await server(tree, 'vinohrady');

    // praha asks before it admits a server, and no page offers the question
    // yet, so it is answered over the API.
    await admitServer(praha, 'vinohrady');
    await start(tree, 'fractal-vinohrady-printer-1');
    await approvePrinter(vinohrady, 'VIN1-0000');

    await expect
      .poll(async () => Object.entries(await atHq()), SETTLE)
      .toContainEqual([
        expect.stringMatching(/^hq\/praha\/vinohrady\/[^/]+$/),
        'VIN1-0000',
      ]);
  });

  it.todo('lets a person admit a server below on the page of the server above');
});
