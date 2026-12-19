// A printer of a server below this one (ADR-20261219-5m2, ADR-20261219-3jt).
// It is an ordinary device here, with a `source` naming the servers down to
// the one that holds it, and three readings the link adds to its state.
import type { Device } from './command';

/** False while the printer is away from the server that holds it. */
export const REMOTE_CONNECTED_PATH = '/remote/connected';
/** When the server that holds the printer last heard from it, Unix ms. */
export const REMOTE_LAST_SEEN_PATH = '/remote/last_seen';
/** Whether the server that holds the printer lets the servers above control it. */
export const REMOTE_CONTROL_PATH = '/remote/control';

/**
 * The servers from this one down to the one that holds the printer, this
 * server left out. `undefined` for a printer of this server.
 */
export const sourcePathOf = (device: Device): readonly string[] | undefined => {
  const path = device.source?.path;

  return path && path.length > 0 ? path : undefined;
};

/** The server that holds the printer, or `undefined` for one of this server. */
export const holdingServerOf = (device: Device): string | undefined =>
  sourcePathOf(device)?.at(-1);

/**
 * Whether the printer reports now. A printer of a server below reads as not
 * reporting while it is away from that server, even though the link to that
 * server is up.
 */
export const isReporting = (device: Device): boolean =>
  device.connected && device.state[REMOTE_CONNECTED_PATH] !== false;

/**
 * When the printer was last heard from, while it is not reporting: when its
 * session here ended, or when the server that holds it last heard from it.
 * `undefined` while it reports, and for a printer that never said.
 */
export const notReportingSinceOf = (device: Device): string | undefined => {
  if (isReporting(device)) return undefined;
  if (device.departed?.at !== undefined) return device.departed.at;
  const seen = device.state[REMOTE_LAST_SEEN_PATH];

  return typeof seen === 'number' && Number.isFinite(seen) && seen > 0
    ? new Date(seen).toISOString()
    : undefined;
};

/**
 * The server that refuses control from above, or `undefined` when nothing
 * refuses it. Only the server that holds the printer decides; the servers
 * between pass a call on (ADR-20261219-3jt rules 6 to 9).
 */
export const controlRefusedByOf = (device: Device): string | undefined =>
  sourcePathOf(device) !== undefined &&
  device.state[REMOTE_CONTROL_PATH] === false
    ? holdingServerOf(device)
    : undefined;

/**
 * Whether the name is the one this server made up because the server that
 * holds the printer sends none: its model and the last four characters of
 * its serial, or of its key (ADR-20261219-5m2 rule 19).
 */
export const isMadeUpNameOf = (device: Device): boolean => {
  if (sourcePathOf(device) === undefined) return false;
  const tail = (device.serial !== '' ? device.serial : device.unit_uid).slice(
    -4,
  );

  return device.name === `${device.model} …${tail}`;
};

/**
 * The server directly above this one, read from where this server sits in
 * the tree (`root/…/above/here`). `undefined` for a root, and before the link
 * has joined.
 */
export const parentNodeOf = (
  nodePath: string | undefined,
): string | undefined => {
  const segments = nodePath?.split('/') ?? [];

  return segments.length > 1 ? segments.at(-2) : undefined;
};

/** The subject a call from that server runs as here. */
export const nodeSubjectOf = (nodeId: string): string => `node:${nodeId}`;
