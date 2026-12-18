import { readdirSync } from 'node:fs';

import { defineConfig } from 'vitest/config';

// The Fractal suites. Each drives a real Chromium over the web pages of
// several Connect servers joined by Fractal, each server in a container of the
// compose file of a tree. `scripts/check-fractal.sh` builds the server image
// and runs this; the global setup builds the rest, starts a tree for each
// suite and removes it.
//
// A suite is a folder in test/fractal/suites/: its tests, and its suite.ts,
// which names the tree it runs over. Each is a project named after its folder,
// so `--project <suite>` runs one of them. The suites run at the same time,
// each over a tree of its own. The files of one suite run at the same time
// too, over its one tree, so cases that build on each other stay in one file,
// where they run in order.
//
// A config of its own, because `pnpm run check` cannot run it: it needs
// Docker and minutes.
const root = new URL('../..', import.meta.url).pathname;

const SUITES = readdirSync(new URL('suites/', import.meta.url), {
  withFileTypes: true,
})
  .filter((entry) => entry.isDirectory())
  .map((entry) => entry.name)
  .sort();

export default defineConfig({
  test: {
    root,
    globalSetup: ['./test/fractal/global-setup.ts'],
    projects: SUITES.map((name) => ({
      test: {
        name,
        root,
        include: [`test/fractal/suites/${name}/**/*.test.ts`],
        environment: 'node',
        testTimeout: 180_000,
        hookTimeout: 180_000,
      },
    })),
  },
});
