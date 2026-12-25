import { bind } from 'fractal-client';
import { describe, expect, it } from 'vitest';

import { json, problem, stubClient } from '../../test/stub';
import { FractalInterfaces, FractalNetwork } from './fractal-network.svelte';

const MOUNT = '/api/v1/modules/com.github.aux.prusa3d.fractal-link';
const NODES = `GET ${MOUNT}/nodes`;

const node = (path: string) => ({
  path,
  connected: true,
  interfaces: 1,
  stale: 0,
});

const iface = (at: string, instance: string) => ({
  node: at,
  interface: 'ContentStore1',
  instance,
  status: 'OK',
  updated_at: 1_793_700_000_000,
  props: {},
});

describe('FractalNetwork', () => {
  it('reads every page of the nodes', async () => {
    const { client, calls } = stubClient({
      [NODES]: (call) =>
        json(
          200,
          call.query.includes('after=')
            ? {
                node: 'hq',
                items: [node('hq/b')],
                total: 1,
                truncated: false,
              }
            : {
                node: 'hq',
                items: [node('hq/a')],
                total: 1,
                truncated: true,
                next: 'hq/a',
              },
        ),
    });
    const store = new FractalNetwork(bind(client));

    expect(store.nodes).toBeUndefined();
    await Promise.all([store.load(), store.load()]);

    expect(store.nodes).toEqual({
      node: 'hq',
      items: [node('hq/a'), node('hq/b')],
    });
    expect(calls.map((call) => call.query)).toEqual([
      'limit=500',
      'limit=500&after=hq/a',
    ]);
  });

  // The route answers an empty last page for a cursor that names no node.
  it('keeps the last reading when the list changes between two pages', async () => {
    let rest = [node('hq/b')];
    const { client } = stubClient({
      [NODES]: (call) => {
        const second = call.query.includes('after=');

        return json(200, {
          node: 'hq',
          items: second ? rest : [node('hq/a')],
          total: 1,
          truncated: !second,
          ...(second ? {} : { next: 'hq/a' }),
        });
      },
    });
    const store = new FractalNetwork(bind(client));
    await store.load();
    const full = store.nodes;
    expect(full?.items).toHaveLength(2);

    rest = [];
    await store.load();
    expect(store.nodes).toBe(full);
    expect(store.error).toBeDefined();
    expect(store.loading).toBe(false);

    rest = [node('hq/b')];
    await store.load();
    expect(store.nodes?.items).toHaveLength(2);
    expect(store.error).toBeUndefined();
  });

  it('keeps the last reading beside a refusal', async () => {
    let answer = json(200, {
      node: 'hq',
      items: [],
      total: 0,
      truncated: false,
    });
    const { client } = stubClient({ [NODES]: () => answer });
    const store = new FractalNetwork(bind(client));
    await store.load();

    answer = problem(503, 'com.prusa.fractal/NOT_SERVING');
    await store.load();

    expect(store.error).toMatchObject({ status: 503 });
    expect(store.nodes?.node).toBe('hq');

    store.reset();
    expect(store.error).toBeUndefined();
    expect(store.nodes).toBeUndefined();
  });

  it('reads again while the page is open, and stops with it', async () => {
    const stub = stubClient({
      [NODES]: json(200, { node: 'hq', items: [], total: 0, truncated: false }),
    });
    let due: (() => void) | undefined;
    const waits: number[] = [];
    const store = new FractalNetwork(bind(stub.client), {
      set: (task, wait) => {
        due = task;
        waits.push(wait);

        return 1;
      },
      clear: () => {
        due = undefined;
      },
    });

    const stop = store.listen(60_000);
    await expect.poll(() => due).toBeDefined();
    const again = due;
    due = undefined;
    again?.();
    await expect.poll(() => due).toBeDefined();
    expect(stub.count(NODES)).toBe(2);
    expect(waits).toEqual([60_000, 60_000]);

    stop();
    expect(due).toBeUndefined();
  });
});

describe('FractalInterfaces', () => {
  it('reads the interfaces of one server and stops at the ones below it', async () => {
    const { client, calls } = stubClient({
      [`GET ${MOUNT}/nodes/hq/a`]: json(200, {
        node: 'hq/a',
        items: [iface('hq/a', 'local'), iface('hq/a/x', 'local')],
        total: 2,
        truncated: true,
        next: 'more',
      }),
    });
    const store = new FractalInterfaces(bind(client));

    await store.load('hq/a');

    expect(store.items.map((item) => item.node)).toEqual(['hq/a']);
    expect(calls).toHaveLength(1);
  });

  it('shows no part of a list that changed between two pages', async () => {
    const { client } = stubClient({
      [`GET ${MOUNT}/nodes/hq/a`]: (call) =>
        json(
          200,
          call.query.includes('after=')
            ? { node: 'hq/a', items: [], total: 0, truncated: false }
            : {
                node: 'hq/a',
                items: [iface('hq/a', 'local')],
                total: 1,
                truncated: true,
                next: 'gone',
              },
        ),
    });
    const store = new FractalInterfaces(bind(client));

    await store.load('hq/a');

    expect(store.items).toEqual([]);
    expect(store.error).toBeDefined();
  });

  it('drops the answer for a server the person left', async () => {
    let first: (answer: Response) => void = () => undefined;
    const page = (at: string) =>
      json(200, {
        node: at,
        items: [iface(at, 'local')],
        total: 1,
        truncated: false,
      });
    const { client } = stubClient({
      [`GET ${MOUNT}/nodes/hq/a`]: () =>
        new Promise<Response>((resolve) => {
          first = resolve;
        }),
      [`GET ${MOUNT}/nodes/hq/b`]: page('hq/b'),
    });
    const store = new FractalInterfaces(bind(client));

    const left = store.load('hq/a');
    await store.load('hq/b');
    first(page('hq/a'));
    await left;

    expect(store.place).toBe('hq/b');
    expect(store.items.map((item) => item.node)).toEqual(['hq/b']);
    expect(store.loading).toBe(false);
  });

  it('keeps the refusal as it was thrown', async () => {
    const { client } = stubClient({
      [`GET ${MOUNT}/nodes/hq/a`]: problem(503, 'x/NOT_SERVING'),
    });
    const store = new FractalInterfaces(bind(client));

    await store.load('hq/a');

    expect(store.error).toMatchObject({ status: 503 });
  });
});
