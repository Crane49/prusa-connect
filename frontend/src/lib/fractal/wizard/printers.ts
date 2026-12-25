import { type Device, sourcePathOf } from '@prusa/connect-ui/domain';

/** How many printers one request may name, which is what the API takes. */
export const MAX_PRINTERS = 1000;

/**
 * The printers a person may let the server above control: the ones connected to
 * this server that they administer. The server refuses every other.
 */
export const ownPrintersOf = (devices: readonly Device[]): readonly Device[] =>
  devices
    .filter(
      (device) =>
        sourcePathOf(device) === undefined &&
        device.kind === 'printer' &&
        device.actions?.includes('administer') === true,
    )
    .sort((a, b) => a.name.localeCompare(b.name));
