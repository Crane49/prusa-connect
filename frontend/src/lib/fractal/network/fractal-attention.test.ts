import { beforeAll, describe, expect, it } from 'vitest';

import { startLocale } from '../../i18n';
import { linkOf, NODES, refusedAs } from '../../../test/fractal-samples';
import { fractalEntryOf } from './fractal-attention';
import { networkOf } from './network';

type Input = Parameters<typeof fractalEntryOf>[0];
type LinkInstance = Input['items'][number];

const nobody = { configure: false, connect: false, operate: false };
const administrator = { configure: true, connect: true, operate: true };

const link = (over: Partial<LinkInstance> = {}): LinkInstance => ({
  kind: 'link',
  name: 'fractal',
  type: 'com.github.aux.prusa3d.fractal-link',
  accepting: true,
  enabled: true,
  running: true,
  listeners: [],
  nodes: [],
  ...over,
});

const entry = (
  items: LinkInstance[],
  access: Input['access'] = administrator,
) => fractalEntryOf({ access, items, current: items[0] }, undefined);

describe('fractalEntryOf', () => {
  beforeAll(() => {
    startLocale(['en']);
  });

  // ADR-20261222-ayn rule 2.
  it('is there for a person who may configure links, and for one who sees a link', () => {
    expect(entry([])).toEqual({ count: undefined });
    expect(entry([link()], nobody)).toEqual({ count: undefined });
    expect(entry([], nobody)).toBeUndefined();
  });

  // Rule 28.
  it('counts the waiting servers and the connections that do not work', () => {
    const items = [
      link({
        uplink: { state: 'lost' },
        nodes: [
          { id: 'brno', role: 'child', admission: 'pending', alive: false },
          { id: 'cheb', role: 'child', admission: 'admitted', alive: false },
          { id: 'opava', role: 'child', admission: 'admitted', alive: true },
          { id: 'zlin', role: 'child', admission: 'revoked', alive: false },
          // A printer that is off is no lost connection.
          {
            id: '0c8f3a52-6f0e-4b1d-9a77-3f0e5a1c2d4b',
            role: 'child',
            kind: 'printer',
            admission: 'admitted',
            alive: false,
          },
        ],
      }),
    ];

    expect(entry(items)?.count).toEqual({
      value: 3,
      label: '3 servers need attention',
      tone: 'destructive',
    });
  });

  it('has the colour of a request while nothing is lost', () => {
    const waits = link({
      nodes: [
        { id: 'brno', role: 'child', admission: 'pending', alive: false },
      ],
    });

    expect(entry([waits])?.count?.tone).toBe('warning');
  });

  it('counts a server above that refuses this one', () => {
    expect(
      entry([
        link({ uplink: { state: 'denied' }, procedure: refusedAs('removed') }),
      ])?.count?.value,
    ).toBe(1);
  });

  it('counts the same problems as the head of the page', () => {
    const current = linkOf();
    const { counts } = networkOf(current, NODES);

    expect(counts).toMatchObject({ lost: 2, waiting: 1 });
    expect(
      fractalEntryOf(
        { access: administrator, items: [current], current },
        NODES,
      )?.count?.value,
    ).toBe(3);
  });

  it('counts nothing on a link that is switched off', () => {
    expect(
      entry([link({ enabled: false, uplink: { state: 'lost' } })])?.count,
    ).toBeUndefined();
  });
});
