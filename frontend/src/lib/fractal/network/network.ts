// The Fractal network as this server knows it, built from two readings
// (ADR-20261222-ayn rules 7 to 12): the link, which says how the connections
// of this server are, and the list of nodes further below.
import {
  type LinkInstance,
  type LinkNode,
  nodeStateOf,
  type ServerConnection,
  serversBelow,
  uplinkStateOf,
} from '@prusa/connect-ui/data';
import type { components } from 'fractal-client';

import { hostOf } from '../wizard/carried-out';

export type NetworkNode = components['schemas']['Node'];

/** Every node below this server, with the place of this server itself. */
export interface NodeReading {
  readonly node: string;
  readonly items: readonly NetworkNode[];
}

/** Where a server stands, seen from this one. */
export type Relation = 'above' | 'self' | 'direct' | 'deeper';

/** What is under one server, without the server itself. */
export interface NetworkCounts {
  readonly servers: number;
  readonly printers: number;
  /** The connections that do not work. */
  readonly lost: number;
  /** The servers that wait for approval. */
  readonly waiting: number;
  /** One when the server above removed this one, which only its counts say. */
  readonly refused: number;
}

export interface NetworkServer {
  /**
   * What the page knows the server by. For a server below it is the path from
   * this server, such as `brno/lab`, which the Printers page filters by.
   */
  readonly key: string;
  /**
   * The address for a server above that has not said its name yet, and empty
   * when that is not known either.
   */
  readonly name: string;
  /** The place from the top of the network, such as `hq/brno/lab`. */
  readonly place: string;
  readonly relation: Relation;
  /**
   * The state of the connection that joins it to the network, seen from this
   * server. Undefined where this server has no reading of that connection: on
   * itself, on a server above the one directly above, and behind a connection
   * that is lost.
   */
  readonly state: ServerConnection | undefined;
  /** When it was last heard from, where the link says it. */
  readonly lastContact: string | undefined;
  /** The reading of the link, for a server directly below. */
  readonly node: LinkNode | undefined;
  /**
   * Whether anything here says what is under it. Without that a count of zero
   * means that it is not known yet.
   */
  readonly reported: boolean;
  readonly counts: NetworkCounts;
  readonly children: readonly NetworkServer[];
}

export interface Network {
  /** The server at the top, as far as this server knows. */
  readonly top: NetworkServer;
  readonly self: NetworkServer;
  /** The whole network, with the connection to the server above. */
  readonly counts: NetworkCounts;
  readonly servers: ReadonlyMap<string, NetworkServer>;
}

/** One line of the tree. */
export interface NetworkRow {
  readonly server: NetworkServer;
  /** How deep it is drawn, from zero. */
  readonly depth: number;
  /** Undefined for a row that never opens. */
  readonly open: boolean | undefined;
  /** Its place among the rows under the same server, from one. */
  readonly position: number;
  /** How many rows are under the same server. */
  readonly siblings: number;
}

/** The key of this server. */
export const SELF = '.';

// A server above has the key a relative path would give it.
const aboveKey = (steps: number): string =>
  Array.from({ length: steps }, () => '..').join('/');

const NOTHING: NetworkCounts = {
  servers: 0,
  printers: 0,
  lost: 0,
  waiting: 0,
  refused: 0,
};

const add = (a: NetworkCounts, b: NetworkCounts): NetworkCounts => ({
  servers: a.servers + b.servers,
  printers: a.printers + b.printers,
  lost: a.lost + b.lost,
  waiting: a.waiting + b.waiting,
  refused: a.refused + b.refused,
});

/** A node of the tree while it is put together. */
interface Draft {
  readonly name: string;
  readonly children: Map<string, Draft>;
  /** What the list of nodes says of the interfaces it reported. */
  reading?: NetworkNode;
  node?: LinkNode;
}

const draft = (name: string): Draft => ({ name, children: new Map() });

const segmentsOf = (path: string | undefined): string[] =>
  (path ?? '').split('/').filter((part) => part !== '');

const placeUnder = (root: Draft, segments: readonly string[]): Draft => {
  let at = root;
  for (const segment of segments) {
    let next = at.children.get(segment);
    if (next === undefined) {
      next = draft(segment);
      at.children.set(segment, next);
    }
    at = next;
  }

  return at;
};

const draftOf = (link: LinkInstance, nodes: NodeReading | undefined): Draft => {
  const root = draft('');
  const own = segmentsOf(nodes?.node);
  for (const item of nodes?.items ?? []) {
    const segments = segmentsOf(item.path);
    const below = own.every((part, at) => segments[at] === part);
    if (!below || segments.length === own.length) continue;
    placeUnder(root, segments.slice(own.length)).reading = item;
  }
  for (const node of link.nodes ?? []) placeUnder(root, [node.id]).node = node;

  return root;
};

// The link knows the printers of this server, and the list of nodes the ones
// further below. A name says nothing: a person may name a server like a printer.
const isPrinter = (one: Draft): boolean =>
  (one.node ?? one.reading)?.kind === 'printer';

// A node may keep an interface it no longer registers, and that one stays
// stale, so one current interface is enough. A server passes on what is under
// it, so a current node there is enough as well.
const isCurrent = (one: Draft): boolean =>
  (one.reading !== undefined && one.reading.stale < one.reading.interfaces) ||
  [...one.children.values()].some(isCurrent);

const isSilent = (one: Draft): boolean => (one.reading?.interfaces ?? 0) === 0;

// Rule 8. Behind a connection that does not work, everything is out of date,
// so nothing here tells whether a connection further down works.
const deeperStateOf = (
  one: Draft,
  above: ServerConnection | undefined,
): ServerConnection | undefined => {
  if (isCurrent(one)) return 'connected';

  return above === 'connected' && !isSilent(one) ? 'lost' : undefined;
};

const byName = new Intl.Collator(undefined, { numeric: true });

const countsOf = (
  drafts: readonly Draft[],
  servers: readonly NetworkServer[],
): NetworkCounts => {
  const printers = drafts.filter(
    (one) => isPrinter(one) && one.node?.admission !== 'revoked',
  ).length;

  return servers
    .filter((server) => server.state !== 'removed')
    .map((server): NetworkCounts => {
      if (server.state === 'waiting') return { ...NOTHING, waiting: 1 };

      return add(server.counts, {
        ...NOTHING,
        servers: 1,
        lost: server.state === 'lost' ? 1 : 0,
      });
    })
    .reduce(add, { ...NOTHING, printers });
};

/** The servers directly under one, with everything below them. */
const serversUnder = (
  parent: Draft,
  path: readonly string[],
  place: readonly string[],
  above: ServerConnection | undefined,
): NetworkServer[] =>
  [...parent.children.values()]
    .filter((one) => !isPrinter(one))
    .sort((a, b) => byName.compare(a.name, b.name))
    .map((one) => {
      const direct = path.length === 0;
      const state =
        one.node === undefined
          ? deeperStateOf(one, direct ? 'connected' : above)
          : nodeStateOf(one.node);
      const here = [...path, one.name];
      // A server that reports nothing hides no lost connection under it.
      const below = state ?? (isSilent(one) ? above : undefined);
      const children = serversUnder(one, here, place, below);

      return {
        key: here.join('/'),
        name: one.name,
        place: [...place, ...here].join('/'),
        relation: direct ? 'direct' : 'deeper',
        state,
        lastContact: one.node?.last_heartbeat,
        node: one.node,
        reported:
          state !== 'waiting' &&
          state !== 'removed' &&
          (one.children.size > 0 || !isSilent(one)),
        counts: countsOf([...one.children.values()], children),
        children,
      };
    });

/** Whether a person has to do something about the connection to this server. */
export const needsAttention = ({
  relation,
  state,
}: Pick<NetworkServer, 'relation' | 'state'>): boolean =>
  state === 'lost' ||
  state === 'waiting' ||
  // Nobody here removed the server above: it removed this one.
  (state === 'removed' && relation === 'above');

const everyServer = (server: NetworkServer): NetworkServer[] => [
  server,
  ...server.children.flatMap(everyServer),
];

/**
 * Whether this server joins no other server and lets none connect. A link that
 * does not run reports neither, so the address it was set up with counts too.
 */
export const isAlone = (link: LinkInstance): boolean =>
  link.procedure?.step === 'not_configured' &&
  link.procedure.address === undefined &&
  !link.accepting &&
  serversBelow(link).length === 0;

/**
 * The network around this server. Without the list of nodes it holds the
 * connections of this server alone, and so it does while the link is switched
 * off, when the list is a reading from before that.
 */
export const networkOf = (
  link: LinkInstance,
  nodes: NodeReading | undefined,
): Network => {
  const root = draftOf(link, link.enabled ? nodes : undefined);
  const above = uplinkStateOf(link);
  const path = segmentsOf(link.node_path);
  // A server that joins none has nothing above it, whatever place it once had.
  const place = above === undefined ? path.slice(-1) : path;
  const children = serversUnder(root, [], place, 'connected');
  const self: NetworkServer = {
    key: SELF,
    name: path.at(-1) ?? link.node_id ?? '',
    place: place.join('/'),
    relation: 'self',
    state: undefined,
    lastContact: undefined,
    node: undefined,
    reported: true,
    counts: countsOf([...root.children.values()], children),
    children,
  };

  // The names of the servers above, the nearest first. A server that never
  // got a place knows only the address of the one above.
  const names = place.slice(0, -1).reverse();
  if (above !== undefined && names.length === 0) {
    names.push(hostOf(link.uplink?.address ?? ''));
  }
  let top = self;
  names.forEach((name, at) => {
    top = {
      key: aboveKey(at + 1),
      name,
      place: place.slice(0, -1 - at).join('/'),
      relation: 'above',
      state: at === 0 ? above : undefined,
      lastContact: undefined,
      node: undefined,
      reported: false,
      counts: NOTHING,
      children: [top],
    };
  });

  const all = everyServer(top);
  const nearest = all.find((server) => server.key === aboveKey(1));

  return {
    top,
    self,
    counts: add(self.counts, {
      ...NOTHING,
      lost: nearest?.state === 'lost' ? 1 : 0,
      waiting: nearest?.state === 'waiting' ? 1 : 0,
      refused: nearest?.state === 'removed' ? 1 : 0,
    }),
    servers: new Map(all.map((server) => [server.key, server])),
  };
};

/**
 * The connections that need a person, for the menu and the head of the page
 * alike (rule 28). On a link that is switched off nobody expects one to work.
 */
export const problemsOf = (
  link: LinkInstance | undefined,
  nodes: NodeReading | undefined,
): Pick<NetworkCounts, 'lost' | 'waiting' | 'refused'> =>
  link?.enabled === true ? networkOf(link, nodes).counts : NOTHING;

/** Whether a connection further below needs a person. */
export const isTroubled = ({
  counts,
}: Pick<NetworkServer, 'counts'>): boolean =>
  counts.lost + counts.waiting + counts.refused > 0;

/** The lines of the tree while these servers are open. */
export const rowsOf = (
  network: Network,
  open: ReadonlySet<string>,
): NetworkRow[] => {
  const walk = (
    server: NetworkServer,
    depth: number,
    position: number,
    siblings: number,
  ): NetworkRow[] => {
    // The way down to this server is never closed.
    const above = server.relation === 'above';
    const shown = above || open.has(server.key);

    return [
      {
        server,
        depth,
        open: above || server.children.length === 0 ? undefined : shown,
        position,
        siblings,
      },
      ...(shown
        ? server.children.flatMap((child, at) =>
            walk(child, depth + 1, at + 1, server.children.length),
          )
        : []),
    ];
  };

  return walk(network.top, 0, 1, 1);
};

/** The server directly above one, as far as this server knows. */
export const aboveOf = (
  network: Network,
  server: NetworkServer,
): NetworkServer | undefined =>
  [...network.servers.values()].find((one) =>
    one.children.some((child) => child.key === server.key),
  );

/**
 * Why the state of the connection to a server further below is not known:
 * it reports nothing itself, or a connection above it does not work.
 */
export const unknownReasonOf = (
  network: Network,
  server: NetworkServer,
): 'silent' | 'behind' => {
  const above = aboveOf(network, server);
  if (above?.relation === 'deeper' && above.state === undefined) {
    return unknownReasonOf(network, above);
  }

  return above?.state === 'connected' ? 'silent' : 'behind';
};

/** What a person narrows the tree to. */
export interface NetworkFilter {
  readonly search: string;
  /** Only the servers whose connection needs a person (rule 12). */
  readonly problems: boolean;
}

export const isNarrowed = ({ search, problems }: NetworkFilter): boolean =>
  problems || search.trim() !== '';

/** The servers a filter leaves, as one flat list in the order of the tree. */
export const matchesOf = (
  network: Network,
  { search, problems }: NetworkFilter,
): NetworkRow[] => {
  const text = search.trim().toLocaleLowerCase();

  return [...network.servers.values()]
    .filter(
      (server) =>
        (!problems || needsAttention(server)) &&
        server.place.toLocaleLowerCase().includes(text),
    )
    .map((server, at, all) => ({
      server,
      depth: 0,
      open: undefined,
      position: at + 1,
      siblings: all.length,
    }));
};
