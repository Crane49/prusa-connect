import { describe, expect, it } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import type { CardSetting, CardSettings } from '../../../slots';
import { fakeDevice, fakeRemoteDevice } from '../../../test/fakes';
import SettingsFormProbe from '../../../test/settings-form-probe.svelte';
import { dashboardContextOver, fakeCore } from '../fixtures';

const SERVER: CardSetting = {
  key: 'server',
  kind: 'server',
  label: 'Server',
  default: '',
};

const contextOf = (devices: Parameters<typeof dashboardContextOver>[1]) =>
  dashboardContextOver(fakeCore().client, devices).context;

describe('SettingsForm server field', () => {
  it('offers this server and each server below, and writes the pick', async () => {
    const written: CardSettings[] = [];
    await render(SettingsFormProbe, {
      dashboard: contextOf([
        fakeDevice('here'),
        fakeRemoteDevice('zab-1', ['brno', 'zabovresky']),
      ]),
      schema: [SERVER],
      config: { server: '' },
      onchange: (next: CardSettings) => written.push(next),
    });

    const pick = page.getByRole('combobox', { name: 'Server' });
    await expect.element(pick).toBeVisible();
    await pick.click();
    await expect
      .element(page.getByRole('option', { name: 'brno › zabovresky' }))
      .toBeVisible();
    const options = [...document.querySelectorAll('[role="option"]')].map(
      (option) => option.textContent.trim(),
    );
    expect(options).toEqual([
      'Every server',
      'This server',
      'brno',
      'brno › zabovresky',
    ]);

    await page.getByRole('option', { name: 'brno › zabovresky' }).click();
    expect(written.at(-1)).toEqual({ server: 'brno/zabovresky' });
  });

  it('offers no server where every printer is this server’s', async () => {
    await render(SettingsFormProbe, {
      dashboard: contextOf([fakeDevice('here')]),
      schema: [SERVER],
      config: { server: '' },
      onchange: () => undefined,
    });

    expect(page.getByRole('combobox', { name: 'Server' }).query()).toBeNull();
  });
});
