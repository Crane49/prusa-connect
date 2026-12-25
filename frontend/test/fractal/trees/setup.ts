// The setup tree, in docker-compose.fractal-setup.yml: two servers in two
// sites, with no Fractal module and no link.
//
//   hq     a test lets other servers join it
//   brno   a test puts it under hq
//
// The router of hq forwards the Fractal ports of hq to brno, as in the basic
// tree. Prepared, each server has an administrator and nothing else.
import { server } from '../servers.ts';
import type { Running, Tree } from '../tree.ts';

type Server = 'hq' | 'brno';

const setup: Tree<Server, Server> = {
  composition: 'docker-compose.fractal-setup.yml',
  servers: {
    hq: { env: 'FRACTAL_HQ_PORT', site: 'hq' },
    brno: { env: 'FRACTAL_BRNO_PORT', site: 'brno' },
  },
  sites: ['hq', 'brno'],
  probes: [],

  async prepare(tree: Running<Server, Server>) {
    await Promise.all([server(tree, 'hq'), server(tree, 'brno')]);
  },
};

export default setup;
