import { defineConfig } from 'vitest/config';

// The Fractal lane. It drives a real Chromium over the web pages of several
// Connect servers joined by Fractal, each in a container of
// docker-compose.fractal.yml. `scripts/check-fractal.sh` builds the images and
// runs this; the global setup starts the tree and removes it.
//
// A config of its own, because `pnpm run check` cannot run it: it needs
// Docker and minutes.
export default defineConfig({
  test: {
    name: 'fractal',
    root: new URL('../..', import.meta.url).pathname,
    include: ['test/fractal/**/*.test.ts'],
    environment: 'node',
    globalSetup: ['./test/fractal/global-setup.ts'],
    // One file at a time, over the one tree: a test reads what the tests
    // before it changed.
    fileParallelism: false,
    sequence: { concurrent: false },
    testTimeout: 180_000,
    hookTimeout: 180_000,
  },
});
