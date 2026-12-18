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

/** One resin cartridge, by the id the printer reads off it. */
export interface ResinCartridge {
  readonly id: string;
  readonly material?: string | undefined;
  /** What the cartridge held when full, in millilitres. */
  readonly volumeMl?: number | undefined;
  /** What is left, in millilitres, as the printer last reported. */
  readonly remainingMl?: number | undefined;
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
    };
  });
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
