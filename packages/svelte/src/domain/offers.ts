// What a printer offers, read from the verbs on its record, for a page that
// leaves out what a printer cannot do: a tool row, an upload area or a
// Controls tab on a printer this server can only watch.
//
// The question asked is whether the printer offers nothing but reads: its
// status, and for a printer whose driver lists a read-only storage, what is
// on it. A finer one, such as "no start_print, so no uploads", is wrong for
// real printers: a file is also dropped to flash firmware, and a printer
// lists the verbs its firmware has. A list that is `null` or empty is also
// what a printer that is offline or still connecting has, so it answers as a
// printer that may do everything, and the page draws what it always drew.
import type { Device } from './command';

/** The status read, which every driver has and which controls nothing. */
const STATUS_READ_VERB = 'core.command.send_state_info';

/** The reads of a printer's storages and files, which change nothing. */
const FILE_READ_VERB = 'core.command.send_file_info';
const READ_VERBS: ReadonlySet<string> = new Set([
  STATUS_READ_VERB,
  'core.command.send_info',
  FILE_READ_VERB,
]);

type Verbs = Pick<Device, 'capabilities'> | undefined;

/** Whether the printer lists verbs, and every one of them is a read. */
export const onlyReads = (device: Verbs): boolean => {
  const listed = device?.capabilities;
  if (listed == null || listed.length === 0) return false;

  return listed.every((verb) => READ_VERBS.has(verb));
};

/** Whether the printer may take a command beyond reading. */
export const mayControl = (device: Verbs): boolean => !onlyReads(device);

/** Whether the printer may take a file, to print it or to flash it. */
export const mayTakeFiles = (device: Verbs): boolean => !onlyReads(device);

/**
 * Whether the printer has files to list: one that may take files, or one
 * that only reads and lists the file read, such as a Formlabs printer's
 * Dashboard storage.
 */
export const mayListFiles = (device: Verbs): boolean =>
  mayTakeFiles(device) ||
  (device?.capabilities?.includes(FILE_READ_VERB) ?? false);

/** Whether the printer may have a head that takes filament. */
export const mayTakeFilament = (device: Verbs): boolean => !onlyReads(device);
