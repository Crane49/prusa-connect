// The Fractal links this server declares, for the Fractal page.
import { parentNodeOf } from '../domain/remote';
import { type DataFault, faultOf } from './fault';
import type { Fleet } from './fleet.svelte';
import { LINK_EVENTS } from './link-events';
import {
  decideNode,
  FRACTAL_LINK,
  type LinkAccess,
  type LinkClient,
  type LinkInstance,
  type LinkNode,
  NODE_PENDING,
  type NodeDecision,
  readLink,
  readLinkAccess,
  readLinks,
} from './services/link';
import { systemTimers, type Timers } from './timers';

/** How the store is built beyond its client. */
export interface LinkOptions {
  /** The wait between refreshes, in milliseconds. */
  readonly refreshMs?: number;
  readonly timers?: Timers;
  /** Called once this server turned a waiting one away. */
  readonly onReject?: (nodeId: string) => void;
}

const DEFAULT_REFRESH_MS = 5000;
// A server above that restarts loses and gets back every connection at once,
// and each one is an event. One read answers for the burst.
const EVENT_SETTLE_MS = 250;

// The stream skipped events, and one about a link may be among them.
const CONTINUITY_LOST = 'com.prusa.connect.stream.continuity.lost';

// Another request than the compared one waits under this name, or none does.
const REQUEST_CHANGED = 'core.resource/LINK_REQUEST_CHANGED';

const NO_ACCESS: LinkAccess = {
  configure: false,
  connect: false,
  operate: false,
};

interface Deciding {
  readonly node: string;
  readonly decision: NodeDecision;
}

interface Refusal {
  readonly node: string;
  readonly fault: DataFault;
}

/**
 * A shared store, so a class (svelte-5.md). The client comes in through the
 * constructor, which lets a test pass a fake.
 *
 * A node's `alive` and `latency_ms` move without an event, so the page reads
 * the links again on a tick rather than waiting for one. The tick runs only
 * while the page asks for it, and `stop()` ends it.
 */
export class Link {
  readonly #client: LinkClient;
  readonly #timers: Timers;
  readonly #refreshMs: number;
  readonly #onReject: ((nodeId: string) => void) | undefined;

  #items = $state.raw<readonly LinkInstance[]>([]);
  #name = $state<string>(FRACTAL_LINK);
  #loading = $state(false);
  #loaded = $state(false);
  #error = $state<DataFault | undefined>(undefined);
  #refusals = $state.raw<readonly Refusal[]>([]);
  #deciding = $state.raw<readonly Deciding[]>([]);
  #access = $state.raw<LinkAccess>(NO_ACCESS);
  #accessRead = $state(false);
  #flight: Promise<void> | undefined;
  // False once the page closed. A tick whose read is under way asks it.
  #listening = false;
  #handle: number | undefined;
  #eventHandle: number | undefined;
  // Counts the decisions and the operations that landed. A read that started before one would
  // put the old row back.
  #decided = 0;
  // Counts the resets. A read that started before a reset records nothing.
  #resets = 0;

  constructor(client: LinkClient, options: LinkOptions = {}) {
    this.#client = client;
    this.#timers = options.timers ?? systemTimers;
    this.#refreshMs = options.refreshMs ?? DEFAULT_REFRESH_MS;
    this.#onReject = options.onReject;
  }

  /** Read-only by design: the collection is the server's (svelte-5.md). */
  get items(): readonly LinkInstance[] {
    return this.#items;
  }

  get loading(): boolean {
    return this.#loading;
  }

  /** True once a read has answered, which tells a server with no link from an unread one. */
  get loaded(): boolean {
    return this.#loaded;
  }

  get error(): DataFault | undefined {
    return this.#error;
  }

  /** What this person may do. All are false until `readAccess` answered. */
  get access(): LinkAccess {
    return this.#access;
  }

  /** True once `readAccess` answered, which tells a refusal from an unread one. */
  get accessRead(): boolean {
    return this.#accessRead;
  }

  /**
   * The link being looked at. It is the one the wizards set up unless another
   * was selected, also when the server declares another one first.
   */
  readonly current: LinkInstance | undefined = $derived(
    this.#items.find((row) => row.name === this.#name),
  );

  /** True when this server declares that link. */
  readonly declared: boolean = $derived(this.current !== undefined);

  /** True when the link is switched on. */
  readonly enabled: boolean = $derived(this.current?.enabled ?? false);

  /** True when the link is switched on and running. */
  readonly running: boolean = $derived(this.current?.running ?? false);

  /** This server's role in the tree, as the instance reports it. */
  readonly mode: string | undefined = $derived(this.current?.mode);

  /** How a node joins: it inherits the parent's permissions, or it is granted them. */
  readonly enrolment: string | undefined = $derived(this.current?.enrolment);

  /** This server's key, which the parent admits it by. */
  readonly publicKey: string | undefined = $derived(this.current?.public_key);

  /** The other servers on the link. */
  readonly nodes: readonly LinkNode[] = $derived(this.current?.nodes ?? []);

  /**
   * The Node ID of the server directly above, on the first link that names
   * one. `undefined` while no link joins a server above.
   */
  readonly parent: string | undefined = $derived(
    this.#items
      .filter(
        (row) =>
          row.uplink !== undefined && row.uplink.state !== 'not_configured',
      )
      .map((row) => parentNodeOf(row.node_path))
      .find((id) => id !== undefined),
  );

  /** The nodes that have joined and are talking. */
  readonly alive: readonly LinkNode[] = $derived(
    this.nodes.filter((node) => node.alive),
  );

  /** The nodes waiting for somebody here to admit them. */
  readonly pending: readonly LinkNode[] = $derived(
    this.nodes.filter((node) => node.admission === NODE_PENDING),
  );

  /** True while an approval for this node is in flight. */
  approving(nodeId: string): boolean {
    return this.#deciding.some(
      (one) => one.node === nodeId && one.decision === 'approve',
    );
  }

  /** The decision about this node that is in flight, if one is. */
  deciding(nodeId: string): NodeDecision | undefined {
    return this.#deciding.find((one) => one.node === nodeId)?.decision;
  }

  /**
   * Why the last decision about this node was refused, kept until the next
   * decision about it.
   */
  refusalOf(nodeId: string): DataFault | undefined {
    return this.#refusals.find((one) => one.node === nodeId)?.fault;
  }

  /** Looks at one link by name. */
  select(name: string): void {
    this.#name = name;
  }

  /** A second call while one read is in flight is given that read. */
  load(): Promise<void> {
    if (this.#flight) return this.#flight;

    const flight = this.#read().finally(() => {
      if (this.#flight === flight) this.#flight = undefined;
    });
    this.#flight = flight;

    return flight;
  }

  /**
   * Reads the links every `refreshMs`. The returned function stops the tick,
   * and the page calls it when it closes (svelte-testing.md).
   */
  listen(): () => void {
    this.#listening = true;
    this.#schedule();

    return () => {
      this.stop();
    };
  }

  /** Stops the refresh tick. */
  stop(): void {
    this.#listening = false;
    this.#dropTick();
  }

  /**
   * Reads the links again after each event about them. The returned function
   * stops it.
   */
  watch(fleet: Pick<Fleet, 'subscribe'>): () => void {
    const unsubscribe = fleet.subscribe((event) => {
      if (event.type !== CONTINUITY_LOST && !LINK_EVENTS.includes(event.type)) {
        return;
      }
      this.#eventHandle ??= this.#timers.set(() => {
        this.#eventHandle = undefined;
        // A read on its way may have left before the event.
        void Promise.resolve(this.#flight).then(() => this.load());
      }, EVENT_SETTLE_MS);
    });

    return () => {
      unsubscribe();
      this.#dropEventRead();
    };
  }

  /** Reads what this person may do. A refused read leaves every action away. */
  async readAccess(): Promise<void> {
    const resets = this.#resets;
    let access = NO_ACCESS;
    try {
      access = await readLinkAccess(this.#client);
    } catch {
      // The core still decides every write, so this only hides what it would
      // refuse.
    }
    if (resets !== this.#resets) return;
    this.#access = access;
    this.#accessRead = true;
  }

  /**
   * Admits one waiting node. With the key a person compared, the server
   * refuses a node that has another key by now.
   */
  approve(nodeId: string, publicKey?: string): Promise<boolean> {
    return this.#decide(nodeId, 'approve', publicKey);
  }

  /** Turns one waiting node away. */
  reject(nodeId: string): Promise<boolean> {
    return this.#decide(nodeId, 'reject');
  }

  /** Takes the admission of one node back. Its name stays refused here. */
  revoke(nodeId: string): Promise<boolean> {
    return this.#decide(nodeId, 'revoke');
  }

  /** Forgets the refusal about one node. */
  dismissRefusal(nodeId: string): void {
    this.#refusals = this.#refusals.filter((one) => one.node !== nodeId);
  }

  /** Forgets what a person was allowed to read. */
  reset(): void {
    this.#resets += 1;
    this.stop();
    this.#dropEventRead();
    this.#items = [];
    this.#name = FRACTAL_LINK;
    this.#loading = false;
    this.#loaded = false;
    this.#error = undefined;
    this.#refusals = [];
    this.#deciding = [];
    this.#access = NO_ACCESS;
    this.#accessRead = false;
    this.#flight = undefined;
  }

  /**
   * Called when an operation on a link starts. The returned function puts its
   * answer in the list, and does nothing once the store was reset.
   */
  recorder(): (instance: LinkInstance) => void {
    const resets = this.#resets;

    return (instance) => {
      if (resets !== this.#resets) return;
      this.#decided += 1;
      this.#replace(instance);
    };
  }

  /** Reads one link again, for a page looking at a single instance. */
  async refresh(name: string): Promise<void> {
    try {
      this.#replace(await readLink(this.#client, name));
      this.#error = undefined;
    } catch (thrown) {
      this.#error = faultOf(thrown);
    }
  }

  // The answer is the whole instance, so the row is replaced from it rather
  // than by reading the list again. Answers whether the server took it.
  async #decide(
    nodeId: string,
    decision: NodeDecision,
    publicKey?: string,
  ): Promise<boolean> {
    const name = this.current?.name;
    if (name === undefined || this.deciding(nodeId) !== undefined) return false;

    const resets = this.#resets;
    this.#deciding = [...this.#deciding, { node: nodeId, decision }];
    this.dismissRefusal(nodeId);
    try {
      const instance = await decideNode(
        this.#client,
        decision,
        name,
        nodeId,
        publicKey,
      );
      if (resets !== this.#resets) return false;
      this.#decided += 1;
      this.#replace(instance);
      if (decision === 'reject') this.#onReject?.(nodeId);

      return true;
    } catch (thrown) {
      if (resets === this.#resets) {
        this.#refusals = [
          ...this.#refusals,
          { node: nodeId, fault: faultOf(thrown) },
        ];
        // The person compares again, so the page needs the key of today.
        if (faultOf(thrown).code === REQUEST_CHANGED) await this.load();
      }

      return false;
    } finally {
      this.#deciding = this.#deciding.filter((one) => one.node !== nodeId);
    }
  }

  #dropTick(): void {
    if (this.#handle === undefined) return;

    this.#timers.clear(this.#handle);
    this.#handle = undefined;
  }

  #dropEventRead(): void {
    if (this.#eventHandle === undefined) return;

    this.#timers.clear(this.#eventHandle);
    this.#eventHandle = undefined;
  }

  #replace(instance: LinkInstance): void {
    const at = this.#items.findIndex((row) => row.name === instance.name);
    if (at < 0) {
      this.#items = [...this.#items, instance];

      return;
    }

    const next = [...this.#items];
    next[at] = instance;
    this.#items = next;
  }

  // The tick goes through load() rather than straight to the read, so a
  // refresh that fires while the page's own read is in flight joins it instead
  // of sending a second one (svelte-data.md).
  #schedule(): void {
    this.#dropTick();
    this.#handle = this.#timers.set(() => {
      this.#handle = undefined;
      void this.load().finally(() => {
        if (this.#listening) this.#schedule();
      });
    }, this.#refreshMs);
  }

  async #read(): Promise<void> {
    const resets = this.#resets;
    this.#loading = true;
    try {
      let page;
      let decided;
      do {
        decided = this.#decided;
        page = await readLinks(this.#client);
        if (resets !== this.#resets) return;
      } while (decided !== this.#decided);
      this.#items = page.items ?? [];
      this.#loaded = true;
      this.#error = undefined;
    } catch (thrown) {
      if (resets === this.#resets) this.#error = faultOf(thrown);
    } finally {
      if (resets === this.#resets) this.#loading = false;
    }
  }
}

/** One store per page, built where the application builds its `PrusaConnect`. */
export const createLink = (client: LinkClient, options?: LinkOptions): Link =>
  new Link(client, options);
