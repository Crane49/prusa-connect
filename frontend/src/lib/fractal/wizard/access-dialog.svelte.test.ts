import {
  Link,
  type LinkInstance,
  type LinkProcedure,
  LinkSetup,
} from '@prusa/connect-ui/data';
import type { Device } from '@prusa/connect-ui/domain';
import { describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { device } from '../../../test/devices';
import { linkOf, setupLinkOf } from '../../../test/fractal-samples';
import {
  type Answer,
  type Handler,
  json,
  problem,
  stubClient,
} from '../../../test/stub';
import AccessDialog from './access-dialog.svelte';
import { AccessFlow } from './access-flow.svelte';

type Access = LinkProcedure['parent_access'];

const joined = (
  access: Access,
  uplink: NonNullable<LinkInstance['uplink']> = { state: 'connected' },
  devices?: string[],
): LinkInstance =>
  setupLinkOf(
    {
      step: uplink.state === 'connected' ? 'connected' : 'joining',
      ...(access === undefined ? {} : { parent_access: access }),
      ...(devices === undefined ? {} : { devices }),
    },
    { uplink },
  );

const selecting = (...devices: string[]): LinkInstance =>
  joined('selected', { state: 'connected' }, devices);

const PRINTERS = ['attic', 'bench'].map((id): Device =>
  device({ id, name: id, actions: ['administer'] }),
);

const draw = async (
  link: LinkInstance,
  answer: Answer | Handler = json(200, joined('all')),
) => {
  let items = [link];
  const stub = stubClient({
    'GET /api/v1/links': () => json(200, { items }),
    'POST /api/v1/links/fractal/access': answer,
  });
  const links = new Link(stub.client);
  await links.load();
  const onclose = vi.fn();
  const flow = new AccessFlow(new LinkSetup(stub.client, links));
  await render(AccessDialog, {
    props: {
      flow,
      fleet: {
        devices: PRINTERS,
        loaded: true,
        error: undefined,
        load: () => Promise.resolve(),
      },
      onclose,
    },
  });

  return {
    flow,
    links,
    /** What the server reads as its links from now on. */
    now: (next: LinkInstance) => {
      items = [next];
    },
    onclose,
    sent: () =>
      stub.calls
        .filter(({ method }) => method === 'POST')
        .map(({ query, body }) => ({
          dry: query === 'dry_run=true',
          body: JSON.parse(body ?? '{}') as Record<string, unknown>,
        })),
  };
};

const save = page.getByRole('button', { name: 'Save' });
const view = page.getByRole('radio', { name: 'Only see the printers' });
const all = page.getByRole('radio', { name: 'See and control all printers' });
const selected = page.getByRole('radio', { name: /control selected ones/ });
const again = page.getByText(/this switches it on again/);
const kept = page.getByText(/printer you allowed before, it stays off/);
const later = page.getByText(/gets control of the printers once they connect/);
const removes = page.getByText(/removes the setting command_principal/);

// ADR-20261222-ayn rule 20.
describe('the dialog that changes what the server above may do', () => {
  it.each<[Access, typeof view]>([
    ['view', view],
    ['all', all],
    ['selected', selected],
    // The server knows of no choice for the server above it has now.
    [undefined, view],
  ])('starts from what the server above may do now, %s', async (now, radio) => {
    const { sent } = await draw(joined(now));

    await expect.element(radio).toBeChecked();
    expect(sent()).toEqual([]);
  });

  // Rule 24.
  it('checks first, then sends what it checked, once for two presses', async () => {
    const { links, onclose, sent } = await draw(joined('view'));
    await all.click();
    await save.dblClick();

    await expect.poll(() => onclose.mock.calls.length).toBe(1);
    const body = { parent_access: 'all' };
    expect(sent()).toEqual([
      { dry: true, body },
      { dry: false, body },
    ]);
    expect(links.current?.procedure?.parent_access).toBe('all');
    await expect.element(removes).not.toBeInTheDocument();
  });

  // ADR-20261222-34r rule 35.
  it('names the setting the change removes, and sends it after a second press', async () => {
    const { onclose, sent } = await draw(joined('view'), ({ query }) =>
      json(
        200,
        query === 'dry_run=true'
          ? setupLinkOf({
              step: 'connected',
              parent_access: 'all',
              resets: ['command_principal'],
            })
          : joined('all'),
      ),
    );
    await all.click();
    await expect.element(removes).not.toBeInTheDocument();
    await save.click();

    await expect.element(removes).toBeVisible();
    await expect
      .element(page.getByText(/The Fractal extension then starts again/))
      .toBeVisible();
    expect(sent().map(({ dry }) => dry)).toEqual([true]);
    expect(onclose).not.toHaveBeenCalled();

    await save.click();
    await expect.poll(() => onclose.mock.calls.length).toBe(1);
    expect(sent().map(({ dry }) => dry)).toEqual([true, true, false]);
  });

  it('starts with the selected printers ticked, and sends them with the change', async () => {
    const { sent } = await draw(
      selecting('attic'),
      json(200, selecting('attic', 'bench')),
    );

    await expect
      .element(page.getByRole('checkbox', { name: 'attic' }))
      .toBeChecked();
    const bench = page.getByRole('checkbox', { name: 'bench' });
    await expect.element(bench).not.toBeChecked();
    await bench.click();
    await save.click();

    await expect.poll(sent).toHaveLength(2);
    const body = { parent_access: 'selected', devices: ['attic', 'bench'] };
    expect(sent().map((one) => one.body)).toEqual([body, body]);
  });

  // Every selected printer may be gone from this server.
  it('asks for a printer when the choice names none any more', async () => {
    await draw(joined('selected'));

    await expect.element(selected).toBeChecked();
    await expect.element(save).toBeDisabled();
  });

  it('sends what the server checked, whatever was edited meanwhile', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { flow, sent } = await draw(joined('view'), ({ query }) =>
      query === 'dry_run=true'
        ? new Promise((resolve) => {
            answer = resolve;
          })
        : json(200, joined('selected')),
    );
    await selected.click();
    await page.getByRole('checkbox', { name: 'bench' }).click();
    await save.click();
    await expect.poll(sent).toHaveLength(1);
    const field = all.element() as HTMLElement;
    field.focus();
    expect(document.activeElement).not.toBe(field);

    flow.draft.devices.push('attic');
    flow.draft.access = 'all';
    answer(json(200, joined('selected')));

    await expect.poll(sent).toHaveLength(2);
    expect(sent()[1]?.body).toEqual({
      parent_access: 'selected',
      devices: ['bench'],
    });
  });

  // ADR-20261222-34r rules 27 and 30.
  it.each<[Access, typeof view, typeof view | undefined]>([
    ['view', view, undefined],
    ['view', all, again],
    ['view', selected, again],
    ['all', view, undefined],
    ['all', all, kept],
    ['all', selected, again],
    ['selected', view, undefined],
    ['selected', all, kept],
    ['selected', selected, again],
  ])(
    'says what happens to a printer that was switched off, from %s',
    async (before, choice, told) => {
      await draw(joined(before));
      await choice.click();

      for (const text of [again, kept]) {
        if (text === told) await expect.element(text).toBeVisible();
        else await expect.element(text).not.toBeInTheDocument();
      }
      await expect.element(later).not.toBeInTheDocument();
    },
  );

  it.each(['is lost', 'is not reported'])(
    'says that control waits while the connection %s',
    async (how) => {
      const link = joined('view', { state: 'lost' });
      if (how === 'is not reported') delete link.uplink;
      await draw(link);
      await expect.element(view).toBeChecked();
      await expect.element(later).not.toBeInTheDocument();

      await all.click();
      await expect.element(later).toBeVisible();
    },
  );

  it('stays open with the reason when the check fails', async () => {
    const { onclose, sent } = await draw(
      linkOf(),
      problem(409, 'core.resource/LINK_NOT_JOINED'),
    );
    await save.click();

    await expect
      .element(
        page.getByText('This server is not connected under another server'),
      )
      .toBeVisible();
    expect(sent().map(({ dry }) => dry)).toEqual([true]);
    expect(onclose).not.toHaveBeenCalled();
  });

  it('drops the change when the person closes it during the check', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { onclose, sent } = await draw(
      joined('view'),
      () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    );
    await all.click();
    await save.click();
    await expect.poll(sent).toHaveLength(1);
    await page.getByRole('button', { name: 'Cancel' }).click();
    expect(onclose).toHaveBeenCalledOnce();

    answer(json(200, joined('all')));
    await expect.element(page.getByRole('status')).not.toBeInTheDocument();
    expect(sent()).toHaveLength(1);
  });

  it.each([
    ['attic', 'bench'],
    ['bench', 'attic'],
  ])(
    'sees that the selected printers changed although the answer was lost, %s and %s',
    async (...now) => {
      const { now: reads, onclose } = await draw(
        selecting('attic'),
        ({ query }) => {
          if (query === 'dry_run=true') return json(200, selecting(...now));
          reads(selecting(...now));

          return Promise.reject(new TypeError('the connection was cut'));
        },
      );
      await page.getByRole('checkbox', { name: 'bench' }).click();
      await save.click();

      await expect.poll(() => onclose.mock.calls.length).toBe(1);
    },
  );

  it.each([true, false])(
    'looks how it went when the answer was lost, and the access changed: %s',
    async (changed) => {
      const { now, onclose } = await draw(joined('view'), ({ query }) => {
        if (query === 'dry_run=true') return json(200, joined('all'));
        if (changed) now(joined('all'));

        return Promise.reject(new TypeError('the connection was cut'));
      });
      await all.click();
      await save.click();

      if (changed) {
        await expect.poll(() => onclose.mock.calls.length).toBe(1);

        return;
      }
      await expect
        .element(page.getByRole('alert'))
        .toMatchTextContent(/may still be working on it/);
      expect(onclose).not.toHaveBeenCalled();
    },
  );
});
