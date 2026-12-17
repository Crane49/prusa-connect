// The help under the wait shows only for an https target, a tenth of the way
// in or once the address is declared unreachable, and offers the certificate
// the wizard made or says where it lies on the server.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import type { SetupCertificates, SetupPhase } from '../../data';
import StepWait from './step-wait.svelte';
import { AUTHORITY_DER, AUTHORITY_PEM, catchSaves } from './test/authority';
import { addWizardTexts } from './texts';

addWizardTexts();

const made = { printer_authority: 'AAAA' } as SetupCertificates;

const show = (
  phase: SetupPhase,
  elapsed: number,
  extra: {
    moves?: string;
    certificates?: SetupCertificates;
  } = {},
) =>
  render(StepWait, {
    props: {
      phase,
      elapsed,
      moves: 'moves' in extra ? extra.moves : 'https://192.168.1.50:8443',
      certificates: extra.certificates,
      busy: false,
      failure: undefined,
      webOff: false,
      onretry: vi.fn(),
      onedit: vi.fn(),
      onfinish: vi.fn(),
    },
  });

const help = () => page.getByText(/may not trust the server/u);

describe('StepWait help', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('has no help below a tenth of the wait', async () => {
    await show('following', 0.09);

    await expect.element(help()).not.toBeInTheDocument();
  });

  it('shows the help at a tenth of the wait', async () => {
    await show('following', 0.1);

    await expect.element(help()).toBeVisible();
  });

  it('shows the help once the address is unreachable', async () => {
    await show('unreachable', 0);

    await expect.element(help()).toBeVisible();
  });

  it('offers the certificate download when the wizard made one', async () => {
    await show('unreachable', 1, { certificates: made });

    await expect
      .element(
        page.getByRole('button', {
          name: 'Download the root certificate for browsers',
        }),
      )
      .toBeVisible();
    await expect.element(page.getByText(/ca\.crt/u)).not.toBeInTheDocument();
  });

  it('saves the certificate in PEM as prusa-connect-ca.crt', async () => {
    const saved = catchSaves();
    await show('unreachable', 1, {
      certificates: { printer_authority: AUTHORITY_DER } as SetupCertificates,
    });

    await page
      .getByRole('button', {
        name: 'Download the root certificate for browsers',
      })
      .click();

    expect(saved.map((s) => s.name)).toEqual(['prusa-connect-ca.crt']);
    expect(await saved[0]?.file.text()).toBe(AUTHORITY_PEM);
  });

  it('points at the ca.crt file without a made certificate', async () => {
    await show('unreachable', 1);

    await expect.element(page.getByText(/ca\.crt/u)).toBeVisible();
    await expect
      .element(
        page.getByRole('button', {
          name: 'Download the root certificate for browsers',
        }),
      )
      .not.toBeInTheDocument();
  });

  it('has no help for an http target', async () => {
    await show('unreachable', 1, { moves: 'http://192.168.1.50:9090' });

    await expect.element(help()).not.toBeInTheDocument();
  });
});
