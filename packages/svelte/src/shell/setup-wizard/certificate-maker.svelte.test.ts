// The encryption step offers the authority it made twice: in DER as
// connect.der for a printer's USB stick, and in PEM as prusa-connect-ca.crt
// for a browser, an operating system or PrusaSlicer.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import type { SetupCertificates } from '../../data';
import CertificateMaker from './certificate-maker.svelte';
import { AUTHORITY_DER, AUTHORITY_PEM, catchSaves } from './test/authority';
import { addWizardTexts } from './texts';

addWizardTexts();

const made = {
  folder: '/srv/config/config.d/certs',
  printer_authority: AUTHORITY_DER,
} as SetupCertificates;

const show = () =>
  render(CertificateMaker, {
    props: {
      names: '192.168.1.50',
      busy: false,
      made,
      madeBefore: false,
      error: undefined,
      onnames: vi.fn(),
      onmake: vi.fn(),
    },
  });

describe('CertificateMaker downloads', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('saves the authority for browsers in PEM as prusa-connect-ca.crt', async () => {
    const saved = catchSaves();
    await show();

    await page
      .getByRole('button', {
        name: 'Download the root certificate for browsers',
      })
      .click();

    expect(saved.map((s) => s.name)).toEqual(['prusa-connect-ca.crt']);
    expect(await saved[0]?.file.text()).toBe(AUTHORITY_PEM);
  });

  it('saves the authority for printers in DER as connect.der', async () => {
    const saved = catchSaves();
    await show();

    await page
      .getByRole('button', { name: 'Download connect.der for printers' })
      .click();

    expect(saved.map((s) => s.name)).toEqual(['connect.der']);
    const bytes = new Uint8Array(
      await (saved[0]?.file ?? new Blob()).arrayBuffer(),
    );
    expect(btoa(String.fromCharCode(...bytes))).toBe(AUTHORITY_DER);
  });
});
