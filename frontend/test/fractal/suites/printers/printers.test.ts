// A printer goes away and comes back. Each case starts a printer of its own in
// the site of brno, approves it, and does to it what happens to a real printer:
// it is switched off and on, or reset to the factory state. A printer with
// memory keeps its token across that, one without does not.
//
// The printers are removed after each case. Removing the tree would remove
// them too, but a case is easier to read in a site with no printer of another.
import { afterEach, beforeAll, describe, expect, it } from 'vitest';

import {
  factoryReset,
  type Printer,
  powerOff,
  powerOn,
  removePrinter,
  startPrinter,
} from '../../printers.ts';
import {
  approvePrinter,
  registrationOf,
  type Server,
  server,
  SETTLE,
} from '../../servers.ts';
import { denied } from '../../tree.ts';
import tree from './suite.ts';

let brno: Server;
const started: Printer[] = [];

beforeAll(async () => {
  brno = await server(tree, 'brno');
});

afterEach(async () => {
  await Promise.all(started.splice(0).map((printer) => removePrinter(printer)));

  expect(await denied(tree)).toEqual([]);
});

/** A new printer of brno, approved and connected. */
const approvedPrinter = async (memory: boolean): Promise<Printer> => {
  const printer = await startPrinter(tree, 'brno', { memory });
  started.push(printer);
  await approvePrinter(brno, printer.serial);
  await expect.poll(async () => connectedId(printer), SETTLE).toBeDefined();

  return printer;
};

/** The ids brno has for the printer, whether it is connected or not. */
const idsOf = async (printer: Printer): Promise<string[]> =>
  ((await brno.core.listDevices()).items ?? [])
    .filter((one) => one.serial === printer.serial && one.retired === undefined)
    .map((one) => one.id);

/** The id brno has for the printer while a session of it is open. */
const connectedId = async (printer: Printer): Promise<string | undefined> =>
  ((await brno.core.listDevices()).items ?? []).find(
    (one) => one.serial === printer.serial && one.connected,
  )?.id;

/** Whether the printer asks brno to register. */
const asksToRegister = async (printer: Printer): Promise<boolean> =>
  ((await brno.core.listPendingRegistrations()).items ?? []).some(
    (one) => one.serial === printer.serial,
  );

/** Switches the printer off, and waits until brno sees its session end. */
const switchedOff = async (printer: Printer): Promise<void> => {
  await powerOff(printer);
  await expect.poll(async () => connectedId(printer), SETTLE).toBeUndefined();
};

describe('a printer that goes away and comes back', () => {
  it('connects again as the same printer when it keeps its token, and nobody approves it', async () => {
    const printer = await approvedPrinter(true);
    const id = await connectedId(printer);

    await switchedOff(printer);
    await powerOn(printer);

    await expect.poll(async () => connectedId(printer), SETTLE).toBe(id);
    expect(await idsOf(printer)).toEqual([id]);
    expect(await asksToRegister(printer)).toBe(false);
  });

  it('asks to register again when it forgets its token', async () => {
    const printer = await approvedPrinter(false);

    await switchedOff(printer);
    await powerOn(printer);

    await registrationOf(brno, printer.serial);
    expect(await connectedId(printer)).toBeUndefined();
  });

  it('asks to register again after a factory reset, under the same serial number', async () => {
    const printer = await approvedPrinter(true);

    await factoryReset(printer);

    await registrationOf(brno, printer.serial);
    expect(await connectedId(printer)).toBeUndefined();
  });
});
