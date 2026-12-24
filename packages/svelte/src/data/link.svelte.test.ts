import type { StreamEvent } from '@prusa/connect';
import { describe, expect, it, vi } from 'vitest';

import { createLink, type Link } from './link.svelte';
import type { LinkClient, LinkInstance, LinkNode } from './services/link';
import { fakeClock, hubEvent, settled, StubApiError } from './stubs';

const nodeOf = (
  id: string,
  admission: 'admitted' | 'pending',
  alive = true,
): LinkNode => ({
  address: `https://${id}.example`,
  admission,
  alive,
  id,
  last_heartbeat: '2026-09-12T00:00:00Z',
  latency_ms: 12,
  public_key: `key-${id}`,
  role: 'child',
});

const linkOf = (
  name: string,
  nodes: readonly LinkNode[] = [],
): LinkInstance => ({
  accepting: true,
  address: 'https://parent.example',
  enabled: true,
  listeners: [],
  enrolment: 'inherit',
  kind: 'link',
  mode: 'parent',
  name,
  node_id: 'node-self',
  nodes: [...nodes],
  public_key: 'key-self',
  running: true,
  type: 'fractal',
});

interface Calls {
  list: number;
  read: string[];
  decided: string[];
}

const stubClient = (
  rows: readonly LinkInstance[],
  refuse?: StubApiError,
): { client: LinkClient; calls: Calls } => {
  const calls: Calls = { list: 0, read: [], decided: [] };
  const held = [...rows];
  const decide = (
    decision: string,
    path: { name: string; id: string },
    change: (nodes: readonly LinkNode[]) => LinkNode[],
  ): Promise<LinkInstance> => {
    if (refuse) return Promise.reject(refuse);
    calls.decided.push(`${decision} ${path.id}`);
    const at = held.findIndex((row) => row.name === path.name);
    const found = held[at];
    if (found === undefined) throw new Error('unreachable');
    const changed = { ...found, nodes: change(found.nodes ?? []) };
    held[at] = changed;

    return Promise.resolve(changed);
  };
  const client: LinkClient = {
    listLinks: () => {
      calls.list += 1;

      return Promise.resolve({ items: [...held] });
    },
    getLink: (request) => {
      calls.read.push(request.path.name);
      const found = held.find((row) => row.name === request.path.name);
      if (!found) throw new StubApiError('core.registry/NOT_FOUND', 404);

      return Promise.resolve(found);
    },
    approveLinkNode: (request) =>
      decide('approve', request.path, (nodes) =>
        nodes.map((node) =>
          node.id === request.path.id
            ? { ...node, admission: 'admitted' as const }
            : node,
        ),
      ),
    rejectLinkNode: (request) =>
      decide('reject', request.path, (nodes) =>
        nodes.filter((node) => node.id !== request.path.id),
      ),
    revokeLinkNode: (request) =>
      decide('revoke', request.path, (nodes) =>
        nodes.map((node) =>
          node.id === request.path.id
            ? { ...node, admission: 'revoked' as const, alive: false }
            : node,
        ),
      ),
    checkAccess: (request) =>
      Promise.resolve({
        actions: [],
        allowed: request.body.action === 'operate_resource',
        authorization_epoch: 1,
      }),
  };

  return { client, calls };
};

const REQUEST_CHANGED = 'core.resource/LINK_REQUEST_CHANGED';

describe('Link', () => {
  it('starts unread, which is not the same as a server with no link', () => {
    const { client } = stubClient([]);
    const store = createLink(client);

    expect(store.loaded).toBe(false);
    expect(store.declared).toBe(false);
    expect(store.enabled).toBe(false);
  });

  it('reads the link with its mode, its enrolment and its key', async () => {
    const { client } = stubClient([linkOf('fractal')]);
    const store = createLink(client);

    await store.load();

    expect(store.loaded).toBe(true);
    expect(store.declared).toBe(true);
    expect(store.mode).toBe('parent');
    expect(store.enrolment).toBe('inherit');
    expect(store.publicKey).toBe('key-self');
    expect(store.running).toBe(true);
  });

  // svelte-data.md: two readers of the same list cost one request.
  it('costs one request however many readers ask at once', async () => {
    const { client, calls } = stubClient([linkOf('fractal')]);
    const store = createLink(client);

    await Promise.all([store.load(), store.load()]);

    expect(calls.list).toBe(1);
  });

  it('separates the nodes that are alive from the ones waiting', async () => {
    const { client } = stubClient([
      linkOf('fractal', [
        nodeOf('node-a', 'admitted'),
        nodeOf('node-b', 'pending', false),
      ]),
    ]);
    const store = createLink(client);

    await store.load();

    expect(store.nodes).toHaveLength(2);
    expect(store.alive.map((node) => node.id)).toEqual(['node-a']);
    expect(store.pending.map((node) => node.id)).toEqual(['node-b']);
    expect(store.alive[0]?.latency_ms).toBe(12);
  });

  it('admits a waiting node and replaces the row from the answer', async () => {
    const { client, calls } = stubClient([
      linkOf('fractal', [nodeOf('node-b', 'pending')]),
    ]);
    const store = createLink(client);
    await store.load();

    await store.approve('node-b');

    expect(calls.decided).toEqual(['approve node-b']);
    expect(calls.list).toBe(1);
    expect(store.pending).toEqual([]);
    expect(store.approving('node-b')).toBe(false);
  });

  it('sends the key a person compared, and none when there is none', async () => {
    const { client } = stubClient([
      linkOf('fractal', [nodeOf('node-b', 'pending')]),
    ]);
    const approve = vi.spyOn(client, 'approveLinkNode');
    const store = createLink(client);
    await store.load();

    await store.approve('node-b', 'key-b');
    await store.approve('node-b');

    const path = { name: 'fractal', id: 'node-b' };
    expect(approve.mock.calls.map(([request]) => request)).toEqual([
      { path, body: { public_key: 'key-b' } },
      { path },
    ]);
  });

  it('reads the link again when another request waits under the name', async () => {
    const { client, calls } = stubClient(
      [linkOf('fractal', [nodeOf('node-b', 'pending')])],
      new StubApiError(REQUEST_CHANGED, 409),
    );
    const store = createLink(client);
    await store.load();

    expect(await store.approve('node-b', 'key-b')).toBe(false);

    expect(calls.list).toBe(2);
    expect(store.refusalOf('node-b')?.code).toBe(REQUEST_CHANGED);
  });

  it('reports a refusal by its code and never as a sentence', async () => {
    const { client } = stubClient(
      [linkOf('fractal', [nodeOf('node-b', 'pending')])],
      new StubApiError('core.auth/ACCESS_DENIED', 403),
    );
    const store = createLink(client);
    await store.load();

    await store.approve('node-b');

    expect(store.refusalOf('node-b')?.code).toBe('core.auth/ACCESS_DENIED');
    expect(store.refusalOf('node-b')?.status).toBe(403);

    // The next tick of the page must not take the refusal away.
    await store.load();
    expect(store.refusalOf('node-b')?.code).toBe('core.auth/ACCESS_DENIED');
    store.dismissRefusal('node-b');
    expect(store.refusalOf('node-b')).toBeUndefined();
  });

  it('keeps each refusal with the server it is about', async () => {
    const { client } = stubClient(
      [
        linkOf('fractal', [
          nodeOf('node-a', 'pending'),
          nodeOf('node-b', 'pending'),
        ]),
      ],
      new StubApiError('core.auth/ACCESS_DENIED', 403),
    );
    const store = createLink(client);
    await store.load();

    await store.approve('node-a');
    expect(store.refusalOf('node-b')).toBeUndefined();

    await store.approve('node-b');
    store.dismissRefusal('node-b');
    expect(store.refusalOf('node-a')?.status).toBe(403);

    const again = store.approve('node-a');
    expect(store.refusalOf('node-a')).toBeUndefined();
    await again;
    store.reset();
    expect(store.refusalOf('node-a')).toBeUndefined();
  });

  it('rejects a waiting server and removes an admitted one', async () => {
    const { client, calls } = stubClient([
      linkOf('fractal', [
        nodeOf('node-a', 'admitted'),
        nodeOf('node-b', 'pending'),
      ]),
    ]);
    const rejected: string[] = [];
    const store = createLink(client, {
      onReject: (node) => rejected.push(node),
    });
    await store.load();

    expect(await store.reject('node-b')).toBe(true);
    const removing = store.revoke('node-a');
    expect(store.deciding('node-a')).toBe('revoke');
    expect(await removing).toBe(true);

    expect(rejected).toEqual(['node-b']);
    expect(calls.decided).toEqual(['reject node-b', 'revoke node-a']);
    expect(store.nodes.map((node) => [node.id, node.admission])).toEqual([
      ['node-a', 'revoked'],
    ]);
    expect(store.deciding('node-a')).toBeUndefined();
  });

  it('never puts the row from before a decision back', async () => {
    const { client, calls } = stubClient([
      linkOf('fractal', [nodeOf('node-b', 'pending')]),
    ]);
    const old = await client.listLinks();
    let answer: (page: typeof old) => void = () => undefined;
    const list = client.listLinks;
    const store = createLink(client);
    await store.load();
    client.listLinks = () =>
      new Promise((resolve) => {
        answer = resolve;
      });

    const reading = store.load();
    client.listLinks = list;
    await store.approve('node-b');
    answer(old);
    await reading;

    expect(store.pending).toEqual([]);
    expect(calls.list).toBe(3);
  });

  it('reads once for a burst of events, and again after a read under way', async () => {
    const clock = fakeClock();
    const { client, calls } = stubClient([linkOf('fractal')]);
    const store = createLink(client, { timers: clock });
    let tell: (event: StreamEvent) => void = () => undefined;
    const stop = store.watch({
      subscribe: (listener) => {
        tell = listener;

        return () => undefined;
      },
    });
    const lost = hubEvent('com.prusa.connect.link.node.lost', { node: 'a' });

    tell(hubEvent('com.prusa.connect.device.arrived', {}, 'device:a'));
    expect(clock.pending).toBe(0);

    tell(lost);
    tell(lost);
    clock.advance(250);
    await settled();
    expect(calls.list).toBe(1);

    tell(lost);
    void store.load();
    clock.advance(250);
    await settled();
    expect(calls.list).toBe(3);

    tell(lost);
    stop();
    expect(clock.pending).toBe(0);
  });

  it('reads what this person may do', async () => {
    const { client } = stubClient([]);
    const store = createLink(client);

    expect(store.access).toEqual({
      configure: false,
      connect: false,
      operate: false,
    });
    expect(store.accessRead).toBe(false);
    await store.readAccess();
    expect(store.accessRead).toBe(true);
    expect(store.access).toEqual({
      configure: false,
      connect: false,
      operate: true,
    });

    client.checkAccess = () => Promise.reject(new StubApiError('x', 500));
    await store.readAccess();
    expect(store.access).toEqual({
      configure: false,
      connect: false,
      operate: false,
    });
  });

  // ADR-20261222-ayn rule 3.
  it.each([true, false])(
    'takes who may connect from the link, %s',
    async (may) => {
      const { client, calls } = stubClient([
        {
          ...linkOf('fractal'),
          procedure: {
            step: 'connected',
            container: false,
            may_configure: may,
          },
        },
      ]);
      // The right to configure the kind says nothing about the rest.
      client.checkAccess = () =>
        Promise.resolve({
          actions: [],
          allowed: !may,
          authorization_epoch: 1,
        });
      const store = createLink(client);
      await store.readAccess();

      expect(calls.read).toEqual(['fractal']);
      expect(store.access.connect).toBe(may);
      expect(store.access.configure).toBe(!may);
    },
  );

  it('keeps the other rights when the link does not say who may connect', async () => {
    const { client } = stubClient([linkOf('fractal')]);
    const store = createLink(client);
    await store.readAccess();
    expect(store.access).toMatchObject({ connect: false, operate: true });

    client.getLink = () => Promise.reject(new StubApiError('x', 404));
    await store.readAccess();
    expect(store.access).toMatchObject({ connect: false, operate: true });
  });

  it('forgets everything on a reset, with a read under way', async () => {
    const { client } = stubClient([linkOf('fractal')]);
    const store = createLink(client);
    await store.load();
    await store.readAccess();

    const reading = store.load();
    store.reset();
    await reading;

    expect(store.loaded).toBe(false);
    expect(store.items).toEqual([]);
    expect(store.access.operate).toBe(false);
    expect(store.accessRead).toBe(false);
  });

  it('looks at the link of the wizards when another one comes first', async () => {
    const { client } = stubClient([linkOf('central'), linkOf('fractal')]);
    const store = createLink(client);
    await store.load();

    expect(store.current?.name).toBe('fractal');
    store.select('central');
    expect(store.current?.name).toBe('central');

    store.reset();
    await store.load();
    expect(store.current?.name).toBe('fractal');
  });

  it('declares nothing when the server has only a link of another name', async () => {
    const { client } = stubClient([linkOf('central')]);
    const store = createLink(client);
    await store.load();

    expect(store.current).toBeUndefined();
    expect(store.declared).toBe(false);
  });

  it('reads the links again on the tick, and stops on teardown', async () => {
    const clock = fakeClock();
    const { client, calls } = stubClient([linkOf('fractal')]);
    const store = createLink(client, { timers: clock, refreshMs: 5000 });
    const stop = store.listen();

    clock.advance(5000);
    await settled();
    expect(calls.list).toBe(1);

    clock.advance(5000);
    await settled();
    expect(calls.list).toBe(2);

    stop();
    expect(clock.pending).toBe(0);
  });

  it.each([
    [
      'the page closes',
      (_: Link, stop: () => void) => {
        stop();
      },
    ],
    [
      'the store is reset',
      (store: Link) => {
        store.reset();
      },
    ],
  ])('starts no tick when %s during a read', async (_, close) => {
    const clock = fakeClock();
    const { client } = stubClient([linkOf('fractal')]);
    const store = createLink(client, { timers: clock, refreshMs: 5000 });
    const stop = store.listen();

    clock.advance(5000);
    close(store, stop);
    await settled();

    expect(clock.pending).toBe(0);
  });

  it('keeps one tick when the page opens again during a read', async () => {
    const clock = fakeClock();
    const { client } = stubClient([linkOf('fractal')]);
    const store = createLink(client, { timers: clock, refreshMs: 5000 });
    const stop = store.listen();

    clock.advance(5000);
    stop();
    store.listen();
    await settled();

    expect(clock.pending).toBe(1);
  });

  it('reads one link again on its own', async () => {
    const { client, calls } = stubClient([linkOf('fractal')]);
    const store = createLink(client);
    await store.load();

    await store.refresh('fractal');

    expect(calls.read).toEqual(['fractal']);
    expect(store.items).toHaveLength(1);
  });

  it('names the server above only while a link joins one', async () => {
    const joined: LinkInstance = {
      ...linkOf('up'),
      node_path: 'hq/brno/lab',
      uplink: { state: 'connected' },
    };
    const store = createLink(
      stubClient([
        linkOf('down'),
        joined,
        { ...joined, name: 'off', uplink: { state: 'not_configured' } },
      ]).client,
    );

    expect(store.parent).toBeUndefined();
    await store.load();

    expect(store.parent).toBe('brno');
  });

  it('names no server above for a link that joins none', async () => {
    const store = createLink(
      stubClient([
        {
          ...linkOf('off'),
          node_path: 'hq/lab',
          uplink: { state: 'not_configured' },
        },
      ]).client,
    );
    await store.load();

    expect(store.parent).toBeUndefined();
  });
});
