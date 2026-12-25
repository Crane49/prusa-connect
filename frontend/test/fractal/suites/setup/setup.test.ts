// Two servers that never heard of Fractal are connected and disconnected over
// the links API alone, with accept, join, access and leave (ADR-20261222-34r). The
// first accept and the first join also install the module.
//
// The suite runs over a setup tree of its own, trees/setup.ts: hq and brno,
// each with an administrator and no link. The cases run in order over that one
// tree, and each leaves its change for the ones after it.
//
// After each case no router may have dropped anything: brno reaches hq on the
// ports accept answers, and on no other.
import { ApiError } from '@prusa/connect';
import { afterEach, beforeAll, describe, expect, it } from 'vitest';

import { admitServer, type Server, server, SETTLE } from '../../servers.ts';
import { denied } from '../../tree.ts';
import tree from './suite.ts';

const FRACTAL = { name: 'fractal' } as const;
const DRY_RUN = { dry_run: true } as const;

/** What brno asks for. hq.wan is the name of hq in the site of brno. */
const JOIN = { address: 'hq.wan', name: 'brno' } as const;

/** A fingerprint no authority has. */
const WRONG_FINGERPRINT = Array.from({ length: 32 }, () => '00').join(':');

let hq: Server;
let brno: Server;
/** The fingerprint of hq, as the dry run of the join answered it. */
let fingerprint = '';
/** The public key of brno, as it reported it in its first place under hq. */
let key: string | undefined;

beforeAll(async () => {
  hq = await server(tree, 'hq');
  brno = await server(tree, 'brno');
});

afterEach(async () => {
  expect(await denied(tree)).toEqual([]);
});

const linkOf = async (at: Server) => at.core.getLink({ path: FRACTAL });

/** The step the link of `at` is at. */
const stepOf = async (at: Server): Promise<string | undefined> =>
  (await linkOf(at)).procedure?.step;

/** What hq says about brno: its admission, and whether it is connected. */
const brnoAtHq = async () => {
  const node = ((await linkOf(hq)).nodes ?? []).find(
    (one) => one.id === JOIN.name,
  );

  return node && { admission: node.admission, alive: node.alive };
};

/** The code and the params a call is refused with. */
const refusal = async (call: Promise<unknown>) => {
  try {
    await call;
  } catch (thrown) {
    if (thrown instanceof ApiError) {
      return { code: thrown.code, params: thrown.params };
    }

    throw thrown;
  }

  throw new Error('the call was not refused');
};

describe('two servers with no Fractal module', () => {
  it('lists the ports on a dry run of accept, and writes nothing', async () => {
    const before = await linkOf(hq);
    expect(before.procedure?.step).toBe('not_configured');
    expect(before.enabled).toBe(false);

    const planned = await hq.core.acceptLink({
      path: FRACTAL,
      query: DRY_RUN,
      body: { address: JOIN.address },
    });

    expect(planned.procedure?.address).toBe(JOIN.address);
    expect(
      planned.procedure?.ports?.map(({ name, port }) => [name, port]),
    ).toEqual([
      ['join', 4222],
      ['messages', 7422],
      ['files', 8443],
    ]);
    expect(await linkOf(hq)).toEqual(before);
  });

  it('lets other servers join hq', async () => {
    await hq.core.acceptLink({
      path: FRACTAL,
      body: { address: JOIN.address },
    });

    await expect
      .poll(async () => {
        const link = await linkOf(hq);

        return [link.running, link.node_path, link.enrolment];
      }, SETTLE)
      .toEqual([true, 'hq', 'explicit']);
    // The module opens its ports after it reports that it runs.
    await expect
      .poll(
        async () => (await linkOf(hq)).listeners?.map((one) => one.port),
        SETTLE,
      )
      .toEqual([4222, 7422]);
  });

  it('says on a dry run of join why an address fails', async () => {
    const tryAddress = async (address: string) =>
      refusal(
        brno.core.joinLink({
          path: FRACTAL,
          query: DRY_RUN,
          body: { ...JOIN, address },
        }),
      );

    expect(await tryAddress('no-such-server.invalid')).toMatchObject({
      code: 'core.resource/LINK_ADDRESS_UNKNOWN',
    });
    // The port for messages is open to brno, and it takes no join.
    expect(await tryAddress(`${JOIN.address}:7422`)).toMatchObject({
      code: 'core.resource/LINK_NOT_FRACTAL',
    });
  });

  it('answers the fingerprint of hq on a dry run of join, and writes nothing', async () => {
    const before = await linkOf(brno);

    const planned = await brno.core.joinLink({
      path: FRACTAL,
      query: DRY_RUN,
      body: JOIN,
    });

    fingerprint = planned.procedure?.parent_fingerprint ?? '';
    expect(fingerprint).not.toBe('');
    expect(fingerprint).toBe(
      (await linkOf(hq)).procedure?.authority_fingerprint,
    );
    expect(await linkOf(brno)).toEqual(before);
  });

  it('refuses a join with another fingerprint, and writes nothing', async () => {
    const before = await linkOf(brno);

    expect(
      await refusal(
        brno.core.joinLink({
          path: FRACTAL,
          body: { ...JOIN, fingerprint: WRONG_FINGERPRINT },
        }),
      ),
    ).toMatchObject({
      code: 'core.resource/LINK_AUTHORITY_NOT_TRUSTED',
      params: { found: fingerprint },
    });
    expect(await linkOf(brno)).toEqual(before);
  });

  it('holds brno until an administrator of hq approves it', async () => {
    await brno.core.joinLink({
      path: FRACTAL,
      body: { ...JOIN, fingerprint },
    });

    await expect
      .poll(async () => stepOf(brno), SETTLE)
      .toBe('waiting_for_approval');
    expect(await brnoAtHq()).toEqual({ admission: 'pending', alive: false });
  });

  it('connects brno under hq once it is approved', async () => {
    await admitServer(hq, JOIN.name);

    await expect.poll(async () => stepOf(brno), SETTLE).toBe('connected');
    await expect
      .poll(brnoAtHq, SETTLE)
      .toEqual({ admission: 'admitted', alive: true });

    const link = await linkOf(brno);
    expect(link.node_path).toBe('hq/brno');
    key = link.public_key;
    expect(key).toBeTruthy();
  });

  it('refuses a second join, and names the place brno has', async () => {
    expect(
      await refusal(
        brno.core.joinLink({
          path: FRACTAL,
          body: { ...JOIN, fingerprint },
        }),
      ),
    ).toMatchObject({
      code: 'core.resource/LINK_HAS_PLACE',
      params: { place: 'hq/brno' },
    });
    expect(await stepOf(brno)).toBe('connected');
  });

  it('changes what hq may do with the printers of brno, and stays connected', async () => {
    const chosen = async (parent_access: 'all' | 'view', query = {}) =>
      (
        await brno.core.setLinkAccess({
          path: FRACTAL,
          query,
          body: { parent_access },
        })
      ).procedure?.parent_access;

    const before = await linkOf(brno);
    expect(await chosen('all', DRY_RUN)).toBe('all');
    expect((await linkOf(brno)).procedure).toEqual(before.procedure);

    expect(await chosen('all')).toBe('all');
    await expect.poll(async () => stepOf(brno), SETTLE).toBe('connected');
    expect((await linkOf(brno)).procedure?.parent_access).toBe('all');

    expect(await chosen('view')).toBe('view');
    await expect.poll(async () => stepOf(brno), SETTLE).toBe('connected');
  });

  // leave tells hq nothing (rule 23), so hq keeps the admission of brno and
  // sees only that its connection closed.
  it('takes brno out of the network, and hq sees it disconnected', async () => {
    const left = await brno.core.leaveLink({ path: FRACTAL });
    expect(left.procedure?.step).toBe('not_configured');

    await expect
      .poll(async () => (await linkOf(brno)).node_path, SETTLE)
      .toBe('brno');
    await expect
      .poll(brnoAtHq, SETTLE)
      .toEqual({ admission: 'admitted', alive: false });
  });

  it('admits brno again with the key it had, and asks nobody', async () => {
    await brno.core.joinLink({
      path: FRACTAL,
      body: { ...JOIN, fingerprint },
    });

    await expect.poll(async () => stepOf(brno), SETTLE).toBe('connected');
    await expect
      .poll(brnoAtHq, SETTLE)
      .toEqual({ admission: 'admitted', alive: true });
    expect((await linkOf(brno)).public_key).toBe(key);
  });
});
