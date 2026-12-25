import { Link, type LinkInstance, LinkSetup } from '@prusa/connect-ui/data';
import { describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { linkOf, setupLinkOf, refusedAs } from '../../../test/fractal-samples';
import {
  type Answer,
  type Handler,
  json,
  problem,
  stubClient,
} from '../../../test/stub';
import LeaveDialog from './leave-dialog.svelte';

const draw = async (answer: Answer | Handler, link = linkOf()) => {
  let items = [link];
  const stub = stubClient({
    'GET /api/v1/links': () => json(200, { items }),
    'POST /api/v1/links/fractal/leave': answer,
  });
  const links = new Link(stub.client);
  await links.load();
  const onclose = vi.fn();
  const onshow = vi.fn();
  await render(LeaveDialog, {
    props: { setup: new LinkSetup(stub.client, links), onclose, onshow },
  });

  return {
    links,
    /** What the server reads as its links from now on. */
    now: (next: LinkInstance) => {
      items = [next];
    },
    onclose,
    onshow,
    sent: () =>
      stub.calls
        .filter(({ method }) => method === 'POST')
        .map(({ query }) => query),
  };
};

const disconnect = page.getByRole('button', { name: 'Disconnect' });

describe('the dialog to leave the server above', () => {
  it('checks first, and leaves once for two presses', async () => {
    const { links, onclose, sent } = await draw(json(200, setupLinkOf()));
    await expect.element(disconnect).toBeEnabled();
    expect(sent()).toEqual(['dry_run=true']);
    await expect
      .element(
        page.getByRole('alertdialog', { name: 'Disconnect brno from hq?' }),
      )
      .toHaveAccessibleDescription(
        /hq is not told .* can remove brno from the list.*only under another name/,
      );
    await expect
      .element(page.getByText(/new devices with an empty history/))
      .toBeVisible();

    await disconnect.dblClick();

    await expect.poll(() => onclose.mock.calls.length).toBe(1);
    expect(sent()).toHaveLength(2);
    expect(sent()[1]).not.toBe('dry_run=true');
    expect(links.current?.procedure?.step).toBe('not_configured');
  });

  it('takes the request back while this server still waits', async () => {
    const asking = linkOf({
      node_path: '',
      nodes: [],
      procedure: refusedAs('waiting'),
      uplink: {
        state: 'denied',
        address: 'nats://hq.example:4222',
      },
    });
    const { onclose } = await draw(json(200, setupLinkOf()), asking);

    await expect
      .element(page.getByRole('alertdialog'))
      .toHaveAccessibleName(/request/);
    await expect
      .element(page.getByText(/new devices with an empty history/))
      .not.toBeInTheDocument();
    await page.getByRole('button', { name: 'Cancel the request' }).click();

    await expect.poll(() => onclose.mock.calls.length).toBe(1);
  });

  // ADR-20261222-34r rule 22.
  it('names the servers below that block it, and leads to them', async () => {
    const { onclose, onshow, sent } = await draw(
      problem(409, 'core.resource/LINK_HAS_SERVERS_BELOW', {
        servers: 'lab, workshop',
      }),
    );

    await expect
      .element(page.getByRole('button', { name: 'Show lab' }))
      .toBeVisible();
    await expect.element(disconnect).not.toBeInTheDocument();
    await expect
      .element(page.getByRole('button', { name: 'Close' }))
      .toBeVisible();
    expect(sent()).toEqual(['dry_run=true']);

    await page.getByRole('button', { name: 'Show workshop' }).click();
    expect(onclose).toHaveBeenCalledOnce();
    expect(onshow).toHaveBeenCalledExactlyOnceWith('workshop');
  });

  it.each([true, false])(
    'looks how it went when the answer was lost, and the server left: %s',
    async (left) => {
      const { now, onclose } = await draw(({ query }) => {
        if (query === 'dry_run=true') return json(200, setupLinkOf());
        if (left) now(setupLinkOf());

        return Promise.reject(new TypeError('the connection was cut'));
      });
      await expect.element(disconnect).toBeEnabled();
      await disconnect.click();

      if (left) {
        await expect.poll(() => onclose.mock.calls.length).toBe(1);

        return;
      }
      await expect
        .element(page.getByRole('alert'))
        .toMatchTextContent(/may still be working on it/);
      expect(onclose).not.toHaveBeenCalled();
    },
  );

  it('stays open with the reason when the server refuses it', async () => {
    const { onclose } = await draw(({ query }) =>
      query === 'dry_run=true'
        ? json(200, setupLinkOf())
        : problem(502, 'core.internal/LINK_NOT_ANSWERING'),
    );
    await disconnect.click();

    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent('LINK_NOT_ANSWERING');
    expect(onclose).not.toHaveBeenCalled();
  });
});
