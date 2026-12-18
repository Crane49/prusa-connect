// The suite printers runs over a basic tree of its own, trees/basic.ts.
import { suiteTree } from '../../tree.ts';
import basic from '../../trees/basic.ts';

export default suiteTree(import.meta.url, basic);
