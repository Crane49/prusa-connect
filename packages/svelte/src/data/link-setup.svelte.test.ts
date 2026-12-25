import { describe, expect, it } from 'vitest';

import { createLink, type Link } from './link.svelte';
import { LinkSetup } from './link-setup.svelte';
import type {
  LinkClient,
  LinkInstance,
  LinkOperation,
  LinkSetupClient,
} from './services/link';
import { settled, StubApiError } from './stubs';

const linkOf = (over: Partial<LinkInstance> = {}): LinkInstance => ({
  accepting: false,
  enabled: true,
  kind: 'link',
  listeners: [],
  name: 'fractal',
  nodes: [],
  running: true,
  type: 'fractal',
  ...over,
});

const linkClient = (items: () => Promise<LinkInstance[]>): LinkClient => {
  const refuse = (): Promise<never> => Promise.reject(new StubApiError('x'));

  return {
    listLinks: async () => ({ items: await items() }),
    getLink: refuse,
    approveLinkNode: refuse,
    rejectLinkNode: refuse,
    revokeLinkNode: refuse,
    checkAccess: refuse,
  };
};

interface Sent {
  readonly kind: string;
  readonly name: string;
  readonly dryRun: boolean | undefined;
  readonly body?: unknown;
  readonly signal: AbortSignal | undefined;
}

const setupOf = (
  answer: (dryRun: boolean) => Promise<LinkInstance> = () =>
    Promise.resolve(linkOf()),
  links: Link = createLink(linkClient(() => Promise.resolve([]))),
): { setup: LinkSetup; links: Link; sent: Sent[] } => {
  const sent: Sent[] = [];
  const operate =
    (kind: string) =>
    (
      request: {
        path: { name: string };
        query?: { dry_run?: boolean | undefined } | undefined;
        body?: unknown;
      },
      signal?: AbortSignal,
    ): Promise<LinkInstance> => {
      const dryRun = request.query?.dry_run;
      sent.push({
        kind,
        name: request.path.name,
        dryRun,
        body: request.body,
        signal,
      });

      return answer(dryRun === true);
    };
  const client: LinkSetupClient = {
    acceptLink: operate('accept'),
    joinLink: operate('join'),
    setLinkAccess: operate('access'),
    leaveLink: operate('leave'),
  };

  return { setup: new LinkSetup(client, links), links, sent };
};

const JOIN: LinkOperation = {
  kind: 'join',
  body: { address: 'hq.example', name: 'brno' },
};

const held = <T>(): { promise: Promise<T>; resolve: (value: T) => void } => {
  let resolve: (value: T) => void = () => undefined;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });

  return { promise, resolve };
};

describe('LinkSetup', () => {
  it('starts with nothing asked and nothing refused', () => {
    const { setup, sent } = setupOf();

    expect(setup.busy).toBe(false);
    expect(setup.fault).toBeUndefined();
    expect(setup.link).toBeUndefined();
    expect(sent).toEqual([]);
  });

  it.each<[LinkOperation, unknown]>([
    [{ kind: 'accept', body: { address: 'hq' } }, { address: 'hq' }],
    [JOIN, { address: 'hq.example', name: 'brno' }],
    [
      { kind: 'access', body: { parent_access: 'all' } },
      { parent_access: 'all' },
    ],
    [{ kind: 'leave' }, undefined],
  ])('checks and carries out $kind', async (operation, body) => {
    const { setup, sent } = setupOf();

    await setup.check(operation);
    await setup.run(operation);

    expect(
      sent.map(({ kind, name, dryRun, body: with_ }) => [
        kind,
        name,
        dryRun,
        with_,
      ]),
    ).toEqual([
      [operation.kind, 'fractal', true, body],
      [operation.kind, 'fractal', false, body],
    ]);
  });

  it('keeps the answer of a check out of the links of this server', async () => {
    const { setup, links } = setupOf();

    expect(await setup.check(JOIN)).toEqual(linkOf());

    expect(links.items).toEqual([]);
    expect(setup.link).toBeUndefined();
  });

  it('puts the answer of an operation in the links of this server', async () => {
    const { setup, links } = setupOf();

    await setup.run(JOIN);

    expect(links.items).toEqual([linkOf()]);
    expect(setup.link).toEqual(linkOf());
  });

  it('does not let an older read put the link back', async () => {
    const reads = [held<LinkInstance[]>(), held<LinkInstance[]>()];
    let at = 0;
    const links = createLink(
      linkClient(() => {
        const read = reads[at];
        at += 1;

        return read?.promise ?? Promise.resolve([]);
      }),
    );
    const { setup } = setupOf(
      () => Promise.resolve(linkOf({ node_id: 'new' })),
      links,
    );

    const load = links.load();
    await setup.run(JOIN);
    reads[0]?.resolve([linkOf({ node_id: 'old' })]);
    await settled();
    expect(setup.link?.node_id).toBe('new');

    reads[1]?.resolve([linkOf({ node_id: 'newer' })]);
    await load;
    expect(setup.link?.node_id).toBe('newer');
  });

  it('records nothing for a person who signed out meanwhile', async () => {
    const answer = held<LinkInstance>();
    const { setup, links } = setupOf(() => answer.promise);

    const run = setup.run(JOIN);
    links.reset();
    answer.resolve(linkOf());
    await run;

    expect(links.items).toEqual([]);
  });

  // The server finishes an operation whose answer got lost.
  it.each([
    ['no answer', Object.assign(new Error('x'), { name: 'NetworkError' })],
    ['a proxy that gave up', Object.assign(new Error('x'), { status: 504 })],
  ])('reads the links again after %s', async (_, thrown) => {
    let items = [linkOf({ node_id: 'old' })];
    const links = createLink(linkClient(() => Promise.resolve(items)));
    await links.load();
    const { setup } = setupOf(() => {
      items = [linkOf({ node_id: 'new' })];

      return Promise.reject(thrown);
    }, links);

    expect(await setup.check(JOIN)).toBeUndefined();
    expect(setup.unanswered).toBe(false);
    expect(setup.link?.node_id).toBe('old');

    expect(await setup.run(JOIN)).toBeUndefined();
    expect(setup.unanswered).toBe(true);
    expect(setup.fault).toBeDefined();
    expect(setup.link?.node_id).toBe('new');
    expect(setup.busy).toBe(false);

    setup.dismiss();
    expect(setup.unanswered).toBe(false);
  });

  it('looks at the link again, and keeps the fault until it shows the operation', async () => {
    let items = [linkOf({ node_id: 'old' })];
    const links = createLink(linkClient(() => Promise.resolve(items)));
    const { setup, sent } = setupOf(
      () =>
        Promise.reject(Object.assign(new Error('x'), { name: 'NetworkError' })),
      links,
    );
    await setup.run(JOIN);

    items = [linkOf({ node_id: 'new' })];
    const looking = setup.look();
    expect(setup.looking).toBe(true);
    expect(setup.busy).toBe(true);
    await looking;

    expect(setup.looking).toBe(false);
    expect(setup.link?.node_id).toBe('new');
    expect(setup.unanswered).toBe(true);
    expect(sent).toHaveLength(1);
  });

  it('takes a refusal as an answer', async () => {
    const { setup } = setupOf(() =>
      Promise.reject(new StubApiError('core.internal/LINK_NOT_ANSWERING', 503)),
    );

    await setup.run(JOIN);

    expect(setup.unanswered).toBe(false);
  });

  it('keeps a refusal until the next request', async () => {
    let refuse = true;
    const { setup } = setupOf(() =>
      refuse
        ? Promise.reject(
            new StubApiError('core.resource/LINK_HAS_PLACE', 409, {
              place: 'hq/brno',
            }),
          )
        : Promise.resolve(linkOf()),
    );

    expect(await setup.check(JOIN)).toBeUndefined();
    expect(setup.fault?.code).toBe('core.resource/LINK_HAS_PLACE');
    expect(setup.fault?.params).toEqual({ place: 'hq/brno' });
    expect(setup.busy).toBe(false);

    refuse = false;
    await setup.check(JOIN);
    expect(setup.fault).toBeUndefined();
  });

  it('sends one request at a time', async () => {
    const answer = held<LinkInstance>();
    const { setup, sent } = setupOf(() => answer.promise);

    const first = setup.run(JOIN);
    expect(setup.running).toBe(true);
    expect(await setup.run(JOIN)).toBeUndefined();
    expect(await setup.check(JOIN)).toBeUndefined();
    expect(sent).toHaveLength(1);

    answer.resolve(linkOf());
    await first;
    expect(setup.busy).toBe(false);
  });

  it('drops a check a person walked away from', async () => {
    const answer = held<LinkInstance>();
    const { setup, sent } = setupOf(() => answer.promise);

    const check = setup.check(JOIN);
    setup.dismiss();
    expect(sent[0]?.signal?.aborted).toBe(true);
    expect(setup.busy).toBe(false);

    answer.resolve(linkOf());
    expect(await check).toBeUndefined();
  });

  it('lets an operation that changes the server finish', async () => {
    const answer = held<LinkInstance>();
    const { setup } = setupOf(() => answer.promise);

    const run = setup.run(JOIN);
    setup.dismiss();
    expect(setup.running).toBe(true);

    answer.resolve(linkOf());
    await run;
    expect(setup.link).toEqual(linkOf());
  });
});
