// The link frames as a page reads them: a server that joined, a connection
// that closed or opened again, and the whole state of a link. The
// payload crosses into our code as `unknown`, so every member is read behind
// a check (typescript.md).
import type { EventType, StreamEvent } from '@prusa/connect';

import type { LinkInstance } from './services/link';

const STATE_CHANGED = 'com.prusa.connect.link.state.changed';
const JOINED = 'com.prusa.connect.link.node.joined';
const APPROVED = 'com.prusa.connect.link.node.approved';
const REVOKED = 'com.prusa.connect.link.node.revoked';
const LOST = 'com.prusa.connect.link.node.lost';
const RETURNED = 'com.prusa.connect.link.node.returned';

/** The events after which a reading of the links is out of date. */
export const LINK_EVENTS: readonly EventType[] = [
  STATE_CHANGED,
  JOINED,
  APPROVED,
  REVOKED,
  LOST,
  RETURNED,
];

/** What a page keeps of one link between two events about it. */
export interface LinkReading {
  /**
   * Whether the connection to the server above works. Undefined for a server
   * that joins none.
   */
  readonly above: boolean | undefined;
  /** The nodes that wait for approval. */
  readonly waiting: readonly string[];
  /** The nodes that are admitted. */
  readonly admitted: readonly string[];
}

/** One link frame, read. */
export type LinkChange =
  | {
      readonly kind: 'joined';
      readonly server: string;
      /** The node is a printer of this server and no other server. */
      readonly printer: boolean;
      readonly waiting: boolean;
    }
  | {
      readonly kind: 'lost' | 'returned';
      readonly server: string;
      readonly printer: boolean;
    }
  | (LinkReading & {
      /** The whole state of one link, which every change of it sends. */
      readonly kind: 'reading';
      /** The link the frame is about, as `link:<name>`. */
      readonly link: string;
    });

const memberOf = (value: unknown, name: string): unknown =>
  typeof value === 'object' && value !== null
    ? // The check above is what makes the cast true.
      (value as Record<string, unknown>)[name]
    : undefined;

const textIn = (value: unknown, name: string): string | undefined => {
  const member = memberOf(value, name);

  return typeof member === 'string' && member !== '' ? member : undefined;
};

const JOINING_STATES: ReadonlySet<string> = new Set([
  'joining',
  'connected',
  'lost',
  'denied',
]);

const aboveIn = (payload: unknown): boolean | undefined => {
  const state = textIn(memberOf(payload, 'uplink'), 'state');

  return state !== undefined && JOINING_STATES.has(state)
    ? state === 'connected'
    : undefined;
};

const nodesIn = (payload: unknown, admission: string): string[] => {
  const nodes = memberOf(payload, 'nodes');

  return (Array.isArray(nodes) ? nodes : [])
    .filter((node: unknown) => textIn(node, 'admission') === admission)
    .flatMap((node: unknown) => textIn(node, 'id') ?? []);
};

/** The same reading from a link the page read itself. */
export const linkReadingOf = (
  link: Pick<LinkInstance, 'uplink' | 'nodes'>,
): LinkReading => ({
  above: aboveIn(link),
  waiting: nodesIn(link, 'pending'),
  admitted: nodesIn(link, 'admitted'),
});

/** Reads one link frame, and answers `undefined` for any other event. */
export const linkChangeOf = (event: StreamEvent): LinkChange | undefined => {
  if (event.type === STATE_CHANGED) {
    return {
      kind: 'reading',
      link: event.envelope.subject ?? '',
      above: aboveIn(event.payload),
      waiting: nodesIn(event.payload, 'pending'),
      admitted: nodesIn(event.payload, 'admitted'),
    };
  }

  const server = textIn(event.payload, 'node');
  if (server === undefined) return undefined;
  const printer = textIn(event.payload, 'kind') === 'printer';
  if (event.type === JOINED) {
    return {
      kind: 'joined',
      server,
      printer,
      waiting: textIn(event.payload, 'admission') === 'pending',
    };
  }
  if (event.type === LOST) return { kind: 'lost', server, printer };
  if (event.type === RETURNED) return { kind: 'returned', server, printer };

  return undefined;
};
