// The one tree every test of the lane shares. It is started and prepared once,
// before the first test, and removed after the last one: a tree takes a minute
// to start, and the tests read what the ones before them left.
//
// Prepared means what a person does before the tests begin: each server has an
// administrator, hq admitted brno and praha, and each server drives its first
// printer. With PCL_FRACTAL_KEEP=1 the tree stays up after the lane, to be
// looked at in a browser.
import {
  admitServer,
  approvePrinter,
  printersBelow,
  server,
  until,
} from './servers.ts';
import { FIRST_SERVERS, remove, start } from './tree.ts';

/** The printer each server drives from the start, by its serial number. */
const FIRST_PRINTERS = {
  brno: 'BRNO1-0000',
  praha: 'PRAHA1-0000',
  zabovresky: 'ZAB1-0000',
} as const;

const prepare = async (): Promise<void> => {
  await remove();
  await start();

  const [hq, brno, praha, zabovresky] = await Promise.all(
    FIRST_SERVERS.map((name) => server(name)),
  );
  if (!hq || !brno || !praha || !zabovresky) {
    throw new Error('the tree started without one of its servers');
  }

  // hq asks before it admits a server below. brno admits zabovresky on its own.
  await admitServer(hq, 'brno');
  await admitServer(hq, 'praha');

  await approvePrinter(brno, FIRST_PRINTERS.brno);
  await approvePrinter(praha, FIRST_PRINTERS.praha);
  await approvePrinter(zabovresky, FIRST_PRINTERS.zabovresky);

  // The tree is ready once hq holds the state of all three printers.
  const wanted = Object.values(FIRST_PRINTERS).sort().join(' ');
  await until(
    'hq holds the state of the first three printers',
    async () => [...(await printersBelow(hq)).values()].sort().join(' '),
    (held) => held === wanted,
  );
};

export default async (): Promise<() => Promise<void>> => {
  try {
    await prepare();
  } catch (failure) {
    if (process.env.PCL_FRACTAL_KEEP !== '1') await remove();
    throw failure;
  }

  return async () => {
    if (process.env.PCL_FRACTAL_KEEP === '1') return;
    await remove();
  };
};
