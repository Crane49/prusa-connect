import { Link } from '@prusa/connect-ui/data';
import { bind } from 'fractal-client';
import { describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import {
  acceptedLinkOf,
  devicesOf,
  fractalAnswers,
  linkOf,
  MOUNT,
  nodeOf,
  NODES,
  NOW,
  setupLinkOf,
  refusedAs,
} from '../../../test/fractal-samples';
import {
  type Handler,
  json,
  problem,
  type Routes,
  stubClient,
} from '../../../test/stub';
import { FractalInterfaces } from '../../stores/fractal-network.svelte';
import type { NetworkActions } from './actions';
import { networkOf, type NodeReading, SELF } from './network';
import { printersByServerOf } from './printers';
import ServerDetail from './server-detail.svelte';

const INTERFACES = `GET ${MOUNT}/nodes/hq/brno/lab`;
const decision = (id: string, act: string): string =>
  `POST /api/v1/links/fractal/nodes/${id}/${act}`;

const draw = async (
  key: string,
  {
    reading = linkOf(),
    routes = {},
    allowed = true,
    actions,
    nodes = NODES,
  }: {
    reading?: ReturnType<typeof linkOf>;
    routes?: Routes;
    allowed?: boolean;
    actions?: NetworkActions;
    nodes?: NodeReading;
  } = {},
) => {
  const stub = stubClient({
    ...fractalAnswers({ link: reading, allowed }),
    ...routes,
  });
  const link = new Link(stub.client);
  await Promise.all([link.load(), link.readAccess()]);
  const shown = (at: string, now = reading) => {
    const network = networkOf(now, nodes);
    const server = network.servers.get(at);
    if (server === undefined) throw new Error(`no server ${at}`);

    return { network, server, reading: now };
  };
  const { rerender } = await render(ServerDetail, {
    props: {
      ...shown(key),
      link,
      interfaces: new FractalInterfaces(bind(stub.client)),
      printers: printersByServerOf(devicesOf(nodes)),
      now: NOW,
      documentation: 'https://docs.example/',
      printersHref: (one?: string) => `/printers?server=${one ?? ''}`,
      actions,
    },
  });

  return {
    stub,
    link,
    rerender: (at: string, now?: ReturnType<typeof linkOf>) =>
      rerender(shown(at, now)),
  };
};

const openDiagnostics = () =>
  page.getByRole('button', { name: 'Diagnostics' }).click();

describe('ServerDetail', () => {
  it('shows the state, the last contact, the counts and the way to the printers', async () => {
    await draw('workshop');

    await expect
      .element(page.getByRole('heading', { name: 'workshop' }))
      .toBeVisible();
    await expect
      .element(page.getByText('Connection lost', { exact: true }))
      .toBeVisible();
    await expect
      .element(page.getByText('Last contact 42 minutes ago'))
      .toBeVisible();
    await expect
      .element(page.getByRole('alert'))
      .toMatchTextContent(
        /cannot reach workshop. Check that workshop runs.*on purpose, remove it/,
      );
    await expect.element(page.getByText('1 not reporting')).toBeVisible();
    await expect
      .element(page.getByRole('link', { name: 'Show the printers' }))
      .toHaveAttribute('href', '/printers?server=workshop');
  });

  it('says nothing about a lost server while the link here does not run', async () => {
    await draw('workshop', { reading: linkOf({ running: false }) });

    await expect
      .element(page.getByText(/cannot reach/))
      .not.toBeInTheDocument();
  });

  it('says that the name of a removed server stays refused', async () => {
    await draw('plzen', {
      reading: linkOf({
        nodes: [nodeOf('plzen', { admission: 'revoked', alive: false })],
      }),
    });

    await expect.element(page.getByText('Removed, name refused')).toBeVisible();
  });

  it.each([SELF, '..'])(
    'offers another name in the panel %s once the server above refuses this one',
    async (key) => {
      const onChangeName = vi.fn();
      await draw(key, {
        reading: linkOf({
          procedure: refusedAs('removed'),
          uplink: {
            state: 'denied',
            address: 'nats://hq.example:4222',
          },
        }),
        actions: { onChangeName },
      });

      await page.getByRole('button', { name: 'Change the name' }).click();
      expect(onChangeName).toHaveBeenCalledOnce();
    },
  );

  it('offers only the request while this server waits for the one above', async () => {
    const onDisconnect = vi.fn();
    const onJoin = vi.fn();
    await draw(SELF, {
      reading: linkOf({
        node_path: '',
        procedure: refusedAs('waiting'),
        uplink: {
          state: 'denied',
          address: 'nats://hq.example:4222',
        },
      }),
      actions: { onDisconnect, onJoin, onChangeAccess: vi.fn() },
    });

    await page.getByRole('button', { name: 'Show the request' }).click();
    expect(onJoin).toHaveBeenCalledOnce();
    await page.getByRole('button', { name: 'Cancel the request' }).click();
    expect(onDisconnect).toHaveBeenCalledOnce();
    await expect
      .element(page.getByRole('button', { name: /^Change what/ }))
      .not.toBeInTheDocument();
    await expect
      .element(page.getByRole('button', { name: 'Disconnect', exact: true }))
      .not.toBeInTheDocument();
  });

  // ADR-20261222-ayn rule 22.
  it('reads the interfaces only once Diagnostics opens', async () => {
    const { stub } = await draw('lab');

    await expect
      .element(page.getByRole('button', { name: 'Diagnostics' }))
      .toHaveAttribute('aria-expanded', 'false');
    expect(stub.count(INTERFACES)).toBe(0);

    await openDiagnostics();

    await expect
      .element(page.getByRole('cell', { name: 'archive' }))
      .toBeVisible();
    await expect.element(page.getByText('Out of date')).toBeVisible();
    expect(stub.count(INTERFACES)).toBe(1);

    const first = page.getByRole('button', { name: 'ContentStore1' }).first();
    await first.click();
    await expect.element(first).toHaveAttribute('aria-expanded', 'true');
    await expect.element(page.getByText(/rootHash.*b7d1/)).toBeVisible();
  });

  it('shows no interfaces and no action to a person who may not operate the link', async () => {
    const { stub } = await draw('lab', { allowed: false });
    await openDiagnostics();

    await expect.element(page.getByText('Node path')).toBeVisible();
    await expect
      .element(page.getByRole('heading', { name: 'Fractal interfaces' }))
      .not.toBeInTheDocument();
    await expect
      .element(page.getByRole('button', { name: 'Remove' }))
      .not.toBeInTheDocument();
    expect(stub.count(INTERFACES)).toBe(0);
  });

  // Rule 23.
  it('has no row for a value the API does not give', async () => {
    const { last_heartbeat, public_key, address, ...bare } = nodeOf('lab');
    expect([last_heartbeat, public_key, address]).not.toContain(undefined);
    await draw('lab', { reading: linkOf({ nodes: [bare] }) });
    await openDiagnostics();

    await expect.element(page.getByText('Node path')).toBeVisible();
    for (const absent of [
      'Last contact',
      "Fingerprint of this server's key",
      'Address',
    ]) {
      await expect
        .element(page.getByText(absent, { exact: true }))
        .not.toBeInTheDocument();
    }
  });

  // Rule 19.
  it('approves a waiting server after showing its fingerprint', async () => {
    const approve = decision('zlin', 'approve');
    const { stub } = await draw('zlin', {
      routes: { [approve]: json(200, linkOf()) },
    });

    await page.getByRole('button', { name: 'Approve' }).click();
    const dialog = page.getByRole('alertdialog');
    await expect
      .element(dialog.getByRole('group', { name: 'Fingerprint of zlin' }))
      .toMatchTextContent(/UDXU 4RCS/);
    await expect
      .element(
        dialog.getByText(/zlin shows under Connect to a server, at the step/),
      )
      .toBeVisible();
    expect(stub.count(approve)).toBe(0);

    await dialog.getByRole('button', { name: 'Approve' }).click();
    await vi.waitFor(() => {
      expect(stub.count(approve)).toBe(1);
    });
  });

  it('says why a decision was refused', async () => {
    const refuse: Handler = () => problem(409, 'core.link/NOT_WAITING');
    await draw('zlin', { routes: { [decision('zlin', 'reject')]: refuse } });

    await page.getByRole('button', { name: 'Reject' }).click();
    const dialog = page.getByRole('alertdialog');
    await expect
      .element(
        dialog.getByText(
          /keeps sending its request until somebody cancels it on zlin/,
        ),
      )
      .toBeVisible();
    await dialog.getByRole('button', { name: 'Reject' }).click();

    await expect.element(page.getByRole('alert')).toBeVisible();
  });

  it('leaves the refusal about one server out of the panel of another', async () => {
    const refuse: Handler = () => problem(409, 'core.link/NOT_WAITING');
    const { link, rerender } = await draw('zlin', {
      routes: { [decision('zlin', 'reject')]: refuse },
    });
    await link.reject('zlin');
    await expect.element(page.getByRole('alert')).toBeVisible();

    await rerender('lab');

    await expect
      .element(page.getByRole('heading', { name: 'lab' }))
      .toBeVisible();
    await expect.element(page.getByRole('alert')).not.toBeInTheDocument();
  });

  // The wizard of the other server tells the person to compare it with this.
  it('shows its two fingerprints under Diagnostics as the other server does', async () => {
    await draw(SELF, {
      reading: setupLinkOf({ address: 'tls://hq.example.com:4222' }),
    });
    await openDiagnostics();

    const authority = page.getByRole('group', {
      name: 'Fingerprint other servers compare Fingerprint of hq.example.com',
    });
    await expect.element(authority).toMatchTextContent(/3A 5F 0C/);
    const key = page.getByRole('group', {
      name: "Fingerprint of this server's key Fingerprint of brno",
    });
    await expect.element(key).toMatchTextContent(/UABJ 7WVQ/);
  });

  it('reads the interfaces again when this server gets another place', async () => {
    const moved = `GET ${MOUNT}/nodes/ostrava/brno`;
    const answer = (node: string) =>
      json(200, { node, items: [], total: 0, truncated: false });
    const { stub, rerender } = await draw(SELF, {
      routes: {
        [`GET ${MOUNT}/nodes/hq/brno`]: answer('hq/brno'),
        [moved]: answer('ostrava/brno'),
      },
    });
    await openDiagnostics();
    await expect.element(page.getByText(/holds no interface/)).toBeVisible();

    await rerender(SELF, linkOf({ node_path: 'ostrava/brno' }));

    await expect.poll(() => stub.count(moved)).toBe(1);
    await expect.element(page.getByText(/holds no interface/)).toBeVisible();
  });

  // Rule 8.
  it.each([
    ['lab/hub', /reports nothing/],
    ['workshop/desk', /connection to a server above this one is lost/],
  ])('says why the state of %s is not known', async (key, reason) => {
    await draw(key, {
      nodes: {
        node: 'hq/brno',
        items: [
          {
            path: 'hq/brno/lab/hub',
            kind: 'server',
            connected: false,
            interfaces: 0,
            stale: 0,
          },
          {
            path: 'hq/brno/workshop/desk',
            kind: 'server',
            connected: false,
            interfaces: 1,
            stale: 1,
          },
        ],
      },
    });

    await expect.element(page.getByText('State not known')).toBeVisible();
    await expect.element(page.getByText(reason)).toBeVisible();
  });

  it('says when the connection above opened, which is no last contact', async () => {
    await draw('..', {
      reading: linkOf({
        uplink: { state: 'lost', connected_at: '2026-12-21T08:00:00Z' },
      }),
    });

    await expect
      .element(page.getByText('Connection opened', { exact: true }))
      .toBeVisible();
    await expect.element(page.getByText(/Last/)).not.toBeInTheDocument();
  });

  // Rule 9. The list of servers has no time, so the panel reads one server.
  it('says how old the data of a lost server further below is', async () => {
    const shelf = `GET ${MOUNT}/nodes/hq/brno/lab/shelf`;
    const { stub } = await draw('lab/shelf', {
      routes: {
        [shelf]: json(200, {
          node: 'hq/brno/lab/shelf',
          items: [90, 25].map((minutes, at) => ({
            node: 'hq/brno/lab/shelf',
            interface: 'ContentStore1',
            instance: String(at),
            status: 'STALE',
            updated_at: NOW - minutes * 60_000,
          })),
          total: 2,
          truncated: false,
        }),
      },
    });

    await expect
      .element(page.getByText('Last data 25 minutes ago'))
      .toBeVisible();
    expect(stub.count(shelf)).toBe(1);
  });

  it('removes a server after saying that its name stays refused', async () => {
    const revoke = decision('lab', 'revoke');
    const { stub } = await draw('lab', {
      routes: { [revoke]: json(200, linkOf()) },
    });

    await page.getByRole('button', { name: 'Remove' }).click();
    const dialog = page.getByRole('alertdialog');
    await expect
      .element(dialog.getByText(/its name stays refused here/))
      .toBeVisible();
    await dialog.getByRole('button', { name: 'Remove' }).click();

    await vi.waitFor(() => {
      expect(stub.count(revoke)).toBe(1);
    });
  });

  it('sends a person to the server above one that is further below', async () => {
    await draw('lab/desk');

    await expect
      .element(page.getByText(/use the server directly above it: lab\./))
      .toBeVisible();
    await expect
      .element(page.getByRole('button', { name: 'Remove' }))
      .not.toBeInTheDocument();
  });

  // Rule 20.
  it('offers the acts on this server only when something is behind them', async () => {
    await draw(SELF);
    await expect
      .element(page.getByRole('button', { name: /server above/ }))
      .not.toBeInTheDocument();
  });

  it('calls the acts on this server', async () => {
    const onDisconnect = vi.fn();
    await draw(SELF, { actions: { onDisconnect } });

    await page
      .getByRole('button', { name: 'Disconnect from the server above' })
      .click();

    expect(onDisconnect).toHaveBeenCalledOnce();
  });

  it('shows what another server needs to connect here', async () => {
    const onChangeSettings = vi.fn();
    await draw(SELF, {
      reading: acceptedLinkOf(),
      actions: { onChangeSettings },
    });

    await expect
      .element(page.getByText('hq.example.com', { exact: true }))
      .toBeVisible();
    await expect
      .element(
        page.getByRole('group', { name: 'Fingerprint of hq.example.com' }),
      )
      .toMatchTextContent(/3A 5F 0C/);
    // The wizard of the other server asks for the numbers by these names.
    for (const [name, port] of [
      ['Port for requests to connect', '4222/tcp'],
      ['Port for messages', '7422/tcp'],
    ] as const) {
      await expect.element(page.getByText(name)).toBeVisible();
      await expect.element(page.getByText(port)).toBeVisible();
    }
    await page.getByRole('button', { name: 'Change these settings' }).click();
    expect(onChangeSettings).toHaveBeenCalledOnce();
  });

  it.each(['files', 'off'] as const)(
    'shows no fingerprint nobody compares, with the encryption %s',
    async (tls) => {
      await draw(SELF, {
        reading: setupLinkOf(
          { address: 'hq.example.com', tls },
          { accepting: true },
        ),
      });

      await expect
        .element(page.getByText('hq.example.com', { exact: true }))
        .toBeVisible();
      await expect
        .element(page.getByRole('group', { name: /^Fingerprint of/ }))
        .not.toBeInTheDocument();
    },
  );

  it('has no section for the other servers with nothing to say in it', async () => {
    await draw(SELF);

    await expect
      .element(
        page.getByRole('heading', { name: 'Connection to the server above' }),
      )
      .toBeVisible();
    await expect
      .element(
        page.getByRole('heading', { name: 'Connections from other servers' }),
      )
      .not.toBeInTheDocument();
  });

  it('says the version of the Fractal extension under Diagnostics', async () => {
    await draw(SELF);
    await openDiagnostics();

    await expect.element(page.getByText('1.4.2')).toBeVisible();
  });

  // A link that does not run reports no server above.
  it.each([
    ['unreachable', 1],
    ['not_configured', 0],
  ] as const)(
    'offers to disconnect while the link does not run, at the step %s',
    async (step, buttons) => {
      const reading = setupLinkOf(
        { step, address: 'brno.example.com' },
        { enabled: false, running: false },
      );
      delete reading.uplink;
      await draw(SELF, { reading, actions: { onDisconnect: vi.fn() } });
      await expect
        .element(page.getByRole('heading', { name: 'brno' }))
        .toBeVisible();

      expect(
        page
          .getByRole('button', { name: 'Disconnect from the server above' })
          .elements(),
      ).toHaveLength(buttons);
    },
  );

  // Rule 21.
  it('explains the fault of the connection above', async () => {
    await draw(SELF, {
      reading: linkOf({
        procedure: refusedAs('collision'),
        uplink: {
          state: 'denied',
          address: 'nats://hq.example:4222',
          fault_code: 'com.prusa.fractal/NODE_ID_IN_USE',
          reason: 'node id in use',
        },
      }),
    });
    await expect
      .element(page.getByText(/Give this server another name/))
      .toBeVisible();

    await openDiagnostics();
    await expect
      .element(page.getByRole('link', { name: /NODE_ID_IN_USE/ }))
      .toHaveAttribute(
        'href',
        'https://docs.example/error-codes/#com-prusa-fractal-node-id-in-use',
      );
    await expect.element(page.getByText('node id in use')).toBeVisible();
    await expect.element(page.getByText('REP handled: 48,211')).toBeVisible();
  });
});
