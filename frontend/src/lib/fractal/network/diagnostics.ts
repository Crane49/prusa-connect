// What the Diagnostics section says about one server. The words `node` and
// `link` belong to this section alone (ADR-20261222-ayn rule 6).
import type { LinkInstance } from '@prusa/connect-ui/data';
import { formatNumber, translateFor } from '@prusa/connect-ui/i18n';
import type { KeyValueRow } from '@prusa/connect-ui/primitives';

import { APP_NAMESPACE } from '../../i18n';
import type { NetworkServer } from './network';
import { authorityNameOf, nameOf } from './words';

const t = translateFor(APP_NAMESPACE);
const KEY = 'app.fractal.network.diagnostics';

type Reading = readonly [id: string, value: string | undefined];

const lines = (values: readonly string[]): string | undefined =>
  values.length === 0 ? undefined : values.join('\n');

const listenersOf = (link: LinkInstance): string | undefined =>
  lines(
    (link.listeners ?? []).map(({ protocol, address, port }) =>
      port === undefined
        ? `${protocol} ${address}`
        : `${protocol} ${address}:${String(port)}`,
    ),
  );

const uplinkOf = ({ uplink }: LinkInstance): Reading[] => {
  if (uplink === undefined || uplink.state === 'not_configured') return [];
  const works = uplink.state === 'connected';

  return [
    ['above.address', uplink.address],
    ['above.fault', works ? undefined : uplink.fault_code],
    ['above.answer', works ? undefined : uplink.reason],
  ];
};

const readingsOf = (server: NetworkServer, link: LinkInstance): Reading[] => {
  switch (server.relation) {
    case 'self':
      return [
        ['version', link.module_version],
        ['nodeId', link.node_id],
        ['nodePath', link.node_path],
        ...uplinkOf(link),
        ['listeners', listenersOf(link)],
        [
          'messages',
          lines(
            (link.counters?.messages ?? []).map(
              ({ kind, outcome, count }) =>
                `${kind} ${outcome}: ${formatNumber(count)}`,
            ),
          ),
        ],
        [
          'drops',
          lines(
            (link.counters?.drops ?? []).map(
              ({ kind, reason, count }) =>
                `${kind} ${reason}: ${formatNumber(count)}`,
            ),
          ),
        ],
      ];
    case 'above':
      return [
        ['nodePath', server.place],
        // The link knows only the server directly above.
        ...(server.state === undefined ? [] : uplinkOf(link)),
      ];
    case 'direct':
      return [
        ['nodeId', server.node?.id ?? server.name],
        ['nodePath', server.node?.path ?? server.place],
        ['address', server.node?.address],
      ];
    case 'deeper':
      return [
        ['nodeId', server.name],
        ['nodePath', server.place],
      ];
  }
};

/** A fingerprint of the section, by the name the other server shows it under. */
export interface NamedFingerprint {
  readonly id: 'fingerprint' | 'authority';
  readonly server: string;
  readonly value: string;
  /** What it is for, on the one server that has two. */
  readonly use: string | undefined;
}

export const fingerprintsOf = (
  server: NetworkServer,
  link: LinkInstance,
): NamedFingerprint[] => {
  const self = server.relation === 'self';

  return (
    [
      [
        'fingerprint',
        nameOf(server),
        self ? link.public_key : server.node?.public_key,
      ],
      [
        'authority',
        authorityNameOf(link),
        self ? link.procedure?.authority_fingerprint : undefined,
      ],
    ] as const
  ).flatMap(([id, named, value]) =>
    value === undefined || value === ''
      ? []
      : [
          {
            id,
            server: named,
            value,
            use: self ? t(`${KEY}.${id}`) : undefined,
          },
        ],
  );
};

const COPYABLE = new Set(['nodeId', 'nodePath']);
const PROSE = new Set(['above.answer']);

/** The rows of the section. A value the API left out has no row (rule 23). */
export const diagnosticRows = (
  server: NetworkServer,
  link: LinkInstance,
): KeyValueRow[] =>
  readingsOf(server, link)
    .filter(([, value]) => value !== undefined && value !== '')
    .map(([id, value]) => ({
      id,
      label: t(`${KEY}.${id}`),
      value,
      mono: !PROSE.has(id),
      wrap: !PROSE.has(id),
      copyable: COPYABLE.has(id),
    }));

/** Where the documentation says what a code means. */
export const faultCodeHref = (documentation: string, code: string): string =>
  `${documentation}error-codes/#${code.toLowerCase().replaceAll(/[^a-z0-9]+/g, '-')}`;

/** The reading behind the section, as JSON for a support ticket. */
export const diagnosticsJson = (
  server: NetworkServer,
  link: LinkInstance,
  interfaces: readonly unknown[],
): string => {
  const { place, relation, state, counts } = server;
  const reading = {
    self: { link },
    above: { uplink: server.state === undefined ? undefined : link.uplink },
    direct: { node: server.node },
    deeper: {},
  }[relation];

  return JSON.stringify(
    {
      place,
      relation,
      state,
      ...(relation === 'above' ? {} : { counts }),
      ...reading,
      ...(interfaces.length === 0 ? {} : { interfaces }),
    },
    undefined,
    2,
  );
};
