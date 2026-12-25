import { describe, expect, it } from 'vitest';

import { linkChangeOf } from './link-events';
import { hubEvent } from './stubs';

describe('linkChangeOf', () => {
  it('reads a server that joined, and whether it waits', () => {
    const joined = (admission: string) =>
      linkChangeOf(
        hubEvent('com.prusa.connect.link.node.joined', {
          link: 'link/fractal',
          node: 'brno',
          admission,
        }),
      );

    expect(joined('pending')).toEqual({
      kind: 'joined',
      server: 'brno',
      printer: false,
      waiting: true,
    });
    expect(joined('admitted')).toMatchObject({ waiting: false });
  });

  it('reads a connection that closed and opened again', () => {
    expect(
      linkChangeOf(
        hubEvent('com.prusa.connect.link.node.lost', { node: 'brno' }),
      ),
    ).toEqual({ kind: 'lost', server: 'brno', printer: false });
    expect(
      linkChangeOf(
        hubEvent('com.prusa.connect.link.node.returned', {
          node: 'mk4',
          kind: 'printer',
        }),
      ),
    ).toEqual({ kind: 'returned', server: 'mk4', printer: true });
  });

  it('reads the server above and the nodes below by their admission', () => {
    const changed = (payload: unknown) =>
      linkChangeOf(
        hubEvent(
          'com.prusa.connect.link.state.changed',
          payload,
          'link:fractal',
        ),
      );

    expect(
      changed({
        uplink: { state: 'denied' },
        nodes: [
          { id: 'brno', admission: 'pending' },
          { id: 'ostrava', admission: 'admitted' },
          { id: 'old', admission: 'revoked' },
          { admission: 'pending' },
        ],
      }),
    ).toEqual({
      kind: 'reading',
      link: 'link:fractal',
      above: false,
      waiting: ['brno'],
      admitted: ['ostrava'],
    });
    expect(changed({ uplink: { state: 'new' }, nodes: 1 })).toEqual({
      kind: 'reading',
      link: 'link:fractal',
      above: undefined,
      waiting: [],
      admitted: [],
    });
  });

  it('answers nothing for a frame it cannot read, or another event', () => {
    expect(
      linkChangeOf(hubEvent('com.prusa.connect.link.node.lost', null)),
    ).toBeUndefined();
    expect(
      linkChangeOf(
        hubEvent('com.prusa.connect.device.arrived', { node: 'brno' }),
      ),
    ).toBeUndefined();
  });
});
