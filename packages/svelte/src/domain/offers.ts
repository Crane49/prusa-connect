// What a printer offers, read from the verbs on its record, for a page that
// leaves out what a printer cannot do: a tool row, an upload area or a
// Controls tab on a printer this server can only watch.
//
// The one question asked is whether the printer offers nothing but reading
// its status. A finer one, such as "no start_print, so no uploads", is wrong
// for real printers: a file is also dropped to flash firmware, and a printer
// lists the verbs its firmware has. A list that is `null` or empty is also
// what a printer that is offline or still connecting has, so it answers as a
// printer that may do everything, and the page draws what it always drew.
import type { Device } from './command';

/** The status read, which every driver has and which controls nothing. */
const STATUS_READ_VERB = 'core.command.send_state_info';

type Verbs = Pick<Device, 'capabilities'> | undefined;

/** Whether the printer lists verbs, and the status read is all of them. */
export const onlyReadsStatus = (device: Verbs): boolean => {
  const listed = device?.capabilities;
  if (listed == null || listed.length === 0) return false;

  return listed.every((verb) => verb === STATUS_READ_VERB);
};

/** Whether the printer may take a command beyond reading its status. */
export const mayControl = (device: Verbs): boolean => !onlyReadsStatus(device);

/** Whether the printer may take a file, to print it or to flash it. */
export const mayTakeFiles = (device: Verbs): boolean =>
  !onlyReadsStatus(device);

/** Whether the printer may have a head that takes filament. */
export const mayTakeFilament = (device: Verbs): boolean =>
  !onlyReadsStatus(device);
