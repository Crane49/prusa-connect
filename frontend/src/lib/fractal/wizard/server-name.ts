// The names a server may have in a network, as the operation to join takes
// them. The client of the API carries the rule as a description alone.
const NAME = /^[A-Za-z0-9_][A-Za-z0-9_-]*$/;
const MAX_LENGTH = 64;
// The filter of the printers uses it for the printers of a server itself.
const RESERVED = 'local';

export type NameFault = 'characters' | 'length' | 'reserved';

/** Why a server cannot have this name. */
export const nameFaultOf = (name: string): NameFault | undefined => {
  if (!NAME.test(name)) return 'characters';
  if (name.length > MAX_LENGTH) return 'length';

  return name.toLowerCase() === RESERVED ? 'reserved' : undefined;
};
