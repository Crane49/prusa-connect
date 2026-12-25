import { describe, expect, it } from 'vitest';

import {
  LARGE_LINK,
  largeNodes,
  linkOf,
  nodeOf,
  NODES,
} from '../../../test/fractal-samples';
import {
  GROUP_THRESHOLD,
  type MapLayout,
  mapLayoutOf,
  type MapNode,
  type MapOptions,
  type MapServerNode,
  mapWindowOf,
  neighbourOf,
} from './map-layout';
import {
  isTroubled,
  type Network,
  networkOf,
  type NodeReading,
  SELF,
} from './network';

const names = Array.from({ length: GROUP_THRESHOLD + 1 }, (_, at) =>
  String(at + 1).padStart(2, '0'),
);

const top = (ids: readonly string[], lost: readonly string[] = []) =>
  networkOf(
    linkOf({
      node_id: 'hq',
      node_path: 'hq',
      uplink: { state: 'not_configured' },
      nodes: ids.map((id) =>
        nodeOf(id, { path: `hq/${id}`, alive: !lost.includes(id) }),
      ),
    }),
    undefined,
  );

const layoutOf = (network: Network, over: Partial<MapOptions> = {}) =>
  mapLayoutOf(network, {
    isOpen: (server) => server.key === SELF || isTroubled(server),
    problems: false,
    narrow: false,
    printers: undefined,
    ...over,
  });

const servers = (nodes: readonly MapNode[]): MapServerNode[] =>
  nodes.filter((node) => node.kind === 'server');
const keys = (nodes: readonly MapNode[]): string[] =>
  servers(nodes).map(({ server }) => server.key);
const groups = (nodes: readonly MapNode[]) =>
  nodes.filter((node) => node.kind === 'group');
const nodeAt = ({ nodes }: MapLayout, key: string): MapNode => {
  const found = nodes.find((node) => node.key === key);
  if (found === undefined) throw new Error(`no card ${key}`);

  return found;
};
const middleOf = ({ x, width }: MapNode): number => x + width / 2;

const small = networkOf(linkOf(), NODES);

describe('mapLayoutOf', () => {
  // ADR-20261222-ayn rule 13.
  it('draws the servers above as one card with the state of its connection', () => {
    const network = networkOf(
      linkOf({ node_path: 'world/hq/brno', uplink: { state: 'lost' } }),
      undefined,
    );
    const layout = layoutOf(network);

    expect(nodeAt(layout, 'anchor')).toMatchObject({
      server: { name: 'hq' },
      further: ['world'],
    });
    expect(nodeAt(layout, 'anchor').y).toBeLessThan(nodeAt(layout, SELF).y);
    expect(layout.edges.find(({ key }) => key === SELF)?.state).toBe('lost');
  });

  it('draws a server centred over the ones below it', () => {
    const layout = layoutOf(small);
    const first = nodeAt(layout, 'lab');
    const last = nodeAt(layout, 'zlin');

    expect(nodeAt(layout, 'workshop').y).toBe(first.y);
    expect(last.y).toBe(first.y);
    expect(middleOf(nodeAt(layout, SELF))).toBe(
      (middleOf(first) + middleOf(last)) / 2,
    );
  });

  it('draws what is below a server only while it is open', () => {
    expect(keys(layoutOf(small).nodes)).toEqual([
      SELF,
      'lab',
      'lab/desk',
      'lab/shelf',
      'workshop',
      'zlin',
    ]);
    expect(
      keys(layoutOf(small, { isOpen: ({ key }) => key === SELF }).nodes),
    ).toEqual([SELF, 'lab', 'workshop', 'zlin']);
    expect(keys(layoutOf(small, { isOpen: () => false }).nodes)).toEqual([
      SELF,
    ]);
  });

  // Rule 14: a line that several connections share would hide the lost one.
  it('gives every connection a line of its state from one card to the other', () => {
    const layout = layoutOf(small);
    const states = Object.fromEntries(
      layout.edges.map(({ key, state }) => [key, state]),
    );

    expect(states).toEqual({
      [SELF]: 'connected',
      lab: 'connected',
      'lab/desk': 'connected',
      'lab/shelf': 'lost',
      workshop: 'lost',
      zlin: 'waiting',
    });
    for (const edge of layout.edges) {
      const child = nodeAt(layout, edge.key);
      const parent = nodeAt(layout, child.parent ?? '');
      expect(edge.from.y).toBe(parent.y + parent.height);
      expect(edge.to).toEqual({ x: middleOf(child), y: child.y });
      // A mark of 20 px fits on the last part of the line.
      expect(edge.to.y - edge.mark.y).toBeGreaterThanOrEqual(20);
    }
    const lanes = layout.edges.map(({ lane }) => lane);
    expect(new Set(lanes).size).toBe(lanes.length);
  });

  it('stands the servers in columns on a narrow page', () => {
    const layout = layoutOf(small, { narrow: true });
    const ys = layout.nodes.map(({ y }) => y);

    expect(ys).toEqual([...ys].sort((a, b) => a - b));
    expect(new Set(ys).size).toBe(ys.length);
    expect(layout.width).toBeLessThan(420);
  });

  it('puts what needs a person first in a column, one lane for each state', () => {
    const layout = layoutOf(top(names.slice(1), ['09']));
    const below = layout.nodes.filter(({ parent }) => parent === SELF);

    expect(below).toHaveLength(GROUP_THRESHOLD);
    expect(below[0]?.key).toBe('09');
    expect(new Set(layout.edges.map(({ lane }) => lane))).toEqual(
      new Set([`${SELF}:lost`, `${SELF}:connected`]),
    );
    const start = (state: string) =>
      layout.edges.find((edge) => edge.state === state)?.from.x ?? 0;
    expect(start('lost')).toBeGreaterThan(start('connected'));
  });

  it('draws one server alone for an empty network', () => {
    const network = networkOf(
      linkOf({ uplink: { state: 'not_configured' }, nodes: [] }),
      undefined,
    );
    const { nodes, edges } = layoutOf(network);

    expect(keys(nodes)).toEqual([SELF]);
    expect(nodes).toHaveLength(1);
    expect(edges).toEqual([]);
  });

  // Rule 15.
  it(`draws each of ${String(GROUP_THRESHOLD)} servers below`, () => {
    const { nodes } = layoutOf(top(names.slice(1)));

    expect(groups(nodes)).toEqual([]);
    expect(servers(nodes)).toHaveLength(GROUP_THRESHOLD + 1);
  });

  it('draws one group for each state over the threshold', () => {
    const { nodes, edges } = layoutOf(
      networkOf(
        linkOf({
          nodes: names.map((id, at) =>
            nodeOf(id, at < 2 ? { admission: 'revoked' } : {}),
          ),
        }),
        undefined,
      ),
    );

    expect(keys(nodes)).toEqual([SELF]);
    expect(groups(nodes)).toMatchObject([
      { state: 'removed', servers: 2 },
      { state: 'connected', servers: GROUP_THRESHOLD - 1 },
    ]);
    expect(edges.map(({ state }) => state)).toContain('removed');
  });

  it('draws the servers with a problem beside the group', () => {
    const { nodes, edges } = layoutOf(top(names, ['03', '07']));

    expect(keys(nodes)).toEqual([SELF, '03', '07']);
    expect(groups(nodes)).toMatchObject([{ servers: GROUP_THRESHOLD - 1 }]);
    expect(edges.filter(({ state }) => state === 'lost')).toHaveLength(2);
  });

  it('draws a server with a problem further below beside the group', () => {
    const network = networkOf(
      linkOf({ nodes: [nodeOf('lab'), ...names.map((id) => nodeOf(id))] }),
      NODES,
    );

    expect(keys(layoutOf(network).nodes)).toEqual([
      SELF,
      'lab',
      'lab/desk',
      'lab/shelf',
      'workshop',
    ]);
  });

  it('groups 400 servers below two servers beside the lost ones', () => {
    const network = networkOf(LARGE_LINK, largeNodes());
    const { nodes } = layoutOf(network);
    const lost = [...network.servers.values()].filter(
      (server) => server.state === 'lost',
    );

    expect(groups(nodes).map(({ servers: count }) => count)).toEqual([
      200 - lost.filter(({ key }) => key.startsWith('brno/')).length,
      200 - lost.filter(({ key }) => key.startsWith('praha/')).length,
    ]);
    // This server, its two below and the lost ones.
    expect(servers(nodes)).toHaveLength(3 + lost.length);
  });

  it('leaves only the way to each problem when a person asks for that', () => {
    const { nodes } = layoutOf(small, { problems: true });

    expect(keys(nodes)).toEqual([SELF, 'lab', 'lab/shelf', 'workshop', 'zlin']);
  });

  it.each([
    ['400 servers', networkOf(LARGE_LINK, largeNodes()), false],
    ['a small network', small, false],
    ['a narrow page', small, true],
  ])('places no two cards over each other, with %s', (_, network, narrow) => {
    const { nodes, width, height } = layoutOf(network, { narrow });

    for (const [at, a] of nodes.entries()) {
      expect(a.x).toBeGreaterThanOrEqual(0);
      expect(a.x + a.width).toBeLessThanOrEqual(width);
      expect(a.y + a.height).toBeLessThanOrEqual(height);
      for (const b of nodes.slice(at + 1)) {
        const apart =
          a.x + a.width <= b.x ||
          b.x + b.width <= a.x ||
          a.y + a.height <= b.y ||
          b.y + b.height <= a.y;
        expect(apart).toBe(true);
      }
    }
  });
});

describe('neighbourOf', () => {
  it('goes the way a row is drawn', () => {
    const layout = layoutOf(small);

    expect(neighbourOf(layout, SELF, 'ArrowUp')).toBe('anchor');
    expect(neighbourOf(layout, SELF, 'ArrowDown')).toBe('lab');
    expect(neighbourOf(layout, 'lab', 'ArrowRight')).toBe('workshop');
    expect(neighbourOf(layout, 'zlin', 'ArrowLeft')).toBe('workshop');
    expect(neighbourOf(layout, 'zlin', 'ArrowRight')).toBeUndefined();
    expect(neighbourOf(layout, 'workshop', 'ArrowUp')).toBe(SELF);
    expect(neighbourOf(layout, 'workshop', 'ArrowDown')).toBeUndefined();
  });

  it('goes the way a column is drawn', () => {
    const layout = layoutOf(small, { narrow: true });

    expect(neighbourOf(layout, SELF, 'ArrowDown')).toBe('workshop');
    expect(neighbourOf(layout, 'workshop', 'ArrowDown')).toBe('zlin');
    expect(neighbourOf(layout, 'zlin', 'ArrowLeft')).toBe(SELF);
    expect(neighbourOf(layout, 'lab', 'ArrowRight')).toBe('lab/shelf');
    expect(neighbourOf(layout, 'lab/shelf', 'ArrowUp')).toBe('lab');
  });
});

describe('mapWindowOf', () => {
  const ids = Array.from({ length: 400 }, (_, at) => `site-${String(at)}`);
  const directly = layoutOf(top(ids, ids));
  // Every lost server is two levels below, under one of two.
  const deep: NodeReading = {
    node: 'hq',
    items: [
      ...['brno', 'praha'].map((id) => ({
        path: `hq/${id}`,
        kind: 'server' as const,
        connected: true,
        interfaces: 1,
        stale: 0,
      })),
      ...ids.map((id, at) => ({
        path: `hq/${at % 2 === 0 ? 'brno' : 'praha'}/${id}`,
        kind: 'server' as const,
        connected: false,
        interfaces: 1,
        stale: 1,
      })),
    ],
  };
  const further = layoutOf(networkOf(LARGE_LINK, deep));

  it.each([
    ['directly below', directly],
    ['two levels below', further],
  ])('holds a few of 400 lost servers %s, at any place', (_, layout) => {
    // Rule 16: each of them has a card of its own.
    expect(servers(layout.nodes).length).toBeGreaterThanOrEqual(401);

    const seen = new Set<string>();
    for (let y = 0; y < layout.height; y += 500) {
      const { nodes, edges } = mapWindowOf(
        layout,
        { left: 0, top: y, width: 1200, height: 800 },
        [SELF],
      );
      expect(nodes.length).toBeLessThan(35);
      expect(edges.length).toBeLessThan(40);
      expect(nodes.map(({ key }) => key)).toContain(SELF);
      for (const { key } of nodes) seen.add(key);
    }
    expect(seen.size).toBe(layout.nodes.length);
  });

  it('keeps the line that only passes the visible part', () => {
    const { nodes, edges } = mapWindowOf(
      directly,
      { left: 0, top: directly.height / 2, width: 1200, height: 100 },
      [],
    );

    expect(edges).toHaveLength(nodes.length + 1);
    expect(edges.at(-1)?.key).toBe(directly.edges.at(-1)?.key);
  });

  it('leaves out what is far to the side', () => {
    const layout = layoutOf(networkOf(LARGE_LINK, largeNodes()));
    const { nodes } = mapWindowOf(
      layout,
      { left: 0, top: 0, width: 10, height: layout.height },
      [],
    );

    expect(keys(nodes)).toContain('brno');
    expect(keys(nodes)).not.toContain('praha');
  });

  it('draws the end of a map that got shorter under the scroll', () => {
    const { nodes } = mapWindowOf(
      layoutOf(top(['01'])),
      { left: 0, top: 30_000, width: 800, height: 400 },
      [],
    );

    expect(keys(nodes)).toEqual([SELF, '01']);
  });
});
