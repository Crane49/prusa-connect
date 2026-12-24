// The printers under each server by what they do (ADR-20261222-ayn rule 16).
// The link lists a printer as a node and says nothing of its state, so the
// states come from the printers this person may see.
import {
  type Device,
  isReporting,
  printerStateOf,
  sourcePathOf,
  STATE_PATH,
} from '@prusa/connect-ui/domain';

import { type NetworkServer, SELF } from './network';

export interface PrinterStates {
  readonly printing: number;
  readonly ready: number;
  readonly notReporting: number;
  /** Every printer read here, in any state. */
  readonly read: number;
}

/** The states by the key of a server, with everything below it counted in. */
export type PrintersByServer = ReadonlyMap<string, PrinterStates>;

const NOTHING: PrinterStates = {
  printing: 0,
  ready: 0,
  notReporting: 0,
  read: 0,
};

const stateOf = (device: Device): keyof PrinterStates | undefined => {
  if (!isReporting(device)) return 'notReporting';
  const word = device.state[STATE_PATH];
  const state = printerStateOf(typeof word === 'string' ? word : '');
  if (state === 'PRINTING') return 'printing';

  return state === 'READY' ? 'ready' : undefined;
};

export const printersByServerOf = (
  devices: readonly Device[],
): PrintersByServer => {
  const all = new Map<string, PrinterStates>();
  for (const device of devices) {
    const path = sourcePathOf(device) ?? [];
    const state = stateOf(device);
    const keys = [
      SELF,
      ...path.map((_, at) => path.slice(0, at + 1).join('/')),
    ];
    for (const key of keys) {
      const before = all.get(key) ?? NOTHING;
      all.set(key, {
        ...before,
        read: before.read + 1,
        ...(state === undefined ? {} : { [state]: before[state] + 1 }),
      });
    }
  }

  return all;
};

/** What the page can say about the printers under one server. */
export interface PrinterSummary {
  /** Undefined while the server has reported nothing. */
  readonly total: number | undefined;
  /** Undefined until the printers are read. */
  readonly states: PrinterStates | undefined;
  /** Whether the server is lost, so nothing knows what its printers do. */
  readonly lost: boolean;
  /** The printers whose state this person cannot see. */
  readonly unread: number;
}

/** `printers` is undefined until the printers are read. */
export const printerSummaryOf = (
  server: Pick<NetworkServer, 'key' | 'reported' | 'counts' | 'state'>,
  printers: PrintersByServer | undefined,
): PrinterSummary => {
  const lost = server.state === 'lost';
  const states =
    printers === undefined ? undefined : (printers.get(server.key) ?? NOTHING);
  const read = states?.read ?? 0;
  // The link lists the printers of this server only while it works.
  const silent =
    !server.reported ||
    (states === undefined &&
      server.key === SELF &&
      server.counts.printers === 0);
  if (silent && read === 0) {
    return { total: undefined, states: undefined, lost, unread: 0 };
  }
  const total = Math.max(server.counts.printers, read);

  return { total, states, lost, unread: total - read };
};
