// The operations that connect this server to others, change what the server
// above may do and take this one out again (ADR-20261222-34r), for the wizard
// of the Fractal page.
import { type DataFault, faultOf, NETWORK_FAULT, UNKNOWN_FAULT } from './fault';
import type { Link } from './link.svelte';
import {
  FRACTAL_LINK,
  type LinkInstance,
  type LinkOperation,
  type LinkSetupClient,
  operateLink,
} from './services/link';

// A proxy in front of the server answers with one of these when it gives up
// waiting, and then the problem has no code.
const GATEWAY_STATUSES: readonly (number | undefined)[] = [502, 504];

const isUnanswered = ({ code, status }: DataFault): boolean =>
  code === NETWORK_FAULT ||
  (code === UNKNOWN_FAULT && GATEWAY_STATUSES.includes(status));

/**
 * Built once for each opening of the wizard, so a refusal ends with the dialog
 * it was shown in. The link itself stays in the shared `Link`: the answer of
 * an operation lands there, and its refresh follows the step the link is at.
 */
export class LinkSetup {
  readonly #client: LinkSetupClient;
  readonly #links: Link;

  #checking = $state(false);
  #looking = $state(false);
  #running = $state(false);
  #fault = $state.raw<DataFault | undefined>(undefined);
  #unanswered = $state(false);
  #abort: AbortController | undefined;

  constructor(client: LinkSetupClient, links: Link) {
    this.#client = client;
    this.#links = links;
  }

  /** The link the operations set up. Undefined while this server has none. */
  get link(): LinkInstance | undefined {
    return this.#links.items.find(({ name }) => name === FRACTAL_LINK);
  }

  /** True while an operation runs that changes this server. */
  get running(): boolean {
    return this.#running;
  }

  /** True while any request is in flight. A second one is not sent then. */
  get busy(): boolean {
    return this.#checking || this.#looking || this.#running;
  }

  /** True while the link is read to see how an unanswered operation went. */
  get looking(): boolean {
    return this.#looking;
  }

  /** Why the last request was refused, kept until the next one. */
  get fault(): DataFault | undefined {
    return this.#fault;
  }

  /**
   * True after an operation whose answer never came. The server may have
   * carried it out or may still be at it, so `link` says how it went.
   */
  get unanswered(): boolean {
    return this.#unanswered;
  }

  /** Makes every check of the operation and changes nothing. */
  async check(operation: LinkOperation): Promise<LinkInstance | undefined> {
    if (this.busy) return undefined;

    const abort = new AbortController();
    this.#abort = abort;
    this.#checking = true;
    this.#forget();
    try {
      const answer = await operateLink(
        this.#client,
        operation,
        true,
        abort.signal,
      );

      return abort.signal.aborted ? undefined : answer;
    } catch (thrown) {
      if (!abort.signal.aborted) this.#fault = faultOf(thrown);

      return undefined;
    } finally {
      if (this.#abort === abort) this.#endCheck();
    }
  }

  /** Carries the operation out. Undefined when the server refused it. */
  async run(operation: LinkOperation): Promise<LinkInstance | undefined> {
    if (this.busy) return undefined;

    const record = this.#links.recorder();
    this.#running = true;
    this.#forget();
    try {
      const answer = await operateLink(this.#client, operation, false);
      record(answer);

      return answer;
    } catch (thrown) {
      const fault = faultOf(thrown);
      this.#unanswered = isUnanswered(fault);
      this.#fault = fault;
      if (this.#unanswered) await this.#links.load();

      return undefined;
    } finally {
      this.#running = false;
    }
  }

  /** Reads the link again after an operation whose answer never came. */
  async look(): Promise<void> {
    if (this.busy) return;

    this.#looking = true;
    try {
      await this.#links.load();
    } finally {
      this.#looking = false;
    }
  }

  /**
   * Drops the check in flight and the last refusal. An operation that runs is
   * not stopped, because the server finishes it either way.
   */
  dismiss(): void {
    this.#abort?.abort();
    this.#endCheck();
    this.#forget();
  }

  #forget(): void {
    this.#fault = undefined;
    this.#unanswered = false;
  }

  #endCheck(): void {
    this.#abort = undefined;
    this.#checking = false;
  }
}
