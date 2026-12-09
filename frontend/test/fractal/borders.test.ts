// The borders between the sites of the tree. Each server is in a site of its
// own, and the router of a site forwards into it only what the rules in
// fractal-fixture.yml allow: a server below opening the NATS ports of the
// server above. A server above has no way to open a connection down the tree,
// so whatever it learns of a server below came over a connection that server
// opened.
import { describe, expect, it } from 'vitest';

import { denied, forgetDenied, reachableFromHq } from './tree.ts';

describe('the borders between the sites of the tree', () => {
  it('drops a connection opened down the tree, and says so', async () => {
    try {
      // The machine can open a connection at all: hq.wan is hq itself in its
      // own site, with no router between.
      expect(await reachableFromHq('hq.wan', 4222)).toBe(true);

      // brno opens the same port, but to a connection from above its router
      // forwards nothing.
      expect(await reachableFromHq('brno.wan', 4222)).toBe(false);
      expect(await denied()).toContainEqual(
        expect.stringMatching(/^hq -> brno tcp\/4222 \d+$/),
      );
    } finally {
      await forgetDenied();
    }
  });
});
