// The trees of the suites that run. Each project of vitest.config.ts is a
// suite, a folder in suites/, and its suite.ts names the tree it runs over.
// Every suite gets a tree of its own.
//
// This is the global setup of the root project, which Vitest runs once,
// whichever suites run: the global setups of the projects would run one after
// another, and a tree takes a minute to start. So it builds the images of each
// compose file once, then starts and prepares the trees of all the suites at
// the same time, and removes them after the last test. With
// PCL_FRACTAL_KEEP=1 the trees stay up after the run, to be looked at in a
// browser.
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

import type { TestProject } from 'vitest/node';

import { build, fromRoot, remove, type Running, start } from './tree.ts';

/**
 * The running tree of the suite with this name, from its suite.ts. The path is
 * put together at run time and Vite is told to leave it alone: from a template
 * such as `./suites/${suite}/suite.ts` it would bake the suites it finds into
 * the transformed module, and Vitest keeps that module while this file stays
 * the same, so a suite added later would not be found.
 */
const treeOf = async (suite: string): Promise<Running> => {
  const file = pathToFileURL(
    join(fromRoot('frontend/test/fractal/suites'), suite, 'suite.ts'),
  ).href;
  // An import of a path built at run time is typed any. Every suite.ts
  // default-exports the suiteTree() of its tree, which tsc checks there.
  const module = (await import(/* @vite-ignore */ file)) as {
    default: Running;
  };

  return module.default;
};

/** Starts a tree from nothing and prepares it. */
const grow = async (tree: Running): Promise<void> => {
  await remove(tree);
  await start(tree);
  await tree.tree.prepare(tree);
};

export default async (root: TestProject): Promise<() => Promise<void>> => {
  const suites = root.vitest.projects
    .filter((one) => one !== root)
    .map((one) => one.name);
  const trees = await Promise.all(suites.map(treeOf));
  const keep = process.env.PCL_FRACTAL_KEEP === '1';
  const removeAll = async (): Promise<void> => {
    if (!keep) await Promise.all(trees.map(remove));
  };

  for (const composition of new Set(trees.map((one) => one.tree.composition))) {
    const tree = trees.find((one) => one.tree.composition === composition);
    if (tree) await build(tree.tree);
  }

  const grown = await Promise.allSettled(trees.map(grow));
  const failed = grown.flatMap((result, at) =>
    result.status === 'rejected'
      ? [`${suites[at] ?? '?'}: ${String(result.reason)}`]
      : [],
  );
  if (failed.length > 0) {
    // vitest can fail to print an error a global setup throws, and then
    // names only its own, so the reason goes to the log first.
    process.stderr.write(`a tree did not grow:\n${failed.join('\n')}\n`);
    await removeAll();
    throw new Error(`a tree did not grow:\n${failed.join('\n')}`);
  }

  return removeAll;
};
