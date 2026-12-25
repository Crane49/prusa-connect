// Fractal networks the stories and the tests of the Fractal page draw.
import {
  type LinkInstance,
  type LinkNode,
  type LinkProcedure,
} from '@prusa/connect-ui/data';

import type { Device } from '@prusa/connect-ui/domain';

import type { NetworkNode, NodeReading } from '../lib/fractal/network/network';
import type { FractalInterface } from '../lib/stores/fractal-network.svelte';
import { device, page } from './devices';
import { json } from './stub';

const MINUTE = 60_000;

/** The time the samples are read at. */
export const NOW = Date.parse('2026-12-22T10:00:00Z');

const ago = (minutes: number): string =>
  new Date(NOW - minutes * MINUTE).toISOString();

/** When the request of a server that asked just now ends. */
export const IN_A_DAY = new Date(NOW + 24 * 60 * MINUTE).toISOString();

export const nodeOf = (id: string, over: Partial<LinkNode> = {}): LinkNode => ({
  id,
  role: 'child',
  kind: 'server',
  admission: 'admitted',
  alive: true,
  path: `hq/brno/${id}`,
  address: '10.20.0.14:44312',
  public_key: 'UDXU4RCSJNZOIQHZNWXHXORDPRTGNJAHAHFRGZNEEJCPQTT2M7NLCNF4',
  last_heartbeat: ago(0),
  ...over,
});

export const linkOf = (over: Partial<LinkInstance> = {}): LinkInstance => ({
  accepting: true,
  module_version: '1.4.2',
  address: 'nats://hq.example:4222',
  enabled: true,
  kind: 'link',
  name: 'fractal',
  type: 'com.github.aux.prusa3d.fractal-link',
  running: true,
  node_id: 'brno',
  node_path: 'hq/brno',
  public_key: 'UABJ7WVQ2XQ3ZKDC4D3QXU7I6F5W5C2Y4V7Q9N1M8K0P6R3T5S2L1H4G',
  listeners: [
    { protocol: 'nats', address: '0.0.0.0', port: 4222 },
    { protocol: 'nats-leaf', address: '0.0.0.0', port: 7422 },
  ],
  counters: {
    messages: [{ kind: 'REP', outcome: 'handled', count: 48_211 }],
    drops: [{ kind: 'REP', reason: 'malformed', count: 2 }],
  },
  uplink: {
    state: 'connected',
    address: 'nats://hq.example:4222',
    connected_at: ago(60 * 26),
  },
  nodes: [
    nodeOf('lab'),
    nodeOf('workshop', { alive: false, last_heartbeat: ago(42) }),
    nodeOf('zlin', {
      admission: 'pending',
      alive: false,
      expires_at: IN_A_DAY,
    }),
  ],
  ...over,
});

/** The fingerprint of the authority of the server above, as both servers show it. */
export const ABOVE_FINGERPRINT =
  'B7:1D:44:E9:80:36:5A:CF:12:6B:F8:93:0E:A5:7C:21:D6:4F:88:3B:C0:59:E2:17:6A:9D:34:FB:05:78:AE:62';

/** What a server without the extension would install. */
export const INSTALL: NonNullable<LinkProcedure['install']> = {
  module: 'github.com/prusa3d/fractal-link',
  version: '1.0.0',
  requests: {
    permissions: ['observe', 'operate', 'read_storage'],
    listen: [
      {
        name: 'files',
        network: 'tcp',
        port: 8443,
        why: 'the servers below fetch the files this server shares over HTTPS',
      },
    ],
    data: true,
  },
};

/** What a link says of a request the server above answered with a refusal. */
export const refusedAs = (
  refusal: NonNullable<LinkProcedure['refusal']>,
): LinkProcedure => ({
  step: refusal === 'waiting' ? 'waiting_for_approval' : 'refused',
  container: false,
  may_configure: true,
  refusal,
});

/** A server between accept, join and leave, as each of the three answers it. */
export const setupLinkOf = (
  procedure: Partial<LinkProcedure> = {},
  over: Partial<LinkInstance> = {},
): LinkInstance =>
  linkOf({
    accepting: false,
    nodes: [],
    uplink: { state: 'not_configured' },
    procedure: {
      step: 'not_configured',
      container: false,
      may_configure: true,
      authority_fingerprint:
        '3A:5F:0C:91:7E:22:B4:68:D0:19:AC:43:57:8B:E6:F1:02:9D:C8:75:3E:B1:60:4A:97:FD:28:06:5B:CE:84:1F',
      ...procedure,
    },
    ...over,
  });

/** What a server that accepts others answers. */
export const acceptedLinkOf = (container = false): LinkInstance =>
  setupLinkOf(
    {
      container,
      address: 'hq.example.com',
      tls: 'auto',
      ports: [
        { name: 'join', port: 4222, protocol: 'tcp', purpose: 'join' },
        { name: 'messages', port: 7422, protocol: 'tcp', purpose: 'messages' },
      ],
    },
    { accepting: true },
  );

const printer = (at: number): string =>
  `0c8f3a52-6f0e-4b1d-9a77-${at.toString(16).padStart(12, '0')}`;

const reported = (
  path: string,
  connected = true,
  kind: NetworkNode['kind'] = 'server',
): NetworkNode => ({
  path,
  kind,
  connected,
  interfaces: 2,
  stale: connected ? 0 : 2,
});

export const NODES: NodeReading = {
  node: 'hq/brno',
  items: [
    reported('hq/brno/lab'),
    reported(`hq/brno/lab/${printer(1)}`, true, 'printer'),
    reported('hq/brno/lab/desk'),
    reported(`hq/brno/lab/desk/${printer(2)}`, true, 'printer'),
    reported('hq/brno/lab/shelf', false),
    reported(`hq/brno/lab/shelf/${printer(3)}`, false, 'printer'),
    reported('hq/brno/workshop', false),
    reported(`hq/brno/workshop/${printer(4)}`, false, 'printer'),
  ],
};

/** The top of a network with two servers under it and `count` below those. */
export const LARGE_LINK: LinkInstance = linkOf({
  node_id: 'hq',
  node_path: 'hq',
  uplink: { state: 'not_configured' },
  nodes: ['brno', 'praha'].map((id) => nodeOf(id, { path: `hq/${id}` })),
});

export const largeNodes = (count = 400): NodeReading => ({
  node: 'hq',
  items: Array.from({ length: count }, (_, at) => {
    const path = `hq/${at % 2 === 0 ? 'brno' : 'praha'}/site-${String(at + 1)}`;
    const connected = at % 57 !== 0;

    return [
      reported(path, connected),
      reported(`${path}/${printer(at)}`, connected, 'printer'),
    ];
  }).flat(),
});

/** The printers a node reading lists, as this server holds them. */
export const devicesOf = ({ node, items }: NodeReading): Device[] =>
  items
    .filter(({ kind }) => kind === 'printer')
    .map(({ path, connected }, at) => {
      const below = path.slice(node.length + 1).split('/');

      return device({
        id: below.at(-1) ?? '',
        name: `Printer ${String(at + 1)}`,
        connected,
        state: { '/state': ['PRINTING', 'READY', 'IDLE'][at % 3] ?? 'IDLE' },
        source: { module: 'fractal', path: below.slice(0, -1) },
      });
    });

export const INTERFACES: FractalInterface[] = [
  {
    node: 'hq/brno/lab',
    interface: 'ContentStore1',
    instance: 'local',
    status: 'OK',
    updated_at: NOW,
    props: { rootHash: 'b7d1' },
  },
  {
    node: 'hq/brno/lab',
    interface: 'ContentStore1',
    instance: 'archive',
    status: 'STALE',
    updated_at: NOW - 90 * MINUTE,
    props: { rootHash: '09ac' },
  },
];

export const MOUNT = '/api/v1/modules/com.github.aux.prusa3d.fractal-link';

/** What the core answers about one network, keyed as a stub's routes are. */
export const fractalAnswers = ({
  link = linkOf(),
  nodes = NODES,
  allowed = true,
}: {
  link?: LinkInstance | undefined;
  nodes?: NodeReading;
  /** Whether the person may configure and operate the link. */
  allowed?: boolean;
} = {}): Record<string, Response> => ({
  'GET /api/v1/links': json(200, { items: [link] }),
  // The answer to a caller, so it says who asks and not what the link is.
  'GET /api/v1/links/fractal': json(200, {
    ...link,
    procedure: {
      step: 'not_configured',
      container: false,
      ...link.procedure,
      may_configure: allowed,
    },
  }),
  'POST /api/v1/access/check': json(200, { allowed }),
  'GET /api/v1/devices': json(200, page(devicesOf(nodes))),
  [`GET ${MOUNT}/nodes`]: json(200, {
    ...nodes,
    total: nodes.items.length,
    truncated: false,
  }),
  ...Object.fromEntries(
    ['hq/brno/lab/shelf', 'hq%2Fbrno%2Flab%2Fshelf'].map((path) => [
      `GET ${MOUNT}/nodes/${path}`,
      json(200, {
        node: 'hq/brno/lab/shelf',
        items: [
          {
            ...INTERFACES[1],
            node: 'hq/brno/lab/shelf',
          },
        ],
        total: 1,
        truncated: false,
      }),
    ]),
  ),
  // The stories' core keys a path as it was sent, the stub client as decoded.
  ...Object.fromEntries(
    ['hq/brno/lab', 'hq%2Fbrno%2Flab'].map((path) => [
      `GET ${MOUNT}/nodes/${path}`,
      json(200, {
        node: 'hq/brno/lab',
        items: INTERFACES,
        total: INTERFACES.length,
        truncated: false,
      }),
    ]),
  ),
});
