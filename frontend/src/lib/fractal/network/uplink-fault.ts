// What a person can do about a connection to the server above that does not
// work. The core sorts the refusals of the protocol (ADR-20261222-34r rule 6).
import { type LinkInstance, uplinkStateOf } from '@prusa/connect-ui/data';

export type UplinkFault =
  | 'joining'
  | 'lost'
  | 'waiting'
  | 'removed'
  | 'credential'
  | 'collision'
  | 'unavailable'
  | 'unreachable'
  | 'denied';

/** Undefined while the connection works, and on a server that joins none. */
export const linkFaultOf = (
  link: Pick<LinkInstance, 'uplink' | 'procedure'> | undefined,
): UplinkFault | undefined => {
  const state = uplinkStateOf(link);
  if (state === undefined || state === 'connected') return undefined;
  if (state !== 'lost') return state;
  if (link?.uplink?.state === 'joining') {
    return link.procedure?.step === 'unreachable' ? 'unreachable' : 'joining';
  }
  if (link?.uplink?.state !== 'denied') return 'lost';
  const refusal = link.procedure?.refusal ?? 'other';

  return refusal === 'other' ? 'denied' : refusal;
};

/** Whether another name for this server is what helps. */
export const wantsOtherName = (fault: UplinkFault | undefined): boolean =>
  fault === 'removed' || fault === 'collision';
