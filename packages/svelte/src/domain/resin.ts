// What a resin printer reports about its resin, read out of the state tree.
//
// The Formlabs driver (`drivers/formlabs/tree.go`) writes these under
// `/formlabs/`, because the shared paths describe filament and nozzles and
// have no word for a tank or a cartridge. A printer that writes none of them
// has no resin to show, and `resinOf` answers `undefined` for it.
import type { Device } from './command';
import { numberAt, textAt } from './state-paths';

export const RESIN_ROOT = '/formlabs/';
export const RESIN_STATUS_PATH = '/formlabs/status';
export const RESIN_TANK_MATERIAL_PATH = '/formlabs/tank/material';
export const RESIN_TANK_LAYERS_PATH = '/formlabs/tank/layers_printed';
export const RESIN_CARTRIDGES_ROOT = '/formlabs/cartridges/';
export const RESIN_PRINT_MATERIAL_PATH = '/formlabs/print/material_name';
export const RESIN_PRINT_LAYER_PATH = '/formlabs/print/layer';
export const RESIN_PRINT_LAYER_COUNT_PATH = '/formlabs/print/layer_count';
export const RESIN_TEMPERATURE_PATH = '/formlabs/temperature';
export const RESIN_TANK_NAME_PATH = '/formlabs/tank/name';
export const RESIN_TANK_PRINT_TIME_PATH = '/formlabs/tank/print_time_s';
export const RESIN_PREVIOUS_NAME_PATH = '/formlabs/previous/name';
export const RESIN_PREVIOUS_OUTCOME_PATH = '/formlabs/previous/outcome';
export const RESIN_PREVIOUS_FINISHED_PATH = '/formlabs/previous/finished_at';
export const RESIN_PREVIOUS_VOLUME_PATH = '/formlabs/previous/volume_ml';
export const RESIN_PREVIOUS_LAYERS_PATH = '/formlabs/previous/layer_count';
export const RESIN_PRINT_VOLUME_PATH = '/formlabs/print/volume_ml';
export const RESIN_EVENTS_PATH = '/formlabs/events';

/** One resin cartridge, by the id the printer reads off it. */
export interface ResinCartridge {
  readonly id: string;
  readonly material?: string | undefined;
  /** What the cartridge held when full, in millilitres. */
  readonly volumeMl?: number | undefined;
  /** What is left, in millilitres, as the printer last reported. */
  readonly remainingMl?: number | undefined;
  /** The slot the cartridge sits in, in the printer's own word. */
  readonly slot?: string | undefined;
  /** The resin's name, such as Grey V5. */
  readonly name?: string | undefined;
  readonly empty?: boolean | undefined;
}

/** The print before the one on the printer, as the Formlabs Dashboard has it. */
export interface ResinPreviousPrint {
  readonly name: string;
  /** finished, cancelled or unknown. */
  readonly outcome?: string | undefined;
  /** When it ended, as the Dashboard wrote it. */
  readonly finishedAt?: string | undefined;
  /** The resin it used, in millilitres. */
  readonly volumeMl?: number | undefined;
  readonly layerCount?: number | undefined;
}

/** One event the Formlabs Dashboard recorded for the printer. */
export interface ResinEvent {
  readonly at?: string | undefined;
  readonly label?: string | undefined;
  readonly message?: string | undefined;
}

/** The resin side of a printer: its own status word, tank and cartridges. */
export interface Resin {
  /** The printer's own status text, shown as the printer wrote it. */
  readonly status?: string | undefined;
  readonly tankMaterial?: string | undefined;
  readonly tankLayers?: number | undefined;
  readonly cartridges: readonly ResinCartridge[];
  /** The resin the current print uses, by its name. */
  readonly printMaterial?: string | undefined;
  readonly layer?: number | undefined;
  readonly layerCount?: number | undefined;
  /** The resin the current print uses, in millilitres, as PreForm planned it. */
  readonly printVolumeMl?: number | undefined;
  /** The printer's temperature in degrees Celsius. */
  readonly temperature?: number | undefined;
  readonly tankName?: string | undefined;
  /** How long the tank has printed, in seconds. */
  readonly tankPrintSeconds?: number | undefined;
  readonly previous?: ResinPreviousPrint | undefined;
  /** The newest events first, or `undefined` when there are none. */
  readonly events?: readonly ResinEvent[] | undefined;
}

/** The cartridges in the tree, ordered by id so the list does not move. */
const cartridgesOf = (device: Device): ResinCartridge[] => {
  const ids = new Set<string>();

  for (const path of Object.keys(device.state)) {
    if (!path.startsWith(RESIN_CARTRIDGES_ROOT)) continue;

    const id = path.slice(RESIN_CARTRIDGES_ROOT.length).split('/')[0];
    if (id) ids.add(id);
  }

  return [...ids].sort().map((id) => {
    const at = `${RESIN_CARTRIDGES_ROOT}${id}/`;

    return {
      id,
      material: textAt(device, `${at}material`),
      volumeMl: numberAt(device, `${at}volume_ml`),
      remainingMl: numberAt(device, `${at}remaining_ml`),
      slot: textAt(device, `${at}slot`),
      name: textAt(device, `${at}name`),
      empty:
        typeof device.state[`${at}empty`] === 'boolean'
          ? (device.state[`${at}empty`] as boolean)
          : undefined,
    };
  });
};

/** The previous print, or `undefined` when the tree names none. */
const previousOf = (device: Device): ResinPreviousPrint | undefined => {
  const name = textAt(device, RESIN_PREVIOUS_NAME_PATH);
  if (name === undefined) return undefined;

  return {
    name,
    outcome: textAt(device, RESIN_PREVIOUS_OUTCOME_PATH),
    finishedAt: textAt(device, RESIN_PREVIOUS_FINISHED_PATH),
    volumeMl: numberAt(device, RESIN_PREVIOUS_VOLUME_PATH),
    layerCount: numberAt(device, RESIN_PREVIOUS_LAYERS_PATH),
  };
};

const textOf = (value: unknown): string | undefined =>
  typeof value === 'string' && value !== '' ? value : undefined;

/**
 * The events in the tree. The driver writes them as one list, and an entry
 * that is not an object is skipped rather than trusted.
 */
const eventsOf = (device: Device): ResinEvent[] | undefined => {
  const value = device.state[RESIN_EVENTS_PATH];
  if (!Array.isArray(value)) return undefined;

  const events = value
    .filter(
      (entry): entry is Record<string, unknown> =>
        typeof entry === 'object' && entry !== null,
    )
    .map((entry) => ({
      at: textOf(entry.at),
      label: textOf(entry.label),
      message: textOf(entry.message),
    }))
    .filter(
      (event) => event.label !== undefined || event.message !== undefined,
    );

  return events.length > 0 ? events : undefined;
};

/**
 * The resin a printer reports, or `undefined` for a printer that reports
 * none, which is every filament printer.
 */
export const resinOf = (device: Device | undefined): Resin | undefined => {
  if (!device?.state) return undefined;

  const reports = Object.keys(device.state).some((path) =>
    path.startsWith(RESIN_ROOT),
  );
  if (!reports) return undefined;

  return {
    status: textAt(device, RESIN_STATUS_PATH),
    tankMaterial: textAt(device, RESIN_TANK_MATERIAL_PATH),
    tankLayers: numberAt(device, RESIN_TANK_LAYERS_PATH),
    cartridges: cartridgesOf(device),
    printMaterial: textAt(device, RESIN_PRINT_MATERIAL_PATH),
    layer: numberAt(device, RESIN_PRINT_LAYER_PATH),
    layerCount: numberAt(device, RESIN_PRINT_LAYER_COUNT_PATH),
    printVolumeMl: numberAt(device, RESIN_PRINT_VOLUME_PATH),
    temperature: numberAt(device, RESIN_TEMPERATURE_PATH),
    tankName: textAt(device, RESIN_TANK_NAME_PATH),
    tankPrintSeconds: numberAt(device, RESIN_TANK_PRINT_TIME_PATH),
    previous: previousOf(device),
    events: eventsOf(device),
  };
};

/** How full a cartridge is, from 0 to 1, or `undefined` when unknown. */
export const cartridgeFill = (
  cartridge: ResinCartridge,
): number | undefined => {
  const { volumeMl, remainingMl } = cartridge;
  if (volumeMl === undefined || remainingMl === undefined || volumeMl <= 0) {
    return undefined;
  }

  return Math.min(1, Math.max(0, remainingMl / volumeMl));
};
