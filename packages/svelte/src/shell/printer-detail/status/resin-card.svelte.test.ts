import { describe, expect, it } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import type { Device } from '../../../domain';
import { expectNoViolations } from '../../../test/axe';
import { fakeDevice } from '../../../test/fakes';
import type { TelemetrySource } from '../types';
import ResinCard from './resin-card.svelte';

/** A Form Studio 1 as the Formlabs driver writes it, halfway through a print. */
const formStudio = (): Device => ({
  ...fakeDevice('form', 'Form Studio 1'),
  driver: 'formlabs',
  model: 'Form Studio 1',
  state: {
    '/state': 'PRINTING',
    '/formlabs/status': 'Printing',
    '/formlabs/tank/material': 'FLAPCL01',
    '/formlabs/cartridges/c1/material': 'FLAPCL01',
    '/formlabs/cartridges/c1/volume_ml': 1000,
    '/formlabs/cartridges/c1/remaining_ml': 500,
    '/formlabs/print/material_name': 'Clear V5',
    '/formlabs/print/layer': 300,
    '/formlabs/print/layer_count': 1200,
  },
});

describe('ResinCard', () => {
  it('draws nothing for a filament printer', async () => {
    const { container } = await render(ResinCard, {
      props: {
        device: { ...fakeDevice('mk4'), state: { '/state': 'PRINTING' } },
      },
    });

    expect(container.querySelector('[data-part="printer-resin"]')).toBeNull();
  });

  it('shows the tank, the cartridge and the layer', async () => {
    await render(ResinCard, { props: { device: formStudio() } });

    await expect
      .element(page.getByText('Resin', { exact: true }))
      .toBeVisible();
    await expect
      .element(page.getByText('Printing', { exact: true }))
      .toBeVisible();
    await expect.element(page.getByText('Clear V5')).toBeVisible();
    await expect.element(page.getByText('Layer 300 of 1,200')).toBeVisible();
    await expect
      .element(
        page.getByRole('progressbar', {
          name: 'Resin left in the FLAPCL01 cartridge',
        }),
      )
      .toBeVisible();
    await expect
      .element(page.getByText(/500 mL of 1,000 mL left/))
      .toBeVisible();
  });

  it('takes the live layer over the record', async () => {
    const telemetry: TelemetrySource = {
      paths: ['/formlabs/print/layer'],
      value: (path) => (path === '/formlabs/print/layer' ? 640 : undefined),
      points: () => [],
    };

    await render(ResinCard, { props: { device: formStudio(), telemetry } });

    await expect.element(page.getByText('Layer 640 of 1,200')).toBeVisible();
  });

  it('says so when a cartridge reports no amount', async () => {
    const device = formStudio();
    delete device.state['/formlabs/cartridges/c1/volume_ml'];

    await render(ResinCard, { props: { device } });

    await expect.element(page.getByText('No reading yet')).toBeVisible();
  });

  it('shows the temperature, the print before and the events', async () => {
    const device = formStudio();
    device.state = {
      ...device.state,
      '/formlabs/temperature': 31.3,
      '/formlabs/tank/name': 'Grey tank',
      '/formlabs/cartridges/c1/empty': true,
      '/formlabs/previous/name': 'bracket_v3',
      '/formlabs/previous/outcome': 'unknown',
      '/formlabs/previous/finished_at': '2026-12-20T09:38:55-05:00',
      '/formlabs/previous/volume_ml': 37.8,
      '/formlabs/previous/layer_count': 577,
      '/formlabs/print/volume_ml': 12.4,
      '/formlabs/events': [
        { at: '2026-12-20T09:38:55-05:00', label: 'Print finished' },
      ],
    };

    await render(ResinCard, { props: { device } });

    await expect.element(page.getByText('Resin this print uses')).toBeVisible();
    await expect.element(page.getByText('12 mL')).toBeVisible();
    await expect.element(page.getByText('38 mL')).toBeVisible();
    await expect.element(page.getByText('577 layers')).toBeVisible();

    await expect.element(page.getByText('31.3°C')).toBeVisible();
    await expect.element(page.getByText('Grey tank')).toBeVisible();
    await expect
      .element(page.getByText('Empty', { exact: true }))
      .toBeVisible();
    await expect
      .element(page.getByRole('heading', { name: 'Previous print' }))
      .toBeVisible();
    await expect.element(page.getByText('bracket_v3')).toBeVisible();
    await expect
      .element(page.getByText('Ended, outcome unknown'))
      .toBeVisible();
    await expect
      .element(page.getByRole('heading', { name: 'Recent events' }))
      .toBeVisible();
    await expect.element(page.getByText('Print finished')).toBeVisible();
  });

  it('shows no previous print or events the printer did not report', async () => {
    await render(ResinCard, { props: { device: formStudio() } });

    await expect
      .element(page.getByRole('heading', { name: 'Previous print' }))
      .not.toBeInTheDocument();
    await expect
      .element(page.getByRole('heading', { name: 'Recent events' }))
      .not.toBeInTheDocument();
  });

  it('has no accessibility violations with every part shown', async () => {
    const device = formStudio();
    device.state = {
      ...device.state,
      '/formlabs/temperature': 31.3,
      '/formlabs/previous/name': 'bracket_v3',
      '/formlabs/previous/outcome': 'finished',
      '/formlabs/events': [{ at: '2026-12-20T09:38:55-05:00', label: 'Done' }],
    };

    const { container } = await render(ResinCard, { props: { device } });

    await expectNoViolations(container);
  });

  it('has no accessibility violations', async () => {
    const { container } = await render(ResinCard, {
      props: { device: formStudio() },
    });

    await expectNoViolations(container);
  });
});
