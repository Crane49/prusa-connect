// What a printer offers, read from the verbs on its record, for a page that
// leaves out what a printer cannot do: a filament printer's tool row on a resin
// printer, or an upload area on one that never takes a file.
//
// Only a printer that lists verbs, and lists none of the ones asked about, is
// one that cannot. A list that is `null` or empty is also what a printer that
// is offline or still connecting has, and a page draws what it always drew for
// it: every question answers `true`.
import type { Device } from './command';

/** The status read, which every driver has and which controls nothing. */
const STATUS_READ_VERB = 'core.command.send_state_info';

/** What a printer does with a file: print it. */
const START_PRINT_VERB = 'core.command.start_print';

/** The verbs a printer that takes filament offers. */
const FILAMENT_VERBS: readonly string[] = [
  'core.command.load_filament',
  'core.command.unload_filament',
  'core.command.change_filament',
];

/** Whether the printer may offer any of `verbs`. */
export const mayOffer = (
  device: Pick<Device, 'capabilities'> | undefined,
  verbs: readonly string[],
): boolean => {
  const listed = device?.capabilities;
  if (listed == null || listed.length === 0) return true;

  return verbs.some((verb) => listed.includes(verb));
};

/** Whether the printer may offer anything beyond reading its status. */
export const mayControl = (
  device: Pick<Device, 'capabilities'> | undefined,
): boolean => {
  const listed = device?.capabilities;
  if (listed == null || listed.length === 0) return true;

  return listed.some((verb) => verb !== STATUS_READ_VERB);
};

/** Whether the printer may take a file, which it does to print it. */
export const mayTakeFiles = (
  device: Pick<Device, 'capabilities'> | undefined,
): boolean => mayOffer(device, [START_PRINT_VERB]);

/** Whether the printer may take filament. */
export const mayTakeFilament = (
  device: Pick<Device, 'capabilities'> | undefined,
): boolean => mayOffer(device, FILAMENT_VERBS);
