// A Fractal test tree, as the tests drive it: what a tree is made of, where
// each of its servers answers, and the compose calls that start and stop parts
// of it.
//
// A tree is a description, one module in trees/ for each, that names its
// compose file and what runs in it. A suite of tests, a folder in suites/,
// says in its suite.ts which tree it runs over, and gets a tree of its own:
// a running tree, under a compose project named after the suite. Nothing here
// knows any one tree or suite: every call takes the running tree it drives.
//
// The compose file of a tree names its services after what they are, and the
// calls here rely on it:
//
//   fractal-<server>         the Connect server with that name in the tree,
//                            whose host port the variable its Place names sets
//   fractal-router-<site>    the router in front of a site, with fence in it
//   fractal-probe-<site>     a machine in the LAN of a site that tries
//                            connections, with nc as its entrypoint
//   fractal-printer-in-<site>
//                            the printer simulator in the LAN of a site, with
//                            no command, for the printers a test starts
import { execFile } from 'node:child_process';
import { basename, dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

const run = promisify(execFile);

const here = dirname(fileURLToPath(import.meta.url));

/** A path from the root of the repository. */
export const fromRoot = (path: string): string =>
  join(here, '..', '..', '..', path);

/** A server of a tree: how its host port is set, and its site. */
export interface Place<Site extends string = string> {
  /**
   * The variable its compose file reads the host port from. A running tree
   * sets it to 0, so Docker picks a free port and trees run beside each other.
   */
  readonly env: string;
  /** The site it is in, whose network its printers join. */
  readonly site: Site;
}

/**
 * A Fractal test tree. `Server` names its servers and `Site` its sites, so a
 * test written for one tree is checked against its names.
 */
export interface Tree<
  Server extends string = string,
  Site extends string = string,
> {
  /** Its compose file, from the root of the repository. */
  readonly composition: string;
  /** Its servers, by the name each has in the Fractal network. */
  readonly servers: Readonly<Record<Server, Place<Site>>>;
  /** Its sites, each a network of its own behind fractal-router-<site>. */
  readonly sites: readonly Site[];
  /** The sites with a machine that tries connections, fractal-probe-<site>. */
  readonly probes: readonly Site[];
  /**
   * What a person does once the tree started and before the tests begin:
   * the first run of the servers, the servers admitted, the printers approved.
   * It returns once the tree is ready.
   */
  prepare(tree: Running<Server, Site>): Promise<void>;
}

/** A tree a suite runs over, under a compose project of its own. */
export interface Running<
  Server extends string = string,
  Site extends string = string,
> {
  /** The suite it belongs to. */
  readonly suite: string;
  /** The compose project it runs under. */
  readonly project: string;
  /** What it is. */
  readonly tree: Tree<Server, Site>;
}

/**
 * The compose project of a suite: PCL_FRACTAL_PROJECT, by default
 * prusa-connect-fractal, and the name of the suite.
 */
const projectOf = (suite: string): string =>
  `${process.env.PCL_FRACTAL_PROJECT ?? 'prusa-connect-fractal'}-${suite}`;

/** The running tree of the suite with this name. */
export const running = <Server extends string, Site extends string>(
  suite: string,
  tree: Tree<Server, Site>,
): Running<Server, Site> => ({ suite, project: projectOf(suite), tree });

/**
 * The running tree of the suite whose suite.ts calls this, with
 * `import.meta.url`: the suite is named after its folder.
 */
export const suiteTree = <Server extends string, Site extends string>(
  url: string,
  tree: Tree<Server, Site>,
): Running<Server, Site> =>
  running(basename(dirname(fileURLToPath(url))), tree);

/** Runs one docker command and answers what it printed. */
export const docker = async (
  args: readonly string[],
  env: NodeJS.ProcessEnv = process.env,
): Promise<string> => {
  const { stdout } = await run('docker', args, {
    env,
    maxBuffer: 16 * 1024 * 1024,
  });

  return stdout;
};

/**
 * Runs one compose command over a tree and answers what it printed. Every
 * server gets a free host port, the same on every call, so a later call does
 * not make compose recreate a server.
 */
const composeOf = async (
  project: string,
  tree: Tree,
  args: readonly string[],
): Promise<string> => {
  const env = { ...process.env };
  for (const { env: name } of Object.values<Place>(tree.servers)) {
    env[name] = '0';
  }

  return docker(
    ['compose', '-p', project, '-f', fromRoot(tree.composition), ...args],
    env,
  );
};

/** Runs one compose command over a running tree and answers what it printed. */
export const compose = async (
  tree: Running,
  ...args: string[]
): Promise<string> => composeOf(tree.project, tree.tree, args);

/**
 * Builds the images of every service of a tree, those behind a profile too.
 * The images are named in the compose file, so every running tree of it uses
 * them.
 */
export const build = async (tree: Tree): Promise<void> => {
  await composeOf(projectOf('build'), tree, ['--profile', '*', 'build']);
};

/**
 * Where a server answers, on the host port Docker picked for it, once it
 * started. The host name is the server's own under `.localhost`, which
 * Chromium and Node both send to 127.0.0.1: a browser keeps cookies per host
 * name and not per port, and every server sets a session cookie of its own.
 * A server stopped and started again may answer on another port.
 */
export const serverUrl = async <Server extends string>(
  tree: Running<Server>,
  name: NoInfer<Server>,
): Promise<string> => {
  const published = (await compose(tree, 'port', `fractal-${name}`, '8080'))
    .trim()
    .split('\n')[0];
  const port = published?.slice(published.lastIndexOf(':') + 1) ?? '';
  if (port === '') {
    throw new Error(`${name} of ${tree.suite} publishes no port`);
  }

  return `http://${name}.localhost:${port}`;
};

/**
 * The label on what a test starts in a tree with `compose run` and what it
 * creates beside it, such as a printer of its own and the volume of its
 * memory, with the compose project as its value. Removing the tree removes
 * what carries it.
 */
export const OWNER_LABEL = 'com.prusa3d.fractal-tree';

/**
 * Starts services of a tree and waits until each is healthy. With no service
 * named it starts those behind no profile. A service behind a profile starts
 * too when it is named, because naming it activates its profile. Nothing is
 * built here.
 */
export const start = async (
  tree: Running,
  ...services: string[]
): Promise<void> => {
  await compose(tree, 'up', '--detach', '--wait', '--no-build', ...services);
};

/** Stops services of a tree, as pulling a power cord does. */
export const stop = async (
  tree: Running,
  ...services: string[]
): Promise<void> => {
  await compose(tree, 'stop', '--timeout', '1', ...services);
};

/**
 * Removes a whole tree, its volumes, the services started later and what the
 * tests started in it with `compose run`. Those go first, because a network a
 * container is in cannot be removed.
 */
export const remove = async (tree: Running): Promise<void> => {
  const owned = `label=${OWNER_LABEL}=${tree.project}`;
  const containers = (
    await docker(['ps', '--all', '--quiet', '--filter', owned])
  )
    .split('\n')
    .filter((id) => id !== '');
  if (containers.length > 0) {
    await docker(['rm', '--force', '--volumes', ...containers]);
  }

  await compose(
    tree,
    '--profile',
    '*',
    'down',
    '--volumes',
    '--remove-orphans',
    '--timeout',
    '1',
  );

  const volumes = (await docker(['volume', 'ls', '--quiet', '--filter', owned]))
    .split('\n')
    .filter((name) => name !== '');
  if (volumes.length > 0) await docker(['volume', 'rm', ...volumes]);
};

/** Runs fence, the command of the router of a site, and answers what it printed. */
export const fence = async <Site extends string>(
  tree: Running<string, Site>,
  site: NoInfer<Site>,
  ...args: string[]
): Promise<string> =>
  compose(tree, 'exec', '-T', `fractal-router-${site}`, 'fence', ...args);

/**
 * What the routers of a tree dropped since they were last cleared, a line for
 * each kind of connection: `<from site> -> <to site> <protocol>/<port> <packets>`.
 */
export const denied = async (tree: Running): Promise<string[]> =>
  (
    await Promise.all(
      tree.tree.sites.map((site) => fence(tree, site, 'denied')),
    )
  )
    .join('')
    .split('\n')
    .filter((line) => line !== '');

/** Makes every router of a tree forget what it dropped. */
export const forgetDenied = async (tree: Running): Promise<void> => {
  await Promise.all(tree.tree.sites.map((site) => fence(tree, site, 'clear')));
};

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
export const passedThrough = async <Site extends string>(
  tree: Running<string, Site>,
  site: NoInfer<Site>,
  rule: string,
): Promise<Passed> => {
  for (const line of (await fence(tree, site, 'counters')).split('\n')) {
    const [name, opened, into, back] = line.split(' ');
    if (name === rule) {
      return { opened: Number(opened), into: Number(into), back: Number(back) };
    }
  }

  throw new Error(`the router of ${site} has no rule ${rule}`);
};

/**
 * Whether a machine in the LAN of a site can open a TCP connection to a port
 * of a host, as the server there could. A failure to start the machine reads
 * as no connection too, so a test that expects none checks that the router
 * saw it as well.
 */
export const reachableFrom = async <Site extends string>(
  tree: Running<string, Site>,
  site: NoInfer<Site>,
  host: string,
  port: number,
): Promise<boolean> => {
  if (!tree.tree.probes.includes(site)) {
    throw new Error(
      `the tree of ${tree.suite} has no probe in the site ${site}`,
    );
  }

  try {
    await compose(
      tree,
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
