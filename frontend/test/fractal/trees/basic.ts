// The basic tree, in docker-compose.fractal.yml: five servers in five sites.
//
//   hq                 asks before it admits a server below
//   ├── brno           admits a server below on its own
//   │   └── zabovresky
//   └── praha          asks before it admits a server below
//       └── vinohrady  started by a test
//
// Each server below hq drives one printer from the start, and brno, praha and
// zabovresky have a second one behind the profile `later`, started by a test,
// as are vinohrady and its printer. hq and brno have a machine in their LAN
// that tries connections.
//
// Prepared, the tree is what a person leaves it at before the tests begin:
// each server has an administrator, hq admitted brno and praha, and each
// server drives its first printer.
import {
  admitServer,
  approvePrinter,
  printersBelow,
  server,
  until,
} from '../servers.ts';
import type { Running, Tree } from '../tree.ts';

type Server = 'hq' | 'brno' | 'praha' | 'zabovresky' | 'vinohrady';

/** The printer each server drives from the start, by its serial number. */
const FIRST_PRINTERS = {
  brno: 'BRNO1-0000',
  praha: 'PRAHA1-0000',
  zabovresky: 'ZAB1-0000',
} as const;

const basic: Tree<Server, Server> = {
  composition: 'docker-compose.fractal.yml',
  // The variables fractal-fixture.local.yml reads the host ports from. Each
  // server is in a site of its own, named after it.
  servers: {
    hq: { env: 'FRACTAL_HQ_PORT', site: 'hq' },
    brno: { env: 'FRACTAL_BRNO_PORT', site: 'brno' },
    praha: { env: 'FRACTAL_PRAHA_PORT', site: 'praha' },
    zabovresky: { env: 'FRACTAL_ZABOVRESKY_PORT', site: 'zabovresky' },
    vinohrady: { env: 'FRACTAL_VINOHRADY_PORT', site: 'vinohrady' },
  },
  sites: ['hq', 'brno', 'praha', 'zabovresky', 'vinohrady'],
  probes: ['hq', 'brno'],

  async prepare(tree: Running<Server, Server>) {
    const [hq, brno, praha, zabovresky] = await Promise.all(
      (['hq', 'brno', 'praha', 'zabovresky'] as const).map((name) =>
        server(tree, name),
      ),
    );
    if (!hq || !brno || !praha || !zabovresky) {
      throw new Error('the tree started without one of its servers');
    }

    // hq asks before it admits a server below. brno admits zabovresky on its
    // own.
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
  },
};

export default basic;
