import type { LinkInstance, LinkNode } from '@prusa/connect-ui/data';
import { describe, expect, it } from 'vitest';

import { refusedAs } from '../../../test/fractal-samples';
import {
  isAlone,
  matchesOf,
  type NetworkNode,
  networkOf,
  type NodeReading,
  rowsOf,
  SELF,
} from './network';

const printer = (last: number): string =>
  `0190a1b2-0000-7000-8000-${String(last).padStart(12, '0')}`;

const below = (id: string, over: Partial<LinkNode> = {}): LinkNode => ({
  admission: 'admitted',
  alive: true,
  id,
  role: 'child',
  kind: 'server',
  ...over,
});

/** A printer connected to this server. */
const ownPrinter = (last: number, over: Partial<LinkNode> = {}): LinkNode =>
  below(printer(last), { kind: 'printer', ...over });

const linkOf = (over: Partial<LinkInstance> = {}): LinkInstance => ({
  accepting: true,
  enabled: true,
  kind: 'link',
  listeners: [],
  name: 'fractal',
  node_id: 'brno',
  node_path: 'hq/brno',
  nodes: [],
  running: true,
  type: 'fractal',
  uplink: { state: 'connected' },
  ...over,
});

const at = (path: string, connected = true): NetworkNode => ({
  path,
  kind: 'server',
  connected,
  interfaces: 1,
  stale: connected ? 0 : 1,
});

/** A printer under a server further below. */
const printerAt = (path: string, connected = true): NetworkNode => ({
  ...at(path, connected),
  kind: 'printer',
});

/** A server that reports no interface of its own, as the list answers it. */
const silent = (path: string, connected = false): NetworkNode => ({
  path,
  kind: 'server',
  connected,
  interfaces: 0,
  stale: 0,
});

const reading = (...items: NetworkNode[]): NodeReading => ({
  node: 'hq/brno',
  items,
});

const states = (link: LinkInstance, nodes?: NodeReading) =>
  Object.fromEntries(
    [...networkOf(link, nodes).servers.values()].map((server) => [
      server.key,
      server.state,
    ]),
  );

describe('isAlone', () => {
  const left = (...nodes: LinkNode[]): LinkInstance =>
    linkOf({
      accepting: false,
      node_path: 'brno',
      nodes,
      procedure: {
        container: false,
        may_configure: true,
        step: 'not_configured',
      },
    });

  // The link of a server that left goes on running, with its printers in it.
  it('counts no printer of this server as a connection', () => {
    expect(isAlone(left(ownPrinter(1), ownPrinter(2)))).toBe(true);
  });

  it('is false while the link still knows a server below', () => {
    expect(isAlone(left(ownPrinter(1), below('lab')))).toBe(false);
  });
});

describe('networkOf', () => {
  it('puts this server under the ones above it and over the ones below', () => {
    const network = networkOf(
      linkOf({ node_path: 'hq/cz/brno', nodes: [below('lab')] }),
      { node: 'hq/cz/brno', items: [at('hq/cz/brno/lab/desk')] },
    );

    expect(
      rowsOf(network, new Set([SELF, 'lab'])).map(({ server, depth }) => [
        depth,
        server.key,
        server.relation,
        server.place,
      ]),
    ).toEqual([
      [0, '../..', 'above', 'hq'],
      [1, '..', 'above', 'hq/cz'],
      [2, '.', 'self', 'hq/cz/brno'],
      [3, 'lab', 'direct', 'hq/cz/brno/lab'],
      [4, 'lab/desk', 'deeper', 'hq/cz/brno/lab/desk'],
    ]);
  });

  it('is the top itself where it joins no server', () => {
    const { top, self } = networkOf(
      linkOf({ node_path: 'hq', uplink: { state: 'not_configured' } }),
      undefined,
    );

    expect(top).toBe(self);
    expect(self.name).toBe('hq');
  });

  it('shows a server above it waits for, before it knows the name', () => {
    const network = networkOf(
      linkOf({
        node_path: '',
        procedure: refusedAs('waiting'),
        uplink: {
          state: 'denied',
          address: 'nats://hq.example:4222',
        },
      }),
      undefined,
    );

    expect(network.top).toMatchObject({
      name: 'hq.example',
      relation: 'above',
      state: 'waiting',
    });
    expect(network.self.name).toBe('brno');
    expect(network.counts.waiting).toBe(1);
  });

  it('says that the server above refuses this one, and calls it not lost', () => {
    const { counts } = networkOf(
      linkOf({
        uplink: { state: 'denied' },
        procedure: refusedAs('removed'),
        nodes: [],
      }),
      undefined,
    );

    expect(counts).toMatchObject({ lost: 0, waiting: 0, refused: 1 });
  });

  it('reads the connections of this server from the link', () => {
    expect(
      states(
        linkOf({
          uplink: { state: 'lost' },
          nodes: [
            below('a'),
            below('b', { alive: false }),
            below('c', { admission: 'pending', alive: false }),
            below('d', { admission: 'revoked', alive: false }),
          ],
        }),
        // The copy may be older than the link.
        reading(at('hq/brno/a', false)),
      ),
    ).toEqual({
      '..': 'lost',
      '.': undefined,
      a: 'connected',
      b: 'lost',
      c: 'waiting',
      d: 'removed',
    });
  });

  // ADR-20261222-ayn rule 8.
  it('shows a deeper server as lost only while the server above it is current', () => {
    const link = linkOf({ nodes: [below('a'), below('b', { alive: false })] });

    expect(
      states(
        link,
        reading(
          at('hq/brno/a/up'),
          at('hq/brno/a/down', false),
          at('hq/brno/a/down/under', false),
          at('hq/brno/b/under', false),
        ),
      ),
    ).toMatchObject({
      'a/up': 'connected',
      'a/down': 'lost',
      'a/down/under': undefined,
      'b/under': undefined,
    });
  });

  it('takes a server the list leaves out from what is under it', () => {
    expect(
      states(
        linkOf({ nodes: [below('a')] }),
        reading(
          at('hq/brno/a/x/one'),
          at('hq/brno/a/y/one', false),
          at('hq/ostrava/z'),
        ),
      ),
    ).toEqual({
      '..': 'connected',
      '.': undefined,
      a: 'connected',
      'a/x': 'connected',
      'a/x/one': 'connected',
      'a/y': undefined,
      'a/y/one': 'lost',
    });
  });

  it('never shows a server that reports nothing itself as lost', () => {
    const link = linkOf({ nodes: [below('a'), below('b', { alive: false })] });

    expect(
      states(
        link,
        reading(
          silent('hq/brno/a/hub'),
          at('hq/brno/a/hub/site', false),
          silent('hq/brno/a/hub/inner'),
          at('hq/brno/a/hub/inner/site', false),
          silent('hq/brno/b/hub'),
          at('hq/brno/b/hub/site', false),
        ),
      ),
    ).toMatchObject({
      'a/hub': undefined,
      'a/hub/site': 'lost',
      'a/hub/inner': undefined,
      'a/hub/inner/site': 'lost',
      'b/hub': undefined,
      'b/hub/site': undefined,
    });
  });

  it('takes a node with one current interface as current', () => {
    const live = (path: string): NetworkNode => ({
      path,
      kind: 'server',
      connected: false,
      interfaces: 3,
      stale: 1,
    });

    expect(
      states(
        linkOf({ nodes: [below('a')] }),
        reading(
          silent('hq/brno/a/hub'),
          live(`hq/brno/a/hub/${printer(1)}`),
          live('hq/brno/a/site'),
        ),
      ),
    ).toMatchObject({ 'a/hub': 'connected', 'a/site': 'connected' });
  });

  it('takes a server as connected while anything under it is current', () => {
    expect(
      states(
        linkOf({ nodes: [below('a')] }),
        reading(at('hq/brno/a/hub', false), at('hq/brno/a/hub/site')),
      ),
    ).toMatchObject({ 'a/hub': 'connected', 'a/hub/site': 'connected' });
  });

  it('leaves out the list further below while the link is switched off', () => {
    expect(
      states(
        linkOf({
          enabled: false,
          running: false,
          uplink: { state: 'not_configured' },
        }),
        reading(at('hq/brno/a'), at('hq/brno/a/x')),
      ),
    ).toEqual({ '.': undefined });
  });

  it('counts the servers and printers under each server', () => {
    const { self, servers } = networkOf(
      linkOf({
        nodes: [
          below('a'),
          below('new', { admission: 'pending' }),
          below('old', { admission: 'revoked' }),
          ownPrinter(1, { alive: false }),
        ],
      }),
      reading(
        printerAt(`hq/brno/${printer(1)}`, false),
        printerAt(`hq/brno/a/${printer(2)}`),
        printerAt(`hq/brno/a/lab/${printer(3)}`, false),
        printerAt(`hq/brno/a/lab/${printer(4)}`),
        at('hq/brno/old/under', false),
      ),
    );

    expect(self.counts).toEqual({
      servers: 2,
      printers: 4,
      lost: 0,
      waiting: 1,
      refused: 0,
    });
    expect(servers.get('a')?.counts).toMatchObject({ servers: 1, printers: 3 });
    // A printer is a count and never a row.
    expect([...servers.keys()]).not.toContain(printer(1));
  });

  // A person may name a server with a UUID, as every printer is named.
  it('takes a server named like a printer as a server', () => {
    const [waiting, joined, deeper] = [printer(1), printer(2), printer(3)];
    const { self, servers } = networkOf(
      linkOf({
        nodes: [
          below(waiting, { admission: 'pending', alive: false }),
          below(joined),
        ],
      }),
      reading(at(`hq/brno/${joined}`), at(`hq/brno/${joined}/${deeper}`)),
    );

    expect(servers.get(waiting)?.state).toBe('waiting');
    expect(servers.get(joined)?.state).toBe('connected');
    expect(servers.get(`${joined}/${deeper}`)?.state).toBe('connected');
    expect(self.counts).toMatchObject({ servers: 2, printers: 0, waiting: 1 });
  });

  // ADR-20261222-ayn rule 11.
  it('says on a closed row what is wrong under it', () => {
    const network = networkOf(
      linkOf({
        uplink: { state: 'lost' },
        nodes: [below('a'), below('b', { alive: false })],
      }),
      reading(at('hq/brno/a/x', false), at('hq/brno/a/x/y', false)),
    );

    const rows = rowsOf(network, new Set([SELF]));
    expect(rows.map(({ server, open }) => [server.key, open])).toEqual([
      ['..', undefined],
      ['.', true],
      ['a', false],
      ['b', undefined],
    ]);
    expect(network.servers.get('a')?.counts.lost).toBe(1);
    expect(network.self.counts.lost).toBe(2);
    // The head counts the connection to the server above as well.
    expect(network.counts.lost).toBe(3);
  });

  // A server that said nothing yet must not read as one with no printer.
  it('tells a server that reported nothing from one with nothing under it', () => {
    const { servers } = networkOf(
      linkOf({
        nodes: [
          below('a'),
          below('b'),
          below('c'),
          below('d', { admission: 'pending', alive: false }),
        ],
      }),
      reading(at('hq/brno/a'), silent('hq/brno/b', true)),
    );
    const reported = ['.', '..', 'a', 'b', 'c', 'd'].map(
      (key) => servers.get(key)?.reported,
    );

    expect(reported).toEqual([true, false, true, false, false, false]);
  });

  it('orders the servers the way a person counts', () => {
    const { self } = networkOf(
      linkOf({ nodes: [below('farm-10'), below('farm-9'), below('Atelier')] }),
      undefined,
    );

    expect(self.children.map(({ name }) => name)).toEqual([
      'Atelier',
      'farm-9',
      'farm-10',
    ]);
  });
});

describe('matchesOf', () => {
  const network = networkOf(
    linkOf({
      nodes: [
        below('a'),
        below('b', { alive: false }),
        below('c', { admission: 'pending' }),
        below('d', { admission: 'revoked' }),
      ],
    }),
    reading(at('hq/brno/a/Lab', false), at('hq/brno/a/desk')),
  );
  const keys = (search: string, problems: boolean) =>
    matchesOf(network, { search, problems }).map(({ server }) => server.key);

  // ADR-20261222-ayn rule 12.
  it('leaves only the servers with a problem', () => {
    expect(keys('', true)).toEqual(['a/Lab', 'b', 'c']);
  });

  it('finds a server by its name or its place', () => {
    expect(keys(' lab ', false)).toEqual(['a/Lab']);
    expect(keys('brno/a', false)).toEqual(['a', 'a/desk', 'a/Lab']);
    expect(keys('desk', true)).toEqual([]);
  });
});
