// What one reading of a link says about each connection of this server
// (ADR-20261222-ayn rule 7). The page, the menu and the bell read it here, so
// the three never disagree.
import type { LinkInstance, LinkNode } from './services/link';

/** The state of one connection, as a person reads it. */
export type ServerConnection = 'connected' | 'lost' | 'waiting' | 'removed';

/** The state of the connection to a server directly below. */
export const nodeStateOf = (
  node: Pick<LinkNode, 'admission' | 'alive'>,
): ServerConnection => {
  if (node.admission === 'pending') return 'waiting';
  if (node.admission === 'revoked') return 'removed';

  return node.alive ? 'connected' : 'lost';
};

/**
 * The state of the connection to the server above, or `undefined` for a
 * server that joins none. The core sorts the refusals of the protocol.
 */
export const uplinkStateOf = (
  link: Pick<LinkInstance, 'uplink' | 'procedure'> | undefined,
): ServerConnection | undefined => {
  const state = link?.uplink?.state;
  if (state === undefined || state === 'not_configured') return undefined;
  if (state === 'connected') return 'connected';
  if (state === 'denied') {
    const refusal = link?.procedure?.refusal;
    if (refusal === 'waiting' || refusal === 'removed') return refusal;
  }

  return 'lost';
};

/** The servers directly below, without the printers of this server. */
export const serversBelow = (
  link: Pick<LinkInstance, 'nodes'>,
): readonly LinkNode[] =>
  (link.nodes ?? []).filter((node) => node.kind !== 'printer');
