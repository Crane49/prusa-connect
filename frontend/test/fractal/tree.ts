// The Fractal test tree in docker-compose.fractal.yml, as the tests drive it:
// where each server answers, and the compose calls that start and stop parts
// of it.
//
// One tree serves every test of the lane. The global setup starts it and
// removes it when the lane ends, so a test that changes it, such as one that
// adds a printer, leaves that change for the tests after it.
import { execFile } from 'node:child_process';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

const run = promisify(execFile);

const here = dirname(fileURLToPath(import.meta.url));

/** The composition, at the root of the repository. */
const COMPOSITION = join(here, '..', '..', '..', 'docker-compose.fractal.yml');

/** The servers of the tree, by the name each has in the Fractal network. */
export type ServerName = 'hq' | 'brno' | 'praha' | 'zabovresky' | 'vinohrady';

/** The servers the tree starts with. vinohrady is started by a test. */
export const FIRST_SERVERS: readonly ServerName[] = [
  'hq',
  'brno',
  'praha',
  'zabovresky',
];

/** The host port each server answers on, as fractal-fixture.local.yml reads it. */
const PORTS: Readonly<Record<ServerName, { env: string; port: number }>> = {
  hq: { env: 'FRACTAL_HQ_PORT', port: 18300 },
  brno: { env: 'FRACTAL_BRNO_PORT', port: 18301 },
  praha: { env: 'FRACTAL_PRAHA_PORT', port: 18302 },
  zabovresky: { env: 'FRACTAL_ZABOVRESKY_PORT', port: 18303 },
  vinohrady: { env: 'FRACTAL_VINOHRADY_PORT', port: 18304 },
};

/**
 * Where a server answers. The host name is the server's own under
 * `.localhost`, which Chromium and Node both send to 127.0.0.1: a browser
 * keeps cookies per host name and not per port, and every server sets a
 * session cookie of its own.
 */
export const serverUrl = (name: ServerName): string => {
  const { env, port } = PORTS[name];
  const chosen = process.env[env];

  return `http://${name}.localhost:${chosen === undefined || chosen === '' ? String(port) : chosen}`;
};

/** The compose project the tree runs under. */
export const project = (): string =>
  process.env.PCL_FRACTAL_PROJECT ?? 'prusa-connect-fractal';

/** Runs one compose command over the tree and answers what it printed. */
export const compose = async (...args: string[]): Promise<string> => {
  const { stdout } = await run(
    'docker',
    ['compose', '-p', project(), '-f', COMPOSITION, ...args],
    { maxBuffer: 16 * 1024 * 1024 },
  );

  return stdout;
};

/**
 * Starts services of the tree and waits until each is healthy. A service
 * behind the profile `later` starts too, because naming it activates its
 * profile. Nothing is built: `make fractal-check` builds the images first.
 */
export const start = async (...services: string[]): Promise<void> => {
  await compose('up', '--detach', '--wait', '--no-build', ...services);
};

/** Stops services of the tree, as pulling a power cord does. */
export const stop = async (...services: string[]): Promise<void> => {
  await compose('stop', '--timeout', '1', ...services);
};

/**
 * The sites of the tree, one per server, each a network of its own behind a
 * router, fractal-router-<site>, that forwards into the site only what the
 * rules in fractal-fixture.yml allow.
 */
export const SITES: readonly ServerName[] = [
  'hq',
  'brno',
  'praha',
  'zabovresky',
  'vinohrady',
];

/** Runs fence, the command of the router of a site, and answers what it printed. */
export const fence = async (
  site: ServerName,
  ...args: string[]
): Promise<string> =>
  compose('exec', '-T', `fractal-router-${site}`, 'fence', ...args);

/**
 * What the routers dropped since they were last cleared, a line for each
 * kind of connection: `<from site> -> <to site> <protocol>/<port> <packets>`.
 */
export const denied = async (): Promise<string[]> =>
  (await Promise.all(SITES.map((site) => fence(site, 'denied'))))
    .join('')
    .split('\n')
    .filter((line) => line !== '');

/** What one allow rule of a router let through, since the router started. */
export interface Passed {
  /** The connections it let in, each counted by its first packet. */
  readonly opened: number;
  /** The bytes on its protocols and ports into the site. */
  readonly into: number;
  /** The bytes back out of the site on its ports: the answers. */
  readonly back: number;
}

/** What the rule with this name let through the router of a site. */
export const passedThrough = async (
  site: ServerName,
  rule: string,
): Promise<Passed> => {
  for (const line of (await fence(site, 'counters')).split('\n')) {
    const [name, opened, into, back] = line.split(' ');
    if (name === rule) {
      return { opened: Number(opened), into: Number(into), back: Number(back) };
    }
  }

  throw new Error(`the router of ${site} has no rule ${rule}`);
};

/** Makes every router forget what it dropped. */
export const forgetDenied = async (): Promise<void> => {
  await Promise.all(SITES.map((site) => fence(site, 'clear')));
};

/** The sites with a machine in their LAN that tries connections, fractal-probe-<site>. */
export type ProbedSite = 'hq' | 'brno';

/**
 * Whether a machine in the LAN of a site can open a TCP connection to a port
 * of a host, as the server there could. A failure to start the machine reads
 * as no connection too, so a test that expects none checks that the router
 * saw it as well.
 */
export const reachableFrom = async (
  site: ProbedSite,
  host: string,
  port: number,
): Promise<boolean> => {
  try {
    await compose(
      'run',
      '--rm',
      '--no-deps',
      `fractal-probe-${site}`,
      '-z',
      '-w',
      '2',
      host,
      String(port),
    );

    return true;
  } catch {
    return false;
  }
};

/** Removes the whole tree, the volumes and the services started later. */
export const remove = async (): Promise<void> => {
  await compose(
    '--profile',
    'later',
    'down',
    '--volumes',
    '--remove-orphans',
    '--timeout',
    '1',
  );
};
