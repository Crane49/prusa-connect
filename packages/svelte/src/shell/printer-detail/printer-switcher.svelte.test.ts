import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import { fakeDevice, fakeRemoteDevice } from '../../test/fakes';
import PrinterSwitcher from './printer-switcher.svelte';

describe('PrinterSwitcher', () => {
  it('names the server below under a printer of it, and nothing under one of this server', async () => {
    const screen = await render(PrinterSwitcher, {
      printers: [
        fakeDevice('here', 'MK4'),
        fakeRemoteDevice('below', ['brno', 'zabovresky'], 'MK4'),
      ],
      chosenId: 'here',
      onChoose: () => undefined,
    });
    const [here, below] = screen.container.querySelectorAll('button');

    expect(here?.querySelector('[data-slot="source-path"]')).toBeNull();
    expect(
      below?.querySelector('[data-slot="source-path"]')?.textContent.trim(),
    ).toBe('Server brno › zabovresky');
    await expectNoViolations(screen.container);
  });
});
