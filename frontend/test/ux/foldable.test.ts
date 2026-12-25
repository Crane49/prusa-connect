// A phone that folds, closed and opened.
//
// The sizes are what Safari gives a page on an iPhone Duo, from the table
// WebKit published with Safari 27.1. The phone has a finger and no hover in
// every pose, at a desktop's width too, so every page here opens with a touch
// screen. The fixture holds five printers.
import type { Browser, Page } from 'playwright';
import { afterAll, beforeAll, describe, expect, inject, it } from 'vitest';

import { launch, open } from './measure.ts';

const url = inject('uxBaseUrl');

const PRINTER = '34e039fc-13fd-4f4a-b16b-92392643f63a';

const POSES = [
  { pose: 'closed', width: 382, height: 580, listed: false },
  { pose: 'closed, on its side', width: 594, height: 368, listed: false },
  { pose: 'open, upright', width: 669, height: 867, listed: true },
  { pose: 'open, on its side', width: 951, height: 585, listed: true },
] as const;

const LIST = '[data-slot="printer-side-list"]';

/** How far the page is wider than the window, in pixels. */
const sideways = (sheet: Page): Promise<number> =>
  sheet.evaluate(
    () =>
      document.documentElement.scrollWidth -
      document.documentElement.clientWidth,
  );

let browser: Browser;

beforeAll(async () => {
  browser = await launch();
});

afterAll(async () => {
  await browser.close();
});

describe('a phone that folds', () => {
  for (const { pose, width, height, listed } of POSES) {
    it(`draws the printer's page ${pose}`, async () => {
      const sheet = await open(browser, url, `/printers/${PRINTER}`, {
        width,
        height,
        touch: true,
      });
      try {
        expect(await sheet.page.locator(LIST).isVisible()).toBe(listed);
        expect(await sideways(sheet.page)).toBe(0);
        // The tabs start above the fold of the window, the phone bar included.
        const tabs = await sheet.page.getByRole('tablist').boundingBox();
        expect(tabs?.y).toBeLessThan(height - 64);
      } finally {
        await sheet.close();
      }
    });

    it(`opens the jobs on rows that fit ${pose}`, async () => {
      const sheet = await open(browser, url, '/jobs', {
        width,
        height,
        touch: true,
      });
      try {
        expect(await sheet.page.getByRole('table').count()).toBe(0);
        expect(await sideways(sheet.page)).toBe(0);
      } finally {
        await sheet.close();
      }
    });
  }

  it('keeps the printer and its tab while the phone opens, and the tab on the next printer', async () => {
    const sheet = await open(browser, url, `/printers/${PRINTER}/history`, {
      width: 382,
      height: 580,
      touch: true,
    });
    try {
      await sheet.page.setViewportSize({ width: 951, height: 585 });
      await sheet.page.locator(LIST).waitFor();
      expect(new URL(sheet.page.url()).pathname).toBe(
        `/printers/${PRINTER}/history`,
      );

      await sheet.page.locator(`${LIST} a:not([aria-current])`).first().click();
      await sheet.page.waitForURL(/\/printers\/(?!34e039fc)[^/]+\/history$/);
    } finally {
      await sheet.close();
    }
  });

  it('draws no list for a mouse, whatever the width', async () => {
    const sheet = await open(browser, url, `/printers/${PRINTER}`);
    try {
      expect(await sheet.page.locator(LIST).count()).toBe(0);
    } finally {
      await sheet.close();
    }
  });
});
