// A printer a test starts for itself, in the site of a server of any tree, and
// what happens to it the way it happens to a real printer: it is switched off
// and on, or reset to the factory state.
//
// The printer is a container of fractal-printer-in-<site>, the service of the
// printer simulator in the site of the server, started with `compose run`
// under a name, a server and a serial of its own, so the tree does not name
// it beforehand. It carries OWNER_LABEL, so removing the tree removes it if
// the test did not.
//
// A printer with memory keeps the token it got at registration in a volume of
// its own, as a real printer keeps it in its flash: switched off and on, it
// connects as the same printer and nobody approves it again. A printer without
// memory forgets the token whenever it stops, and asks to register again.
import { randomBytes } from 'node:crypto';

import { compose, docker, OWNER_LABEL, type Running } from './tree.ts';

/** Where the simulator keeps the token, as its image prepares it. */
const STATE_DIR = '/state';

/** What a test asks of its printer. */
export interface PrinterOptions {
  /** Whether it keeps its token across a restart. False by default. */
  readonly memory?: boolean;
  /** Its model, MK4S by default. */
  readonly model?: string;
  /**
   * The serial number before the `-0000` the simulator adds. A new one by
   * default, so no other printer of the tree has it.
   */
  readonly serial?: string;
}

/** A printer a test started. */
export interface Printer {
  /** The serial number it reports. */
  readonly serial: string;
  /** Its container. */
  readonly container: string;
  /** The volume of its memory, absent on a printer without one. */
  readonly memory?: string;
  /** What it runs with: the server and the model. */
  readonly args: readonly string[];
  /** Its tree. */
  readonly tree: Running;
  /** The service it is a container of: the printer in the site of its server. */
  readonly service: string;
}

/** Creates the volume of a printer's memory, empty. */
const createMemory = async (printer: Printer): Promise<void> => {
  if (printer.memory === undefined) return;

  await docker([
    'volume',
    'create',
    '--label',
    `${OWNER_LABEL}=${printer.tree.project}`,
    printer.memory,
  ]);
};

/** Starts the container of a printer, which connects to its server. */
const run = async (printer: Printer): Promise<void> => {
  const memory =
    printer.memory === undefined
      ? []
      : ['--volume', `${printer.memory}:${STATE_DIR}`];
  const state = printer.memory === undefined ? [] : ['-state', STATE_DIR];

  await compose(
    printer.tree,
    'run',
    '--detach',
    '--no-deps',
    '--name',
    printer.container,
    '--label',
    `${OWNER_LABEL}=${printer.tree.project}`,
    ...memory,
    printer.service,
    ...printer.args,
    ...state,
  );
};

/**
 * Starts a printer in the site of a server of a tree, connecting to that
 * server. It asks to register, and a test approves it as any other.
 */
export const startPrinter = async <Server extends string>(
  tree: Running<Server>,
  server: NoInfer<Server>,
  options: PrinterOptions = {},
): Promise<Printer> => {
  const serial =
    options.serial ?? `T${randomBytes(3).toString('hex').toUpperCase()}`;
  const container = `${tree.project}-printer-${serial.toLowerCase()}`;
  const printer: Printer = {
    serial: `${serial}-0000`,
    container,
    ...(options.memory === true ? { memory: `${container}-memory` } : {}),
    args: [
      '-url',
      `http://fractal-${server}:8080`,
      '-model',
      options.model ?? 'MK4S',
      '-serial',
      serial,
      '-cameras=false',
    ],
    tree,
    service: `fractal-printer-in-${tree.tree.servers[server].site}`,
  };

  await createMemory(printer);
  await run(printer);

  return printer;
};

/** Switches a printer off. Its session with its server ends. */
export const powerOff = async (printer: Printer): Promise<void> => {
  await docker(['stop', '--time', '1', printer.container]);
};

/**
 * Switches a printer on again. A printer with memory kept its token, one
 * without forgot it: its token was in its process only.
 */
export const powerOn = async (printer: Printer): Promise<void> => {
  await docker(['start', printer.container]);
};

/**
 * Resets a printer to the state it left the factory in: same serial number,
 * no token. It asks to register again.
 */
export const factoryReset = async (printer: Printer): Promise<void> => {
  await removePrinter(printer);
  await createMemory(printer);
  await run(printer);
};

/** Removes a printer and its memory, as if it never was. */
export const removePrinter = async (printer: Printer): Promise<void> => {
  await docker(['rm', '--force', printer.container]);
  if (printer.memory !== undefined) {
    await docker(['volume', 'rm', '--force', printer.memory]);
  }
};
