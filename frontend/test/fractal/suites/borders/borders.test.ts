// The borders between the sites of the tree. Each server is in a site of its
// own, and the router of a site forwards into it only what the rules in
// fractal-fixture.yml allow: a server below opening the NATS ports and the
// port files of the server above. A server above has no way to open a
// connection down the tree, so whatever it learns of a server below came over
// a connection that server opened, and a server below reaches nothing of the
// server above but Fractal.
import { afterEach, describe, expect, it } from 'vitest';

import { denied, forgetDenied, reachableFrom } from '../../tree.ts';
import tree from './suite.ts';

/** The ports of Fractal: NATS for the join, NATS for the link, files. */
const FRACTAL_PORTS = [4222, 7422, 8443] as const;

/** The port of the web pages and the API of a Connect server. */
const CONNECT_PORT = 8080;

// A case here makes the routers drop what it tries, and the cases after it
// expect a router that dropped nothing.
afterEach(async () => {
  await forgetDenied(tree);
});

describe('the borders between the sites of the tree', () => {
  it('drops every connection opened down the tree, and says so', async () => {
    // The machine can open a connection at all: hq.wan is hq itself in its
    // own site, with no router between.
    expect(await reachableFrom(tree, 'hq', 'hq.wan', 4222)).toBe(true);

    // brno listens on the same ports, but to a connection from above its
    // router forwards nothing.
    for (const port of FRACTAL_PORTS) {
      expect(
        await reachableFrom(tree, 'hq', 'brno.wan', port),
        `port ${String(port)}`,
      ).toBe(false);
    }
    const dropped = await denied(tree);
    for (const port of FRACTAL_PORTS) {
      expect(dropped).toContainEqual(
        expect.stringMatching(
          new RegExp(`^hq -> brno tcp/${String(port)} \\d+$`),
        ),
      );
    }
  });

  it('lets a server below reach nothing of the server above but Fractal', async () => {
    // Fractal crosses the border.
    expect(await reachableFrom(tree, 'brno', 'hq.wan', 4222)).toBe(true);

    // The pages and the API of hq do not, though hq serves them in its LAN.
    expect(await reachableFrom(tree, 'hq', 'hq.wan', CONNECT_PORT)).toBe(true);
    expect(await reachableFrom(tree, 'brno', 'hq.wan', CONNECT_PORT)).toBe(
      false,
    );
    expect(await denied(tree)).toContainEqual(
      expect.stringMatching(
        new RegExp(`^brno -> hq tcp/${String(CONNECT_PORT)} \\d+$`),
      ),
    );
  });
});
