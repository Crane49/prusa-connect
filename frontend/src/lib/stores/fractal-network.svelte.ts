// The servers below this one that its link does not list, and the Fractal
// interfaces of one server, both read through the Fractal module's own routes
// (ADR-20261222-ayn rules 8 and 22).
import { systemTimers, type Timers } from '@prusa/connect-ui/data';
import type { components, Operations } from 'fractal-client';

import type { NodeReading } from '../fractal/network';

export type FractalInterface = components['schemas']['Interface'];

/** What the two stores need of the module's client, so a test hands in a fake. */
export type FractalNetworkClient = Pick<
  Operations,
  'listFractalNodes' | 'listFractalInterfaces'
>;

const NODE_PAGE = 500;
const INTERFACE_PAGE = 100;

// Nothing announces a change further below, so an open page asks again. A
// network of four hundred servers answers with several pages of nodes.
const REFRESH_MS = 15_000;
/** How often every other page asks again, for the count in the menu. */
export const BACKGROUND_REFRESH_MS = 60_000;

// A page names a next one only while more follows it. So an empty page after a
// cursor means that the entry the cursor names left the tree, and what followed
// it was never read.
const requireCursor = (
  after: string | undefined,
  items: readonly unknown[],
): void => {
  if (after !== undefined && items.length === 0) {
    throw new Error('The list changed between two of its pages.');
  }
};

/** Every node below this server. */
export class FractalNetwork {
  readonly #client: FractalNetworkClient;
  readonly #timers: Timers;
  #nodes = $state.raw<NodeReading | undefined>(undefined);
  #loading = $state(false);
  #error = $state<unknown>(undefined);
  #flight: Promise<void> | undefined;
  // Counts the resets. A read that started before a reset records nothing.
  #resets = 0;

  constructor(client: FractalNetworkClient, timers: Timers = systemTimers) {
    this.#client = client;
    this.#timers = timers;
  }

  /** The last answer. Undefined until a read has answered. */
  get nodes(): NodeReading | undefined {
    return this.#nodes;
  }

  get loading(): boolean {
    return this.#loading;
  }

  /** The refusal of the last read, as it was thrown. */
  get error(): unknown {
    return this.#error;
  }

  load(): Promise<void> {
    this.#flight ??= this.#read().finally(() => {
      this.#flight = undefined;
    });

    return this.#flight;
  }

  /** Reads now, and again after each interval. The answer stops it. */
  listen(every = REFRESH_MS): () => void {
    let handle: number | undefined;
    let open = true;
    const turn = async (): Promise<void> => {
      await this.load();
      if (!open) return;
      handle = this.#timers.set(() => void turn(), every);
    };
    void turn();

    return () => {
      open = false;
      if (handle !== undefined) this.#timers.clear(handle);
    };
  }

  reset(): void {
    this.#resets++;
    this.#nodes = undefined;
    this.#loading = false;
    this.#error = undefined;
    this.#flight = undefined;
  }

  async #read(): Promise<void> {
    const resets = this.#resets;
    this.#loading = true;
    try {
      const items: NodeReading['items'][number][] = [];
      let node = '';
      let after: string | undefined;
      do {
        const answer = await this.#client.listFractalNodes({
          query: {
            limit: NODE_PAGE,
            ...(after === undefined ? {} : { after }),
          },
        });
        if (resets !== this.#resets) return;
        requireCursor(after, answer.items);
        node = answer.node;
        items.push(...answer.items);
        after = answer.next;
      } while (after !== undefined);
      this.#nodes = { node, items };
      this.#error = undefined;
    } catch (thrown) {
      if (resets === this.#resets) this.#error = thrown;
    } finally {
      if (resets === this.#resets) this.#loading = false;
    }
  }
}

/** The Fractal interfaces of the server a person looks at. */
export class FractalInterfaces {
  readonly #client: FractalNetworkClient;
  #place = $state<string | undefined>(undefined);
  #items = $state.raw<readonly FractalInterface[]>([]);
  #loading = $state(false);
  #error = $state<unknown>(undefined);
  // Counts the reads. An answer for a server the person left is dropped.
  #reads = 0;

  constructor(client: FractalNetworkClient) {
    this.#client = client;
  }

  /** The place of the server that was read last. */
  get place(): string | undefined {
    return this.#place;
  }

  get items(): readonly FractalInterface[] {
    return this.#items;
  }

  get loading(): boolean {
    return this.#loading;
  }

  get error(): unknown {
    return this.#error;
  }

  /** Reads the interfaces of the server at this place, such as `hq/brno`. */
  async load(place: string): Promise<void> {
    const read = ++this.#reads;
    if (place !== this.#place) this.#items = [];
    this.#place = place;
    this.#loading = true;
    this.#error = undefined;
    try {
      const items = await this.#own(place);
      if (read === this.#reads) this.#items = items;
    } catch (thrown) {
      if (read === this.#reads) this.#error = thrown;
    } finally {
      if (read === this.#reads) this.#loading = false;
    }
  }

  reset(): void {
    this.#reads++;
    this.#place = undefined;
    this.#items = [];
    this.#loading = false;
    this.#error = undefined;
  }

  // The route answers the server and everything below it, ordered by place, so
  // the server's own interfaces come first and the rest is never asked for.
  async #own(place: string): Promise<FractalInterface[]> {
    const own: FractalInterface[] = [];
    let after: string | undefined;
    do {
      const answer = await this.#client.listFractalInterfaces({
        path: { path: place },
        query: {
          limit: INTERFACE_PAGE,
          ...(after === undefined ? {} : { after }),
        },
      });
      requireCursor(after, answer.items);
      const mine = answer.items.filter((item) => item.node === place);
      own.push(...mine);
      after = mine.length === answer.items.length ? answer.next : undefined;
    } while (after !== undefined);

    return own;
  }
}
