import { describe, expect, it } from 'vitest';

import { refusedAs } from '../../../test/fractal-samples';
import { linkFaultOf } from './uplink-fault';

describe('linkFaultOf', () => {
  it('has nothing to say without a connection or while it works', () => {
    expect(linkFaultOf(undefined)).toBeUndefined();
    expect(
      linkFaultOf({ uplink: { state: 'not_configured' } }),
    ).toBeUndefined();
    expect(linkFaultOf({ uplink: { state: 'connected' } })).toBeUndefined();
  });

  it.each([
    ['joining', undefined, 'joining'],
    ['lost', undefined, 'lost'],
    ['denied', 'waiting', 'waiting'],
    ['denied', 'removed', 'removed'],
    ['denied', 'credential', 'credential'],
    ['denied', 'collision', 'collision'],
    ['denied', 'unavailable', 'unavailable'],
    ['denied', 'other', 'denied'],
    ['denied', undefined, 'denied'],
  ] as const)('reads %s with the refusal %s as %s', (state, refusal, fault) => {
    expect(
      linkFaultOf({
        uplink: { state },
        ...(refusal === undefined ? {} : { procedure: refusedAs(refusal) }),
      }),
    ).toBe(fault);
  });

  it('says that the address does not answer once the core gave it up', () => {
    expect(
      linkFaultOf({
        uplink: { state: 'joining' },
        procedure: {
          step: 'unreachable',
          container: false,
          may_configure: true,
        },
      }),
    ).toBe('unreachable');
  });
});
