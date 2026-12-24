import { describe, expect, it } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import ReportHarness from '../../test/fault-alert-report-harness.svelte';
import FaultAlert from './fault-alert.svelte';

const fault = {
  code: undefined,
  title: 'Something failed',
  detail: undefined,
  traceId: undefined,
};

it('shows a long title and a long value whole in a narrow place', async () => {
  const title = 'The server above does not present the authority it should';
  const { container } = await render(FaultAlert, {
    props: { fault: { ...fault, title, detail: 'A'.repeat(80) } },
  });
  container.style.width = '16rem';

  const text = page.getByText(title).element();
  expect(text.scrollHeight).toBeLessThanOrEqual(text.clientHeight);
  expect(container.scrollWidth).toBeLessThanOrEqual(container.clientWidth);
});

it('keeps the technical lines under a closed section when folded', async () => {
  await render(FaultAlert, {
    props: {
      folded: true,
      fault: {
        code: 'core.resource/LINK_NO_ANSWER',
        title: 'Something failed',
        detail: 'dial tcp: i/o timeout',
        action: 'Check that it runs.',
        traceId: 'abcd',
      },
    },
  });
  await expect.element(page.getByText('Check that it runs.')).toBeVisible();
  const lines = ['core.resource/LINK_NO_ANSWER', 'dial tcp: i/o timeout'];
  for (const line of lines) {
    await expect.element(page.getByText(line)).not.toBeVisible();
  }

  await page.getByRole('button', { name: 'Details' }).click();
  for (const line of [...lines, 'abcd']) {
    await expect.element(page.getByText(line)).toBeVisible();
  }
});

describe('FaultAlert report link', () => {
  it('is absent when the shell set no address', async () => {
    await render(FaultAlert, { props: { fault } });

    await expect.element(page.getByText('Something failed')).toBeVisible();
    expect(document.querySelector('a')).toBeNull();
  });

  it('points where the shell said, even on a fault with nothing else to say', async () => {
    await render(ReportHarness, { props: { fault } });

    await expect
      .element(page.getByRole('link', { name: 'Report a problem' }))
      .toHaveAttribute('href', '/settings/diagnostics');
  });
});
