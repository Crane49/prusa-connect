import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import { fakeDevice, fakeRemoteDevice } from '../../test/fakes';
import PrinterSideList from './printer-side-list.svelte';

const hrefOf = (id: string): string => `/printers/${id}/files`;

describe('PrinterSideList', () => {
  it('links every printer to the address the caller gives and marks the open one', async () => {
    const screen = await render(PrinterSideList, {
      printers: ['a', 'b', 'c'].map((id) => fakeDevice(id)),
      chosenId: 'b',
      hrefOf,
    });
    const links = [...screen.container.querySelectorAll('a')];

    expect(links.map((link) => link.getAttribute('href'))).toEqual([
      '/printers/a/files',
      '/printers/b/files',
      '/printers/c/files',
    ]);
    expect(links.map((link) => link.getAttribute('aria-current'))).toEqual([
      null,
      'page',
      null,
    ]);
    await expectNoViolations(screen.container);
  });

  it('names the server below under a printer of it', async () => {
    const screen = await render(PrinterSideList, {
      printers: [fakeRemoteDevice('below', ['brno', 'zabovresky'], 'MK4')],
      chosenId: 'here',
      hrefOf,
    });

    expect(
      screen.container
        .querySelector('[data-slot="source-path"]')
        ?.textContent.trim(),
    ).toBe('Server brno › zabovresky');
  });

  it('opens a long list on the printer of the page, and leaves the page where it was', async () => {
    const screen = await render(PrinterSideList, {
      printers: Array.from({ length: 40 }, (_, at) =>
        fakeDevice(`p${String(at)}`),
      ),
      chosenId: 'p39',
      hrefOf,
    });
    const list = screen.container.querySelector('nav');
    const chosen = list?.querySelector('[aria-current]');

    // A list scrolls by whole pixels, and a row may end on part of one.
    expect(chosen?.getBoundingClientRect().bottom).toBeLessThan(
      (list?.getBoundingClientRect().bottom ?? 0) + 1,
    );
    expect(globalThis.scrollY).toBe(0);
  });
});
