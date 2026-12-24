import { Link, type LinkInstance, LinkSetup } from '@prusa/connect-ui/data';
import type { Device } from '@prusa/connect-ui/domain';
import { describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { device } from '../../../test/devices';
import {
  ABOVE_FINGERPRINT,
  INSTALL,
  setupLinkOf,
} from '../../../test/fractal-samples';
import {
  type Answer,
  type Handler,
  json,
  problem,
  stubClient,
} from '../../../test/stub';
import { JoinFlow } from './join-flow.svelte';
import JoinWizard from './join-wizard.svelte';

const checked = json(
  200,
  setupLinkOf({ parent_fingerprint: ABOVE_FINGERPRINT }),
);

/** The dry run passes, and the real call answers the given link. */
const joinedAs =
  (link: LinkInstance): Handler =>
  ({ query }) =>
    query === 'dry_run=true' ? checked : json(200, link);

const waiting = setupLinkOf(
  { step: 'waiting_for_approval', refusal: 'waiting' },
  { uplink: { state: 'denied' } },
);

const connected = setupLinkOf(
  { step: 'connected' },
  { uplink: { state: 'connected' } },
);

const printer = (id: string, over: Partial<Device> = {}): Device =>
  device({ id, name: id, actions: ['administer'], ...over });

const KEPT = 'pcl.fractal.join';
/** The storage of a tab, which a reload keeps. */
const tab = (kept?: Record<string, unknown>) => {
  const items = new Map<string, string>(
    kept === undefined ? [] : [[KEPT, JSON.stringify(kept)]],
  );

  return {
    getItem: (key: string) => items.get(key) ?? null,
    setItem: (key: string, value: string) => void items.set(key, value),
    removeItem: (key: string) => void items.delete(key),
    kept: () =>
      JSON.parse(items.get(KEPT) ?? 'null') as Record<string, unknown> | null,
  };
};

const draw = async (
  answer: Answer | Handler = joinedAs(waiting),
  {
    link,
    printers = [],
    leave,
    helpAfterMs,
    storage,
  }: {
    link?: LinkInstance;
    printers?: readonly Device[];
    leave?: Answer | Handler;
    helpAfterMs?: number;
    storage?: ReturnType<typeof tab>;
  } = {},
) => {
  let items = link === undefined ? [] : [link];
  const stub = stubClient({
    'GET /api/v1/links': () => json(200, { items }),
    'POST /api/v1/links/fractal/join': answer,
    ...(leave === undefined
      ? {}
      : { 'POST /api/v1/links/fractal/leave': leave }),
  });
  const links = new Link(stub.client);
  await links.load();
  const oncancelled = vi.fn();
  const flow = new JoinFlow(new LinkSetup(stub.client, links), {
    storage: storage ?? null,
  });
  const { unmount } = await render(JoinWizard, {
    props: {
      begin: () => flow,
      fleet: {
        devices: printers,
        loaded: true,
        error: undefined,
        load: () => Promise.resolve(),
      },
      oncancelled,
      ...(helpAfterMs === undefined ? {} : { helpAfterMs }),
    },
  });

  return {
    flow,
    unmount,
    oncancelled,
    left: () =>
      stub.calls
        .filter(({ path }) => path.endsWith('/leave'))
        .map(({ query }) => query),
    /** The link the next refresh of the page reads. */
    refresh: async (next: LinkInstance) => {
      items = [next];
      await links.load();
    },
    sent: () =>
      stub.calls
        .filter(({ path }) => path.endsWith('/join'))
        .map(({ query, body }) => ({
          dry: query === 'dry_run=true',
          body: JSON.parse(body ?? '{}') as Record<string, unknown>,
        })),
  };
};

const next = page.getByRole('button', { name: 'Next' });
const connect = page.getByRole('button', { name: 'Send the request' });
const address = page.getByRole('textbox', {
  name: 'Address of the other server',
});
const same = page.getByRole('radio', { name: 'They are the same' });
const fingerprint = page.getByRole('group', {
  name: 'Fingerprint of hq.example.com',
});
const giveUp = page.getByRole('checkbox', {
  name: 'Give up the current place',
});
const asks = page.getByRole('heading', { name: 'Waiting for approval' });
/** How a fingerprint reads on the page. */
const read = (value: string): RegExp => new RegExp(value.replaceAll(':', ' '));
/** Where the wizard is. The number of steps stays from start to end. */
const position = (at: number) =>
  page.getByText(new RegExp(`^Step ${String(at)} of 5`));

const look = async () => {
  await address.fill('hq.example.com');
  await page.getByRole('textbox', { name: 'Name of this server' }).fill('brno');
  await next.click();
};
const toAccess = async () => {
  await look();
  await same.click();
  await next.click();
};

describe('the wizard to join a server', () => {
  it('sends the compared fingerprint, and checks before the real call', async () => {
    const { sent } = await draw();
    await look();
    await expect
      .element(fingerprint)
      .toMatchTextContent(read(ABOVE_FINGERPRINT));
    await expect
      .element(page.getByText(/is under Connections from other servers\./))
      .toBeVisible();
    // ADR-20261222-34r rule 18: nothing goes on before the comparison.
    await expect.element(next).toBeDisabled();
    await same.click();
    await next.click();
    expect(sent()).toHaveLength(1);
    await connect.click();
    await expect.poll(sent).toHaveLength(3);

    const asked = { address: 'hq.example.com', name: 'brno', tls: 'auto' };
    const full = {
      ...asked,
      parent_access: 'view',
      fingerprint: ABOVE_FINGERPRINT,
    };
    expect(sent()).toEqual([
      { dry: true, body: asked },
      { dry: true, body: full },
      { dry: false, body: full },
    ]);
  });

  it('shows what the extension asks for before it sends the request', async () => {
    const { sent } = await draw(
      json(
        200,
        setupLinkOf({
          parent_fingerprint: ABOVE_FINGERPRINT,
          install: INSTALL,
        }),
      ),
    );
    await toAccess();

    await expect
      .element(
        page.getByRole('region', {
          name: 'This server installs the Fractal extension 1.0.0',
        }),
      )
      .toMatchTextContent(/Control the printers of this server/);
    await expect.element(connect).toBeEnabled();
    expect(sent().every(({ dry }) => dry)).toBe(true);
  });

  // ADR-20261222-34r rule 35.
  it.each([
    ['names', ['command_principal'], true],
    ['names no', undefined, false],
  ] as const)(
    '%s setting the join removes before it sends the request',
    async (_, resets, told) => {
      const { sent } = await draw(
        json(
          200,
          setupLinkOf({
            parent_fingerprint: ABOVE_FINGERPRINT,
            ...(resets === undefined ? {} : { resets: [...resets] }),
          }),
        ),
      );
      await toAccess();
      await expect.element(connect).toBeEnabled();

      const note = page.getByText(/removes the setting command_principal/);
      await (told
        ? expect.element(note).toBeVisible()
        : expect.element(note).not.toBeInTheDocument());
      expect(sent().every(({ dry }) => dry)).toBe(true);
    },
  );

  it('goes no further when the fingerprints differ', async () => {
    await draw();
    await look();
    await page.getByRole('radio', { name: 'They differ' }).click();

    await expect.element(page.getByText('Do not connect')).toBeVisible();
    await expect.element(next).toBeDisabled();
  });

  it('asks for the comparison again after the address changed', async () => {
    await draw();
    await toAccess();
    await page.getByRole('button', { name: 'Back' }).click();
    await page.getByRole('button', { name: 'Back' }).click();
    await look();

    await expect.element(same).not.toBeChecked();
    await expect.element(next).toBeDisabled();
  });

  it('asks for the comparison again when another authority answers', async () => {
    const other = ABOVE_FINGERPRINT.replace('B7', '00');
    const { sent } = await draw(({ body }) =>
      body?.includes('fingerprint') === true
        ? problem(409, 'core.resource/LINK_AUTHORITY_NOT_TRUSTED', {
            found: other,
          })
        : checked,
    );
    await toAccess();
    await connect.click();

    await expect.element(same).not.toBeChecked();
    await expect.element(next).toBeDisabled();
    await expect.element(fingerprint).toMatchTextContent(read(other));
    expect(sent().every(({ dry }) => dry)).toBe(true);
  });

  it('goes no further when the server above sent no fingerprint', async () => {
    await draw(json(200, setupLinkOf()));
    await look();

    await expect.element(page.getByText(/sent no fingerprint/)).toBeVisible();
    await expect.element(next).toBeDisabled();
  });

  it.each([
    'LINK_ADDRESS_UNKNOWN',
    'LINK_PORT_REFUSED',
    'LINK_NO_ANSWER',
    'LINK_PORT_UNREACHABLE',
    'LINK_NOT_FRACTAL',
    'LINK_CERTIFICATE_MISMATCH',
    'LINK_AUTHORITY_NOT_PRESENTED',
    'LINK_ENCRYPTION_DIFFERS',
    'LINK_DECLARED_IN_FILE',
    'LINK_DATA_ELSEWHERE',
  ])('stays on the address when the check answers %s', async (code) => {
    const { sent } = await draw(problem(409, `core.resource/${code}`));
    await look();

    await expect.element(page.getByRole('alert')).toMatchTextContent(code);
    await expect.element(address).toBeVisible();
    expect(sent()).toHaveLength(1);
  });

  it('calls the other server by the address the person entered', async () => {
    await draw(problem(409, 'core.resource/LINK_PORT_REFUSED'));
    await look();

    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent(
        /hq.example.com does not accept other servers yet.*Check that hq.example.com runs/,
      );
  });

  it.each([
    ['http://hq.example.com:18310/fractal?view=map', 'hq.example.com'],
    ['https://hq.example.com', 'hq.example.com'],
    ['http://[fd00::1]:18310/', '[fd00::1]'],
    ['hq.example.com/', 'hq.example.com'],
    // The API takes a port, for a server that lists another one.
    ['hq.example.com:14222', 'hq.example.com:14222'],
  ])('reads %s, pasted from a browser, as %s', async (pasted, sentAddress) => {
    const { sent } = await draw();
    await address.fill(pasted);
    await page
      .getByRole('textbox', { name: 'Name of this server' })
      .fill('brno');
    await next.click();

    await expect.poll(() => sent()[0]?.body.address).toBe(sentAddress);
  });

  it.each([
    ['-brno', /The first character cannot be a hyphen/],
    ['brno 2', /letters without accents/],
    ['Brno-Líšeň', /letters without accents/],
    ['b'.repeat(65), /at most 64 characters/],
    ['Local', /This name is reserved/],
  ])('refuses the name %s before it asks the server', async (name, advice) => {
    const { sent } = await draw();
    await address.fill('hq.example.com');
    const field = page.getByRole('textbox', { name: 'Name of this server' });
    await field.fill(name);

    await expect.element(field).toHaveAccessibleDescription(advice);
    await expect.element(next).toBeDisabled();
    await field.fill('brno_2');
    await expect.element(field).not.toHaveAttribute('aria-invalid');
    await expect.element(next).toBeEnabled();
    expect(sent()).toEqual([]);
  });

  it.each([
    ['address', /address of another server/],
    ['name', /Give this server another name/],
  ] as const)('marks the %s the server refused', async (field, advice) => {
    await draw(
      problem(422, 'core.validation/REQUEST_INVALID', {
        location: `body.${field}`,
        reason: 'the reason',
      }),
    );
    await look();
    const box = page.getByRole('textbox', {
      name:
        field === 'name'
          ? 'Name of this server'
          : 'Address of the other server',
    });

    await expect.element(box).toHaveAttribute('aria-invalid', 'true');
    await expect.element(box).toHaveAccessibleDescription(advice);
    // The field alone says it.
    await expect.element(page.getByText('the reason')).not.toBeInTheDocument();
    await expect
      .element(page.getByText(/did not accept what was entered/))
      .not.toBeInTheDocument();
    await box.fill('other');
    await expect.element(box).not.toHaveAttribute('aria-invalid');
    await expect.element(page.getByRole('alert')).not.toBeInTheDocument();
  });

  it('shows a fingerprint nobody expected in the same groups', async () => {
    await draw(
      problem(409, 'core.resource/LINK_AUTHORITY_NOT_TRUSTED', {
        found: ABOVE_FINGERPRINT,
      }),
    );
    await look();

    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent(read(ABOVE_FINGERPRINT));
  });

  it('names a refused value that has no field on the step', async () => {
    await draw(({ body }) =>
      body?.includes('parent_access') === true
        ? problem(422, 'core.validation/REQUEST_INVALID', {
            location: 'body.devices[3]',
            reason: 'the reason',
          })
        : checked,
    );
    await toAccess();
    await connect.click();

    await expect
      .element(page.getByText('Printers the server above may control'))
      .toBeVisible();
    await expect
      .element(page.getByText('the reason', { exact: true }))
      .toBeVisible();
  });

  // ADR-20261222-34r rule 13 and ADR-20261222-ayn rule 31.
  describe('when a port of the other server does not work', () => {
    const messages = page.getByRole('spinbutton', {
      name: 'Port for messages',
    });
    const files = page.getByRole('spinbutton', { name: 'Port for files' });
    const again = page.getByRole('button', { name: 'Check again' });

    /** The server above takes messages at 17422 alone. */
    const otherPorts: Handler = ({ query, body }) => {
      const asked = JSON.parse(body ?? '{}') as { messages_port?: number };
      const port = asked.messages_port ?? 7422;
      if (port !== 17422) {
        return problem(422, 'core.resource/LINK_PORT_UNREACHABLE', {
          port: 'messages',
          address: `hq.example.com:${String(port)}`,
        });
      }

      return query === 'dry_run=true' ? checked : json(200, waiting);
    };

    it('asks for the ports only then, and marks the one that failed', async () => {
      await draw(otherPorts);
      await expect.element(messages).not.toBeInTheDocument();
      await look();

      await expect
        .element(page.getByText(/every firewall between the two servers/))
        .toBeVisible();
      await expect
        .element(page.getByText('7422', { exact: true }))
        .toBeVisible();
      await expect
        .element(page.getByText(/Ask its administrator for the numbers/))
        .toBeVisible();
      await expect.element(messages).toHaveValue(7422);
      await expect.element(messages).toHaveAttribute('aria-invalid', 'true');
      await expect.element(files).toHaveValue(8443);
      await expect.element(files).not.toHaveAttribute('aria-invalid');
    });

    it('checks the entered ports and sends them with the request', async () => {
      const { sent } = await draw(otherPorts);
      await look();
      await messages.fill('17422');
      await expect.element(messages).not.toHaveAttribute('aria-invalid');
      await next.or(again).click();
      await same.click();
      await next.click();
      await connect.click();

      await expect.element(asks).toBeVisible();
      const ports = { messages_port: 17422, files_port: 8443 };
      expect(sent().map(({ dry }) => dry)).toEqual([true, true, true, false]);
      expect(sent()[0]?.body).not.toHaveProperty('messages_port');
      for (const { body } of sent().slice(1)) {
        expect(body).toMatchObject(ports);
      }
    });

    it('stays on the ports when the entered one fails too', async () => {
      const { sent } = await draw(otherPorts);
      await look();
      await messages.fill('27422');
      await next.or(again).click();

      await expect
        .element(page.getByText('27422', { exact: true }))
        .toBeVisible();
      await expect.element(messages).toHaveValue(27422);
      await expect.element(messages).toHaveAttribute('aria-invalid', 'true');
      expect(sent()).toHaveLength(2);
    });

    it.each(['', '0', '65536', '74.5'])(
      'checks nothing with the port "%s"',
      async (port) => {
        await draw(otherPorts);
        await look();
        await messages.fill(port);

        await expect
          .element(messages)
          .toHaveAccessibleDescription(/from 1 to 65535/);
        await expect.element(next.or(again)).toBeDisabled();
      },
    );

    it('comes back to the ports when one fails before the request', async () => {
      const { sent } = await draw(({ body }) =>
        body?.includes('parent_access') === true
          ? problem(422, 'core.resource/LINK_PORT_UNREACHABLE', {
              port: 'files',
              address: 'hq.example.com:8443',
            })
          : checked,
      );
      await toAccess();
      await connect.click();

      await expect.element(files).toHaveAttribute('aria-invalid', 'true');
      await expect.element(address).toHaveValue('hq.example.com');
      expect(sent().every(({ dry }) => dry)).toBe(true);
    });
  });

  it('names the servers below that block it', async () => {
    await draw(
      problem(409, 'core.resource/LINK_HAS_SERVERS_BELOW', {
        servers: 'lab, workshop',
      }),
    );
    await look();

    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent(/Other servers are connected below this one/);
    await expect
      .element(page.getByText('lab, workshop', { exact: true }))
      .toBeVisible();
  });

  // ADR-20261222-ayn rule 27.
  it('gives the place up only after the person confirms it', async () => {
    const { sent } = await draw(({ query, body }) => {
      if (query !== 'dry_run=true') return json(200, waiting);

      return body?.includes('replace_place') === true
        ? checked
        : problem(409, 'core.resource/LINK_HAS_PLACE', { place: 'praha/brno' });
    });
    await look();
    await same.click();
    await next.click();

    await expect
      .element(page.getByText(/gives up its place praha\/brno/))
      .toBeVisible();
    await expect
      .element(page.getByText(/arrive there as new devices/))
      .toBeVisible();
    await expect.element(connect).toBeDisabled();
    // The two checks change nothing, and the second one finds the fingerprint.
    expect(
      sent().map(({ dry, body }) => [dry, 'replace_place' in body]),
    ).toEqual([
      [true, false],
      [true, true],
    ]);

    await giveUp.click();
    await connect.click();
    await expect.element(asks).toBeVisible();
    expect(sent().at(-1)).toMatchObject({
      dry: false,
      body: { replace_place: true, fingerprint: ABOVE_FINGERPRINT },
    });
  });

  // The server got its place after the check of the address.
  it('asks to give up a place that appeared since', async () => {
    const { sent } = await draw(({ query, body }) => {
      if (query !== 'dry_run=true') return json(200, waiting);

      return body?.includes('parent_access') === true &&
        !body.includes('replace_place')
        ? problem(409, 'core.resource/LINK_HAS_PLACE', { place: 'praha/brno' })
        : checked;
    });
    await toAccess();
    await page.getByRole('radio', { name: /control all printers/ }).click();
    await connect.click();

    await expect
      .element(page.getByText(/gives up its place praha\/brno/))
      .toBeVisible();
    await expect.element(connect).toBeDisabled();
    await expect.element(page.getByRole('alert')).toBeVisible();
    expect(sent().every(({ dry }) => dry)).toBe(true);

    await giveUp.click();
    await connect.click();
    await expect.element(asks).toBeVisible();
    expect(sent().at(-1)?.body).toMatchObject({
      replace_place: true,
      parent_access: 'all',
    });
  });

  it('asks for no comparison without the certificates servers create', async () => {
    const { sent } = await draw(json(200, setupLinkOf()));
    await page.getByRole('button', { name: /^Encryption/ }).click();
    await page.getByRole('radio', { name: 'No encryption' }).click();
    await page
      .getByRole('checkbox', { name: /connection without encryption/ })
      .click();
    await look();
    await expect
      .element(page.getByText(/not encrypted, so there is no fingerprint/))
      .toBeVisible();
    await expect
      .element(page.getByText(/^Compare the fingerprint/))
      .not.toBeInTheDocument();
    await next.click();

    await expect.element(connect).toBeEnabled();
    expect(sent()[0]?.body).toMatchObject({
      tls: 'off',
      accept_cleartext: true,
    });
  });

  it('keeps the encryption of a server that has one', async () => {
    const link = setupLinkOf({ tls: 'auto' });
    const { sent } = await draw(undefined, { link });
    await toAccess();
    await connect.click();

    await expect.poll(sent).toHaveLength(3);
    for (const { body } of sent()) expect(body).not.toHaveProperty('tls');
    expect(sent()[2]?.body).toMatchObject({ fingerprint: ABOVE_FINGERPRINT });
  });

  it.each(['files', 'off'] as const)(
    'compares nothing when the server keeps an encryption with no fingerprint, %s',
    async (tls) => {
      const { sent } = await draw(json(200, setupLinkOf()), {
        link: setupLinkOf({ tls }),
      });
      await look();
      await expect
        .element(page.getByText(/no fingerprint to compare/))
        .toBeVisible();
      await next.click();

      await expect.element(connect).toBeVisible();
      expect(sent()[0]?.body).not.toHaveProperty('tls');
    },
  );

  it('lets the server above control the ticked printers', async () => {
    const { sent } = await draw(undefined, {
      printers: [
        printer('bench'),
        printer('attic'),
        printer('other', { actions: ['operate'] }),
        printer('far', { source: { module: 'fractal', path: ['lab'] } }),
      ],
    });
    await toAccess();
    await page.getByRole('radio', { name: /control selected ones/ }).click();
    await expect.element(connect).toBeDisabled();
    // Only its own printers, and only those the person administers.
    expect(
      page
        .getByRole('checkbox')
        .elements()
        .map((one) => one.closest('label')?.textContent.trim()),
    ).toEqual(['attic', 'bench']);

    await page.getByRole('searchbox').fill('ben');
    await page.getByRole('checkbox', { name: 'bench' }).click();
    await connect.click();
    await expect.poll(sent).toHaveLength(3);
    expect(sent()[2]?.body).toMatchObject({
      parent_access: 'selected',
      devices: ['bench'],
    });
  });

  // ADR-20261222-ayn rule 32: a tick the search hides is sent, so it is named.
  it('says how many selected printers the search hides', async () => {
    const { sent } = await draw(undefined, {
      printers: ['attic', 'bench'].map((id) => printer(id)),
    });
    await toAccess();
    await page.getByRole('radio', { name: /control selected ones/ }).click();
    await page.getByRole('checkbox', { name: 'attic' }).click();
    await expect.element(page.getByText('1 printer selected')).toBeVisible();

    const search = page.getByRole('searchbox');
    await search.fill('ben');
    await page.getByRole('checkbox', { name: 'bench' }).click();
    await expect
      .element(page.getByText('2 printers selected, 1 hidden by the search'))
      .toBeVisible();

    await search.fill('nothing');
    await expect.element(page.getByText('No printer matches')).toBeVisible();
    await expect
      .element(page.getByText('2 printers selected, 2 hidden by the search'))
      .toBeVisible();

    await connect.click();
    await expect
      .poll(() => sent().at(-1)?.body.devices)
      .toEqual(['attic', 'bench']);
  });

  // The API takes at most this many.
  it('lets no more than 1000 printers be selected', async () => {
    const { flow } = await draw(undefined, {
      printers: Array.from({ length: 1001 }, (_, at) =>
        printer(`p${String(at).padStart(4, '0')}`),
      ),
    });
    await toAccess();
    await page.getByRole('radio', { name: /control selected ones/ }).click();
    flow.draft.devices = Array.from(
      { length: 1000 },
      (_, at) => `p${String(at + 1).padStart(4, '0')}`,
    );
    await expect.element(connect).toBeEnabled();

    await page.getByRole('checkbox', { name: 'p0000' }).click();
    await expect
      .element(page.getByText(/1,001 printers.*most 1,000/))
      .toBeVisible();
    await expect.element(connect).toBeDisabled();

    await page.getByRole('checkbox', { name: 'p0000' }).click();
    await expect.element(connect).toBeEnabled();
  });

  it('draws only the printers near the visible part', async () => {
    await draw(undefined, {
      printers: Array.from({ length: 2000 }, (_, at) =>
        printer(`p${String(at)}`),
      ),
    });
    await toAccess();
    await page.getByRole('radio', { name: /control selected ones/ }).click();

    await expect
      .element(page.getByRole('checkbox', { name: 'p0', exact: true }))
      .toBeVisible();
    expect(page.getByRole('checkbox').elements().length).toBeLessThan(40);
  });

  it('shows the key to compare while it waits, and then that it is connected', async () => {
    const { refresh } = await draw();
    await expect.element(position(1)).toBeVisible();
    await toAccess();
    await connect.click();

    await expect.element(asks).toHaveFocus();
    await expect
      .element(page.getByRole('group', { name: 'Fingerprint of brno' }))
      .toMatchTextContent(/UABJ 7WVQ/);
    await expect.element(position(4)).toBeVisible();

    await refresh(connected);
    await expect
      .element(page.getByText('brno is connected to hq'))
      .toBeVisible();
    await expect
      .element(page.getByRole('link', { name: 'Show my servers' }))
      .toHaveAttribute('href', '/fractal');
    await expect.element(position(5)).toBeVisible();
  });

  // The keyboard and a screen reader keep their place (svelte-5.md).
  it('takes the focus to the step that opens by itself', async () => {
    const { refresh } = await draw(undefined, { link: waiting });
    (
      page
        .getByRole('button', { name: 'Cancel the request' })
        .element() as HTMLElement
    ).focus();

    await refresh(connected);

    await expect
      .element(page.getByRole('heading', { name: 'This server is connected' }))
      .toHaveFocus();
    await expect
      .element(page.getByText('Connected: step 5 of 5'))
      .toBeInTheDocument();
  });

  it('takes the focus to the port that failed', async () => {
    await draw(
      problem(422, 'core.resource/LINK_PORT_UNREACHABLE', {
        port: 'files',
        address: 'hq.example.com:8443',
      }),
    );
    await look();

    await expect
      .element(page.getByRole('spinbutton', { name: 'Port for files' }))
      .toHaveFocus();
  });

  it('comes back to a request that waits', async () => {
    await draw(undefined, { link: waiting });

    await expect.element(asks).toBeVisible();
  });

  it('starts from the first step on a server that is connected', async () => {
    await draw(undefined, { link: connected });

    await expect
      .element(page.getByText(/connected now, at the place hq\/brno/))
      .toBeVisible();
    await expect.element(address).toHaveValue('');
  });

  it('opens the help when nothing happens for a while', async () => {
    await draw(undefined, { link: waiting, helpAfterMs: 50 });

    await expect.element(page.getByText(/no firewall blocks/)).toBeVisible();
  });

  it('takes the request back after the person confirms it', async () => {
    const { left, oncancelled } = await draw(undefined, {
      link: waiting,
      leave: json(200, setupLinkOf()),
    });
    const cancel = page.getByRole('button', { name: 'Cancel the request' });
    await cancel.click();
    expect(left()).toEqual([]);

    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Cancel the request' })
      .click();
    await expect.poll(() => oncancelled.mock.calls.length).toBe(1);
    expect(left()).toHaveLength(2);
    expect(left()[0]).toBe('dry_run=true');
  });

  it('keeps waiting with the reason when the request cannot be taken back', async () => {
    const { oncancelled } = await draw(undefined, {
      link: waiting,
      leave: problem(502, 'core.internal/LINK_NOT_ANSWERING'),
    });
    await page.getByRole('button', { name: 'Cancel the request' }).click();
    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Cancel the request' })
      .click();

    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent('LINK_NOT_ANSWERING');
    expect(document.activeElement?.textContent).toMatch(/LINK_NOT_ANSWERING/);
    expect(oncancelled).not.toHaveBeenCalled();
  });

  it('says that it is connecting', async () => {
    await draw(
      joinedAs(
        setupLinkOf({ step: 'joining' }, { uplink: { state: 'joining' } }),
      ),
    );
    await toAccess();
    await connect.click();

    await expect
      .element(page.getByText('This server is connecting to hq.example.com.'))
      .toBeVisible();
  });

  it('says why while a denial it does not know keeps it connecting', async () => {
    await draw(
      joinedAs(
        setupLinkOf(
          { step: 'joining', reason: 'the reason', refusal: 'unavailable' },
          { uplink: { state: 'denied' } },
        ),
      ),
    );
    await toAccess();
    await connect.click();

    await expect
      .element(page.getByText('This server is connecting to hq.example.com.'))
      .toBeVisible();
    await expect
      .element(page.getByText(/cannot accept servers now/))
      .toBeVisible();
    await expect.element(page.getByText('the reason')).toBeVisible();
  });

  it.each([
    [
      'refused',
      { state: 'denied' },
      'hq.example.com refuses this server',
      /Give this server another name/,
      'Change the name',
    ],
    [
      'unreachable',
      { state: 'joining' },
      'This server does not reach hq.example.com',
      /hq.example.com does not answer. This server keeps trying/,
      'Change the settings',
    ],
  ] as const)(
    'explains %s and lets the person change the settings',
    async (step, uplink, title, advice, change) => {
      await draw(
        joinedAs(
          setupLinkOf(
            {
              step,
              reason: 'the reason',
              ...(step === 'refused' ? { refusal: 'collision' as const } : {}),
            },
            { uplink },
          ),
        ),
      );
      await toAccess();
      await connect.click();

      await expect.element(page.getByText(title)).toBeVisible();
      await expect.element(page.getByText(advice)).toBeVisible();
      await page.getByRole('button', { name: 'Details' }).click();
      await expect.element(page.getByText('the reason')).toBeVisible();

      await page.getByRole('button', { name: change }).click();
      await expect.element(address).toHaveValue('hq.example.com');
      if (step === 'refused') {
        await expect
          .element(page.getByLabelText('Name of this server'))
          .toHaveFocus();
      }
    },
  );

  it('follows the link although the answer to the join was lost', async () => {
    const asked = {
      step: 'waiting_for_approval',
      refusal: 'waiting',
      parent_access: 'view',
    } as const;
    const over = {
      node_id: 'brno',
      uplink: {
        state: 'denied',
        address: 'tls://hq.example.com:4222',
      },
    } as const;
    // The place the server had before the join is not the one it asked for.
    const link = setupLinkOf(
      { step: 'connected', parent_access: 'view' },
      {
        node_id: 'brno',
        uplink: { state: 'connected', address: 'tls://praha.example.com:4222' },
      },
    );
    const { refresh } = await draw(
      ({ query }) =>
        query === 'dry_run=true'
          ? checked
          : Promise.reject(new TypeError('the connection was cut')),
      { link },
    );
    await toAccess();
    await connect.click();
    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent(/may still be working on it/);
    await expect.element(connect).not.toBeInTheDocument();
    await expect
      .element(page.getByRole('button', { name: 'Check the state' }))
      .toBeEnabled();

    await refresh(setupLinkOf(asked, over));
    await expect.element(asks).toBeVisible();
  });

  // ADR-20261222-ayn rule 24.
  it('comes back to the step a reload left', async () => {
    const storage = tab();
    const first = await draw(undefined, { storage });
    await toAccess();
    await page
      .getByRole('radio', { name: 'See and control all printers' })
      .click();
    await expect.poll(storage.kept).toMatchObject({ access: 'all' });
    await first.unmount();

    const { sent } = await draw(undefined, { storage });
    await expect
      .element(
        page.getByRole('radio', { name: 'See and control all printers' }),
      )
      .toBeChecked();
    expect(sent()).toHaveLength(1);

    await connect.click();
    await expect.element(asks).toBeVisible();
    expect(storage.kept()).toBeNull();
  });

  it('asks again about a fingerprint that is another one after a reload', async () => {
    await draw(undefined, {
      storage: tab({
        step: 'access',
        address: 'hq.example.com',
        name: 'brno',
        same: 'AA:BB',
      }),
    });

    await expect.element(fingerprint).toBeVisible();
    await expect.element(same).not.toBeChecked();
  });

  it('sends what the server checked, whatever was edited meanwhile', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { flow, sent } = await draw(({ query, body }) => {
      if (query !== 'dry_run=true') return json(200, connected);

      return body?.includes('parent_access') === true
        ? new Promise((resolve) => {
            answer = resolve;
          })
        : checked;
    });
    await toAccess();
    await connect.click();
    await expect.poll(sent).toHaveLength(2);
    const choice = page
      .getByRole('radio', { name: 'See and control all printers' })
      .element() as HTMLElement;
    choice.focus();
    expect(document.activeElement).not.toBe(choice);

    flow.draft.access = 'all';
    answer(checked);
    await expect.poll(sent).toHaveLength(3);
    expect(sent()[2]?.body).toEqual(sent()[1]?.body);
    await expect
      .element(page.getByText(/sees the printers of this server and cannot/))
      .toBeVisible();
  });

  it('sends one join for two presses', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { sent } = await draw(({ query }) =>
      query === 'dry_run=true'
        ? checked
        : new Promise((resolve) => {
            answer = resolve;
          }),
    );
    await toAccess();
    await connect.dblClick();
    await expect.poll(() => sent().filter(({ dry }) => !dry)).toHaveLength(1);
    await expect
      .element(page.getByRole('button', { name: 'Back' }))
      .toBeDisabled();

    answer(json(200, waiting));
    await expect.element(asks).toBeVisible();
    expect(sent()).toHaveLength(3);
  });
});
