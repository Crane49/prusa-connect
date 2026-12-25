import { describe, expect, it } from 'vitest';

import { nodeStateOf, serversBelow, uplinkStateOf } from './link-state';
import type { LinkInstance, LinkNode } from './services/link';

const UUID = '0190a1b2-0000-7000-8000-00000000c1d2';

const node = (id: string, over: Partial<LinkNode> = {}): LinkNode => ({
  admission: 'admitted',
  alive: true,
  id,
  role: 'child',
  ...over,
});

describe('the state of a connection', () => {
  it('reads a server below by its admission first', () => {
    expect(nodeStateOf(node('a'))).toBe('connected');
    expect(nodeStateOf(node('a', { alive: false }))).toBe('lost');
    expect(nodeStateOf(node('a', { admission: 'pending' }))).toBe('waiting');
    expect(nodeStateOf(node('a', { admission: 'revoked' }))).toBe('removed');
  });

  it('reads the server above, and tells a wait from a refusal', () => {
    const stateOf = (
      state: NonNullable<LinkInstance['uplink']>['state'],
      refusal?: NonNullable<LinkInstance['procedure']>['refusal'],
    ) =>
      uplinkStateOf({
        uplink: { state },
        procedure: {
          step: 'refused',
          container: false,
          may_configure: true,
          ...(refusal === undefined ? {} : { refusal }),
        },
      });

    expect(uplinkStateOf(undefined)).toBeUndefined();
    expect(stateOf('not_configured')).toBeUndefined();
    expect(stateOf('connected')).toBe('connected');
    expect(stateOf('joining')).toBe('lost');
    expect(stateOf('lost')).toBe('lost');
    expect(stateOf('denied', 'waiting')).toBe('waiting');
    expect(stateOf('denied', 'credential')).toBe('lost');
    expect(stateOf('denied', 'removed')).toBe('removed');
    expect(uplinkStateOf({ uplink: { state: 'denied' } })).toBe('lost');
  });

  it('knows a printer by its kind and never by its identifier', () => {
    const named = [
      node('brno'),
      node(UUID, { kind: 'server' }),
      node('mk4', { kind: 'printer' }),
    ];

    expect(serversBelow({ nodes: named }).map(({ id }) => id)).toEqual([
      'brno',
      UUID,
    ]);
  });
});
