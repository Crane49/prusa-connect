// The suite setup runs over a setup tree of its own, trees/setup.ts.
import { suiteTree } from '../../tree.ts';
import setup from '../../trees/setup.ts';

export default suiteTree(import.meta.url, setup);
