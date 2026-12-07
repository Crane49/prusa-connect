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
