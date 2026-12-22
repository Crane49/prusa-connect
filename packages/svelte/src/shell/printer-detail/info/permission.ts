import {
  controlRefusedByOf,
  type Device,
  holdingServerOf,
  isMadeUpNameOf,
  sourcePathOf,
} from '../../../domain';
import { t } from '../../../i18n';

/** The action the server asks for before it renames, tags or retires. */
const ADMINISTER = 'administer';

/**
 * Whether the record says this caller may administer the printer. The server
 * always sends the list, so a record without one allows nothing.
 */
export const mayAdminister = (device: Device): boolean =>
  device.actions?.includes(ADMINISTER) === true;

/**
 * Whether this caller may remove the printer. A printer that runs this server
 * is refused, because it would come back at once under a new id
 * (ADR-20261103-szc). So is a printer of a server below while its session
 * here is open: it belongs to that server and is removed there. Once the
 * session has ended it may be removed here, for a printer that server removed
 * without this one hearing of it (ADR-20261219-5m2 rule 16).
 */
export const mayRemove = (device: Device): boolean =>
  mayAdminister(device) &&
  device.resident !== true &&
  (sourcePathOf(device) === undefined || device.departed !== undefined);

/**
 * Why a rename of a printer of a server below cannot go down to it, or
 * `undefined` when it can. The server that holds the printer refuses control
 * from above, or sends no name of its own for the rename to replace
 * (ADR-20261219-3jt rule 10, ADR-20261219-5m2 rule 19).
 */
export const renameRefusalOf = (device: Device): string | undefined => {
  const refusedBy = controlRefusedByOf(device);
  if (refusedBy !== undefined) {
    return t('command.refused.remoteControl', { server: refusedBy });
  }
  if (isMadeUpNameOf(device)) {
    return t('printerDetailInfo.name.notSent', {
      server: holdingServerOf(device) ?? '',
    });
  }

  return undefined;
};

/** The action the server asks for before it sends the printer a command. */
const OPERATE = 'operate';

/** Whether the record says this caller may command the printer. */
export const mayOperate = (device: Device): boolean =>
  device.actions?.includes(OPERATE) === true;
