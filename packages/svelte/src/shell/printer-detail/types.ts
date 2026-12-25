import type { Snippet } from 'svelte';
import type { ClassValue } from 'svelte/elements';

import type { SendOutcome } from '../../data';

import type {
  Device,
  JobObject,
  StateTransition,
  TelemetryPoint,
} from '../../domain';
import type { DetailTab } from '../../primitives';
import type { PrinterAdministration } from './info/types';

export type { TelemetryPoint };

/** The tabs of the printer's detail, in the order the strip draws them. */
export const PRINTER_DETAIL_TABS = [
  'status',
  'controls',
  'files',
  'cameras',
  'info',
  'history',
  'commands',
] as const;

export type PrinterDetailTabId = (typeof PRINTER_DETAIL_TABS)[number];

export const isPrinterDetailTab = (id: string): id is PrinterDetailTabId =>
  (PRINTER_DETAIL_TABS as readonly string[]).includes(id);

/** One reading, as the state tree spells it. */
export type TelemetryValue = number | string | boolean;

/**
 * The live readings, apart from the device record. `Fleet` keeps six paths
 * alive and the record is a snapshot, so the header's chips and the machine
 * tab read from here. `LiveTelemetry` satisfies it.
 */
export interface TelemetrySource {
  value(path: string): TelemetryValue | undefined;
  /** Every path seen so far. A source that cannot list them leaves it out. */
  readonly paths?: readonly string[] | undefined;
  /**
   * Whether the stream removed the reading at a path and sent none since, so
   * the record's older value is stale. A source that cannot say leaves it out.
   */
  removed?(path: string): boolean;
  points(path: string): readonly TelemetryPoint[];
  /**
   * The objects of the print the machine can cancel, null for a new print,
   * and undefined when no frame has said. A source that cannot read them
   * leaves it out.
   */
  readonly jobObjects?: readonly JobObject[] | null | undefined;
}

/**
 * What the screen may ask the printer to do, and why it may not. The screen
 * projects a verb through `projectCommand` and never decides on its own.
 */
export interface CommandPort {
  /** The moves the device kind declared. */
  transitions?: readonly StateTransition[] | undefined;
  /** Held by another operator or a running command. Outranks state. */
  locked?: boolean | undefined;
  sending?: boolean | undefined;
  /** The verb under way, which its button shows a spinner for. */
  pending?: string | undefined;
  /** The printer is reading its drive, and answers nothing else until it ends. */
  readingDrive?: boolean | undefined;
  onCommand: (
    verb: string,
    args?: Readonly<Record<string, string>>,
    // eslint-disable-next-line @typescript-eslint/no-invalid-void-type -- Local story ports can omit acknowledgements.
  ) => void | Promise<SendOutcome>;
}

/**
 * The filament a person picked to load, as an installed extension's picker
 * hands it over. It names a type and a colour and nothing of a stock: which
 * spool it came from stays with the extension.
 */
export interface FilamentPick {
  /** The filament type, such as PETG. Empty lets the printer ask for it. */
  type: string;
  /** The filament's colour as #RRGGBB, absent when it has none. */
  color?: string | undefined;
}

/** What the Filament menu hands the picker an extension draws in it. */
export interface FilamentPickerRequest {
  /**
   * The head or the MMU slot the filament goes to, by its id in the
   * printer's tool tree: 0 for the first head, 0.2 for a slot of its MMU.
   */
  toolId: string;
  /** What a pick starts: a load, or a change of the filament in the head. */
  action: 'load' | 'change';
  /**
   * Sends the load, or the change, with the filament picked, and answers
   * what became of it. A pick made for a printer or a head the menu no
   * longer shows is not sent, and answers unsent. A refusal marked
   * `unknown` is one nobody saw the end of, and the printer may still run
   * the load.
   */
  onpick: (filament: FilamentPick) => Promise<SendOutcome>;
  /**
   * Tells the menu that the picker writes the choice it will hand over, so
   * the menu holds its own buttons until the picker says it is done.
   */
  onbusy: (busy: boolean) => void;
  /** Shuts the menu. */
  onclose: () => void;
}

/**
 * The other printer, on an instance that holds exactly two. `side` is stable,
 * so the pair does not swap places when the reader switches.
 */
export interface PrinterPeer {
  device: Device;
  side: 'before' | 'after';
}

export interface PrinterSwitcherProps {
  /** Exactly two, in the fleet's own order. */
  printers: readonly Device[];
  chosenId: string;
  onChoose: (id: string) => void;
}

export interface PrinterFleetLinks {
  addHref: string;
  retiredHref: string;
}

/** The printers to list beside the open one, and where each row leads. */
export interface PrinterSideListSource {
  printers: readonly Device[];
  hrefOf: (id: string) => string;
}

export interface PrinterSideListProps extends PrinterSideListSource {
  /** The printer the page is about. */
  chosenId: string;
  class?: ClassValue | undefined;
}

export interface PrinterDetailScreenProps {
  /** The printer the path names. Known before the record is. */
  deviceId: string;
  /** The record, once it has arrived. Until then the header waits. */
  device?: Device | undefined;
  telemetry: TelemetrySource;
  commands: CommandPort;
  /** How many printers this instance holds. Two is the one shape with a peer. */
  printerCount: number;
  peer?: PrinterPeer | undefined;
  onSelectPeer?: (() => void) | undefined;
  /**
   * The printers a touch screen with room for it lists beside this one. Drawn
   * from three printers up: two have the switcher.
   */
  sideList?: PrinterSideListSource | undefined;
  /** A core tab id, or `<namespace>.<id>` of an open module tab. */
  tab: string;
  onTabChange: (tab: string) => void;
  /** One panel per tab. A tab with none draws the skeleton. */
  panels?: Partial<Record<PrinterDetailTabId, Snippet | undefined>> | undefined;
  /** The tabs the manifests declare for `device-tab`, after the core's own. */
  moduleTabs?: readonly DetailTab[] | undefined;
  /** The header's action menu, drawn only once a manifest declares an entry. */
  actions?: Snippet | undefined;
  /** The material positions supplied by an installed extension. */
  filamentPositions?: Snippet<[Snippet]> | undefined;
  /**
   * An installed extension's picker for the Filament menu, drawn in place
   * of the list of filament types, which it is handed as its fallback.
   */
  filamentPicker?: Snippet<[FilamentPickerRequest, Snippet]> | undefined;
  /** The printer's own question, drawn under the subject block. */
  prompt?: Snippet | undefined;
  /**
   * Drawn under the header and its telemetry, above the tabs: the
   * device-header slot's outlet (ADR-20261112-62y).
   */
  belowHeader?: Snippet | undefined;
  /** What the server refused with. Rendered by `describeFault`. */
  fault?: unknown;
  loading?: boolean | undefined;
  /** Renames the printer from the pencil beside its name. */
  administration?: PrinterAdministration | undefined;
  /** Where the trail goes back to, and where a missing printer sends the reader. */
  printersHref: string;
  /**
   * A home that is one printer's page has no printers list to go back to, so
   * the trail gives way to these two links.
   */
  fleetLinks?: PrinterFleetLinks | undefined;
}
