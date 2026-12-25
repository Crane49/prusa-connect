// What a person looks at on the Fractal page. The tree and the map share one,
// so a server selected in one is selected in the other (ADR-20261222-ayn
// rule 17).
import { SvelteMap, SvelteSet } from 'svelte/reactivity';

import {
  isTroubled,
  type Network,
  type NetworkFilter,
  type NetworkServer,
  SELF,
} from './network';

export class NetworkView {
  #selected = $state(SELF);
  readonly #open = new SvelteSet([SELF]);
  // Only what a person opened or closed on the map.
  readonly #branches = new SvelteMap<string, boolean>();
  #detail = $state(false);
  #toFocus: string | undefined;
  #filter = $state.raw<NetworkFilter>({ search: '', problems: false });

  /** The key of the selected server, which may have left the network. */
  get selected(): string {
    return this.#selected;
  }

  /** The keys of the open rows. Read-only by design: `toggle` changes them. */
  get open(): ReadonlySet<string> {
    return this.#open;
  }

  get filter(): NetworkFilter {
    return this.#filter;
  }

  /**
   * Whether a person asked for the panel of the selected server, where the
   * page does not show it all the time.
   */
  get detail(): boolean {
    return this.#detail;
  }

  /** Selects a server, shows its panel and opens every row over it. */
  select(key: string): void {
    this.point(key);
    this.#detail = true;
  }

  closeDetail(): void {
    this.#detail = false;
  }

  /** Selects a server the way `select` does, and leaves the panel alone. */
  point(key: string): void {
    this.#selected = key;
    this.#open.add(SELF);
    const parents = key.split('/').slice(0, -1);
    parents.forEach((_, at) => {
      this.#open.add(parents.slice(0, at + 1).join('/'));
    });
  }

  /**
   * Shows what is under a server in the whole tree. The mark a person opened it
   * from is gone then, so the tree takes the focus to the row of the server.
   */
  openBranch(key: string): void {
    this.clear();
    this.select(key);
    this.#open.add(key);
    this.#toFocus = key;
  }

  /** The key of the row a tree has to focus when it appears, asked for once. */
  takeFocus(): string | undefined {
    const key = this.#toFocus;
    this.#toFocus = undefined;

    return key;
  }

  toggle(key: string): void {
    if (this.#open.has(key)) this.#open.delete(key);
    else this.#open.add(key);
  }

  /**
   * Whether the map draws what is below a server. A branch with a problem is
   * open until a person closes it, so no lost connection is out of sight.
   */
  readonly isBranchOpen = (server: NetworkServer): boolean =>
    this.#branches.get(server.key) ??
    (server.key === SELF || isTroubled(server));

  toggleBranch(server: NetworkServer): void {
    this.#branches.set(server.key, !this.isBranchOpen(server));
  }

  /** Opens every server on the map. */
  expandAll(network: Network): void {
    for (const { key, children } of network.servers.values()) {
      if (children.length > 0) this.#branches.set(key, true);
    }
  }

  /** Forgets what a person opened and closed on the map. */
  showOverview(): void {
    this.#branches.clear();
  }

  narrow(next: Partial<NetworkFilter>): void {
    this.#filter = { ...this.#filter, ...next };
  }

  clear(): void {
    this.#filter = { search: '', problems: false };
  }
}
