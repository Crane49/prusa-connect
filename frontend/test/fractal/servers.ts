// Each server of a tree over its own API: the first-run setup, a signed-in
// client, and the questions the tests ask about printers and the Fractal tree.
// The servers of every tree are set up alike, with the same account and the
// same first-run code.
//
// The tests prepare the tree here and press buttons in the browser only for
// the step a test is about. The clients are the published ones: the SDK for the
// core's routes and fractal-client for the routes of the Fractal module.
import { PrusaConnect } from '@prusa/connect';
import { bind, type Operations } from 'fractal-client';
import type { Browser, Page } from 'playwright';

import { type Running, serverUrl } from './tree.ts';

/** The account the setup creates on every server of every tree. */
export const ACCOUNT = {
  username: 'test',
  password: 'tttttttt',
} as const;

/**
 * The first-run code the configuration of every tree fixes, as
 * fractal-fixture.yml does.
 */
const SETUP_CODE = 'fractal-fixture-2026';

/** How long a step waits for the tree to settle, and how often it looks. */
export const SETTLE = { timeout: 90_000, interval: 1_000 } as const;

/**
 * Reads until `done` holds for what was read, and answers that. It throws with
 * the last value and the last failure once SETTLE.timeout passed. The global
 * setup runs outside any test, where `expect.poll` has no test to belong to,
 * so it waits with this.
 */
export const until = async <T>(
  what: string,
  read: () => Promise<T>,
  done: (value: T) => boolean,
): Promise<T> => {
  const deadline = Date.now() + SETTLE.timeout;
  let last: T | undefined;
  let failure: unknown;

  for (;;) {
    try {
      last = await read();
      if (done(last)) return last;
    } catch (thrown) {
      failure = thrown;
    }

    if (Date.now() > deadline) {
      throw new Error(
        `${what}: not within ${String(SETTLE.timeout / 1000)} s. Last read: ${JSON.stringify(last)}. Last failure: ${String(failure)}`,
      );
    }

    await new Promise((resolve) => setTimeout(resolve, SETTLE.interval));
  }
};

/** One server of a tree, signed in as ACCOUNT. */
export interface Server {
  readonly name: string;
  readonly url: string;
  readonly core: PrusaConnect;
  readonly fractal: Operations;
}

/**
 * A fetch that keeps the cookies a server sets and sends them back, as a
 * browser does for a page the server serves. Node's own fetch keeps none, and
 * a session client sends no credential of its own.
 */
const cookieJar = (): typeof fetch => {
  const jar = new Map<string, string>();
  const send = globalThis.fetch.bind(globalThis);

  return async (input, init) => {
    const headers = new Headers(init?.headers);
    if (jar.size > 0) {
      headers.set(
        'cookie',
        [...jar].map(([name, value]) => `${name}=${value}`).join('; '),
      );
    }

    const answer = await send(input, { ...init, headers });
    for (const line of answer.headers.getSetCookie()) {
      const pair = line.split(';')[0] ?? '';
      const at = pair.indexOf('=');
      if (at > 0) jar.set(pair.slice(0, at), pair.slice(at + 1));
    }

    return answer;
  };
};

/**
 * A server of a tree, set up and signed in. The first run is finished when
 * the server has not had one: an administrator account, and printers that
 * wait for a person to approve them. Every call goes through the SDK.
 */
export const server = async <Name extends string>(
  tree: Running<Name>,
  name: NoInfer<Name>,
): Promise<Server> => {
  const url = await serverUrl(tree, name);
  const core = new PrusaConnect({
    url,
    auth: { kind: 'session' },
    fetch: cookieJar(),
  });

  const setup = await core.getSetup();
  if (setup.state === 'pending') {
    await core.recordSetup({
      body: {
        code: SETUP_CODE,
        mode: 'required',
        admission: 'ask',
        account: ACCOUNT,
      },
    });
  }

  await core.passwordLogin({ body: ACCOUNT });

  return { name, url, core, fractal: bind(core) };
};

/** The code of the registration of the printer with this serial, once it asks. */
export const registrationOf = async (
  at: Server,
  serial: string,
): Promise<string> => {
  return until(
    `${serial} asks ${at.name} to register`,
    async () => {
      const pending = await at.core.listPendingRegistrations();

      return (
        (pending.items ?? []).find((one) => one.serial === serial)?.code ?? ''
      );
    },
    (code) => code !== '',
  );
};

/** Approves the printer with this serial over the API, once it asks. */
export const approvePrinter = async (
  at: Server,
  serial: string,
): Promise<void> => {
  const code = await registrationOf(at, serial);
  await at.core.approveRegistration({ path: { code } });
};

/** Admits the server with this name and its key, once it asks to join. */
export const admitServer = async (at: Server, below: string): Promise<void> => {
  const node = await until(
    `${below} asks ${at.name} to join`,
    async () => {
      const link = await at.core.getLink({ path: { name: 'fractal' } });

      return (link.nodes ?? []).find((one) => one.id === below);
    },
    (value) => value !== undefined,
  );
  if (node?.admission === 'pending') {
    await at.core.approveLinkNode({
      path: { name: 'fractal', id: below },
      ...(node.public_key === undefined
        ? {}
        : { body: { public_key: node.public_key } }),
    });
  }
};

/**
 * The serial number of every printer `at` holds the state of, by the path of
 * its node in the tree. A printer whose state is current is listed only.
 */
export const printersBelow = async (
  at: Server,
): Promise<ReadonlyMap<string, string>> => {
  const nodes = await at.fractal.listFractalNodes({ query: { limit: 500 } });
  const out = new Map<string, string>();

  for (const node of nodes.items) {
    if (!node.connected || node.interfaces === 0) continue;

    const interfaces = await at.fractal.listFractalInterfaces({
      path: { path: node.path },
      query: { limit: node.interfaces },
    });
    const device = interfaces.items.find(
      (one) => one.node === node.path && one.interface === 'Device1',
    );
    const serial = device?.props?.serialNumber;
    if (typeof serial === 'string') out.set(node.path, serial);
  }

  return out;
};

/** A new browser window on a server's own page, signed in on the sign-in page. */
export const signedInPage = async (
  browser: Browser,
  at: Server,
): Promise<Page> => {
  const context = await browser.newContext({
    viewport: { width: 1280, height: 900 },
  });
  const page = await context.newPage();

  await page.goto(`${at.url}/`, { waitUntil: 'domcontentloaded' });
  await page.getByRole('textbox', { name: 'Username' }).fill(ACCOUNT.username);
  await page.getByRole('textbox', { name: 'Password' }).fill(ACCOUNT.password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await page.waitForSelector('main', { timeout: 60_000 });

  return page;
};
