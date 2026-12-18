// What a person sent to one printer and what it answered.
import type { ErrorCode } from '@prusa/connect';

import { type DataFault, faultOf, NETWORK_FAULT, UNKNOWN_FAULT } from './fault';
import {
  type CommandLogClient,
  type CommandRecord,
  readCommand,
} from './services/command-log';
import {
  type CommandArgs,
  type CommandClient,
  type CommandResult,
  sendCommand,
} from './services/device';
import {
  type GcodeClient,
  gcodeLines,
  type GcodeStep,
  readGcodePresets,
  runGcodePreset,
  sendGcode,
} from './services/gcode';
import type { GcodePreset } from './services/gcode';
import { systemTimers, type Timers } from './timers';

/** What the command log needs of the SDK, and no more. */
export type DeviceCommandsClient = CommandClient &
  GcodeClient &
  Pick<CommandLogClient, 'getCommand'>;

/** One line of the log: what was sent, and what came back. */
export interface CommandEntry {
  /** A number this store gives each entry, so a list keys on it. */
  readonly id: number;
  /** `command` for a capability verb, `gcode` for one line of G-code. */
  readonly kind: 'command' | 'gcode';
  /** The verb, or the G-code line. */
  readonly sent: string;
  readonly ok: boolean;
  /** What the printer said back, when it said anything. */
  readonly answer: string | undefined;
  /** The core's code for a refusal, or the step's status for a G-code line. */
  readonly code: string | undefined;
  /** Why it was refused, in the words of the printer or the server. */
  readonly reason: string | undefined;
  /** The arguments the printer ran the command without. */
  readonly ignored: readonly string[];
  /** The arguments the printer replaced, and the value it used instead. */
  readonly substituted?: Readonly<Record<string, string>>;
  /**
   * How the command ended, in the words the command record uses: `succeeded`,
   * `refused`, `timed_out` and the rest. Absent when nothing said.
   */
  readonly status?: string | undefined;
  /** Nobody saw how the command ended, so the printer may have run it. */
  readonly unknown?: boolean;
  /** How long the command took, in milliseconds, when that is known. */
  readonly elapsedMs?: number | undefined;
  /** The sender reports the outcome itself, so no announcer repeats it. */
  readonly quiet?: boolean;
  /** When it was sent, in milliseconds since the epoch. */
  readonly at: number;
}

/**
 * What became of one verb. The printer accepted it or refused it, or it was
 * never sent because another command was already on its way. A refusal
 * carries its fault, whether the printer or the server gave it.
 */
export interface SendOutcome {
  readonly kind: 'accepted' | 'refused' | 'unsent';
  readonly fault?: DataFault | undefined;
  /**
   * Set on a refusal nobody saw the end of: no answer arrived, or the server
   * opened the command and the record it keeps could not be read to the end.
   * The printer may have run the command, and may still run it.
   */
  readonly unknown?: boolean | undefined;
}

/** These options change how one verb is sent. */
export interface SendOptions {
  /** The caller reports the outcome itself, so the entry is marked quiet. */
  readonly quiet?: boolean;
}

/** How the store is built beyond its client. */
export interface DeviceCommandsOptions {
  /** How many entries the log keeps. The oldest are dropped past it. */
  readonly limit?: number;
  /** The clock the store waits on between reads of an open command. */
  readonly timers?: Timers;
  /** The page whose visibility pauses the reads. The document by default. */
  readonly page?: ShownPage | undefined;
}

/** A page that says whether it is shown, as the document does. */
export interface ShownPage extends EventTarget {
  readonly visibilityState: DocumentVisibilityState;
}

const DEFAULT_LIMIT = 100;

/**
 * The core writes a command record at most two seconds after the command ends,
 * so ten seconds of reads every half second reach it with room to spare.
 */
const POLL_MS = 500;
const POLL_FOR_MS = 10_000;

/**
 * A command the printer took and still runs, such as a filament load that
 * waits for a person at the printer. The core waits for as long as the printer
 * works on it, up to twelve hours (`filamentCeiling` in the Buddy driver), so
 * the record is read for a minute longer than that. Most loads end within
 * minutes, so it is read every two seconds for ten minutes and every ten
 * seconds after that.
 */
const LONG_POLL_MS = 2_000;
const LONG_POLL_FOR_MS = (12 * 60 + 1) * 60_000;
const SLOW_POLL_AFTER_MS = 10 * 60_000;
const SLOW_POLL_MS = 10_000;

/** How long an accepted verb stays pending when the state never changes. */
const HOLD_MS = 10_000;

/** What the core answers for a command record it has not written yet. */
const NOT_FOUND = 404;

/** What the core answers for a command record when no history serves one. */
const NO_HISTORY = 'core.resource/HISTORY_NOT_CONFIGURED' satisfies ErrorCode;

/** What a gateway or a restarting server answers, which the next read may not get. */
const BAD_GATEWAY = 502;
const GATEWAY_TIMEOUT = 504;

/**
 * Whether a failed read of a command record is worth another read: the record
 * is not written yet, no answer arrived, or the server was away for a moment.
 */
const readAgain = (fault: DataFault): boolean =>
  fault.status === NOT_FOUND ||
  fault.code === NETWORK_FAULT ||
  (fault.status !== undefined &&
    fault.status >= BAD_GATEWAY &&
    fault.status <= GATEWAY_TIMEOUT);

/** The printer got the command and gave no answer, so it may have run it. */
const UNANSWERED = 'core.printer/COMMAND_UNANSWERED' satisfies ErrorCode;

const textOf = (value: unknown): string | undefined =>
  typeof value === 'string' && value !== '' ? value : undefined;

type Outcome = Omit<CommandEntry, 'id' | 'at' | 'kind' | 'sent' | 'quiet'>;

/** The entry for a command whose send answered how it ended. */
const answered = (result: CommandResult, elapsedMs: number): Outcome => ({
  ok: result.ok,
  answer: textOf(result.answer),
  code: textOf(result.fault_code),
  reason: textOf(result.machine_reason),
  ignored: result.ignored ?? [],
  substituted: result.substituted ?? {},
  status: result.ok ? 'succeeded' : 'refused',
  elapsedMs,
});

/**
 * The entry for a command read back from its record. A record still open
 * when the reading stopped says as much as one whose outcome is unknown.
 */
const recorded = (record: CommandRecord): Outcome => ({
  ok: record.outcome_unknown !== true && record.ok,
  answer: undefined,
  code: textOf(record.fault_code),
  reason: textOf(record.machine_reason),
  ignored: [],
  status: record.status,
  unknown: record.outcome_unknown === true || record.status === undefined,
  elapsedMs: record.status === undefined ? undefined : record.elapsed_ms,
});

/** The mark an outcome carries when its entry says nobody saw the end. */
const unseen = (entry: Outcome): { unknown?: true } =>
  entry.unknown === true ? { unknown: true } : {};

/**
 * A shared store, so a class (svelte-5.md). The client comes in through the
 * constructor, which lets a test pass a fake.
 *
 * The log is bounded. A console left open for an hour would otherwise keep
 * every line a person sent, and the page draws the newest few.
 */
export class DeviceCommands {
  readonly #client: DeviceCommandsClient;
  readonly #deviceId: string;
  readonly #limit: number;
  readonly #timers: Timers;
  readonly #page: ShownPage | undefined;
  /** Stops every read of an open command when the page leaves the printer. */
  #leaving = new AbortController();

  #log = $state.raw<readonly CommandEntry[]>([]);
  #presets = $state.raw<readonly GcodePreset[]>([]);
  #sending = $state(false);
  #pending = $state<string | undefined>(undefined);
  /** The command the printer took and still runs, while its record is read. */
  #running = $state.raw<
    { readonly verb: string; readonly id: string } | undefined
  >(undefined);
  #state: string | undefined;
  #held:
    { readonly from: string | undefined; readonly timer: number } | undefined;
  #error = $state<DataFault | undefined>(undefined);
  #next = 1;

  constructor(
    client: DeviceCommandsClient,
    deviceId: string,
    options: DeviceCommandsOptions = {},
  ) {
    this.#client = client;
    this.#deviceId = deviceId;
    this.#limit = options.limit ?? DEFAULT_LIMIT;
    this.#timers = options.timers ?? systemTimers;
    this.#page =
      options.page ?? (typeof document === 'undefined' ? undefined : document);
  }

  /** The printer this store is about. Read-only by design. */
  get deviceId(): string {
    return this.#deviceId;
  }

  /** The log, oldest first. Read-only by design (svelte-5.md). */
  get log(): readonly CommandEntry[] {
    return this.#log;
  }

  /** The stored presets a person runs by name. */
  get presets(): readonly GcodePreset[] {
    return this.#presets;
  }

  get sending(): boolean {
    return this.#sending;
  }

  /**
   * The verb under way, for a button to show a spinner on itself. It is set
   * while the send runs and, once the printer accepted the verb, until its
   * state changes (`observe`) or `HOLD_MS` passes, whichever comes first. A
   * verb the printer still runs is under way until its record settles,
   * whenever no other verb is.
   */
  get pending(): string | undefined {
    return this.#pending ?? this.#running?.verb;
  }

  /**
   * Tells the store the state the printer reports now. A verb the printer
   * accepted stops being pending once the state differs from the one it was
   * accepted in.
   */
  observe(state: string | undefined): void {
    if (this.#held !== undefined && state !== this.#held.from) this.#release();
    this.#state = state;
  }

  get error(): DataFault | undefined {
    return this.#error;
  }

  /** How many entries the log keeps. */
  get limit(): number {
    return this.#limit;
  }

  /** The last entry, which is the answer a console shows under the field. */
  readonly last: CommandEntry | undefined = $derived(
    this.#log[this.#log.length - 1],
  );

  /** What the printer said back to the last thing sent. */
  readonly answer: string | undefined = $derived(this.last?.answer);

  /** How many entries were refused. */
  readonly refused: number = $derived(
    this.#log.filter((entry) => !entry.ok).length,
  );

  /** Reads the stored presets. */
  async loadPresets(): Promise<void> {
    try {
      const page = await readGcodePresets(this.#client);
      this.#presets = page.items ?? [];
      this.#error = undefined;
    } catch (thrown) {
      this.#presets = [];
      this.#error = faultOf(thrown);
    }
  }

  /**
   * Sends one capability verb and writes how it ended into the log. A verb sent
   * while another is on its way is not sent, and answers unsent.
   *
   * The answer to the send is the outcome, except in three cases where the
   * command is still open on the server: the answer says another request
   * under the same key is running, the answer says the printer took the
   * command and still runs it, or the send failed with the id of the command
   * it started. Then the command record is read until it settles, and the
   * answer here waits for that.
   *
   * The store stays sending while it reads, because the command may still
   * run. A command the printer took and still runs is the exception. Such a
   * command, a filament load for one, may take hours, so the store stops
   * sending once the printer took it and other verbs go out meanwhile.
   */
  async send(
    verb: string,
    args?: CommandArgs,
    options: SendOptions = {},
  ): Promise<SendOutcome> {
    if (this.#sending) return { kind: 'unsent' };

    const quiet = options.quiet === true;
    this.#release();
    this.#sending = true;
    this.#pending = verb;
    this.#error = undefined;
    const started = performance.now();
    // The page that sends is the one that stops the reading, also when it
    // leaves before the send is answered.
    const { signal } = this.#leaving;
    // The command the printer still runs, once this send has let go for it.
    let running: string | undefined;
    try {
      const result = await sendCommand(
        this.#client,
        this.#deviceId,
        verb,
        args,
      );
      const id = textOf(result.command_id);
      if (result.pending === true && id !== undefined) {
        running = id;
        this.#running = { verb, id };
        this.#sending = false;
        this.#pending = undefined;
      }
      const open = result.duplicate === true ? id : running;
      const record =
        open === undefined
          ? undefined
          : await this.#settle(
              open,
              signal,
              running === undefined ? POLL_MS : LONG_POLL_MS,
              running === undefined ? POLL_FOR_MS : LONG_POLL_FOR_MS,
            );
      const entry: Outcome =
        record === undefined || record === NO_HISTORY
          ? {
              ...answered(result, performance.now() - started),
              // Another request runs the command, and nothing read says how
              // it ended.
              ...(result.duplicate === true ? { unknown: true } : {}),
              // The send answered that the printer still runs the command,
              // and nothing read says how it ended. A server that keeps no
              // record leaves that answer to decide.
              ...(running === undefined
                ? {}
                : {
                    ok: false,
                    status: undefined,
                    elapsedMs: undefined,
                    unknown: true,
                  }),
            }
          : recorded(record);
      this.#append({ kind: 'command', sent: verb, quiet, ...entry });
      // A record settles when the printer finished, so nothing is held on.
      if (entry.ok && running === undefined) this.#hold();

      return entry.ok
        ? { kind: 'accepted' }
        : {
            kind: 'refused',
            ...unseen(entry),
            fault: {
              code: entry.code ?? UNKNOWN_FAULT,
              traceId: undefined,
              status: undefined,
              params: {},
              message: entry.reason,
            },
          };
    } catch (thrown) {
      const fault = faultOf(thrown);
      this.#error = fault;
      const opened = textOf(fault.params.command_id);
      const record =
        opened === undefined ? undefined : await this.#settle(opened, signal);
      const entry: Outcome =
        record === undefined || record === NO_HISTORY
          ? {
              ok: false,
              answer: undefined,
              code: fault.code,
              reason: fault.message,
              ignored: [],
              // The printer may have run a command nobody answered, and one
              // whose record a history holds and nobody could read. With no
              // history the fault decides, and of the faults that name a
              // command only UNANSWERED leaves the printer free to run it.
              unknown:
                (opened !== undefined && record !== NO_HISTORY) ||
                fault.code === NETWORK_FAULT ||
                fault.code === UNANSWERED,
            }
          : recorded(record);
      this.#append({ kind: 'command', sent: verb, quiet, ...entry });

      return { kind: 'refused', ...unseen(entry), fault };
    } finally {
      if (running === undefined) {
        this.#sending = false;
        if (this.#held === undefined) this.#pending = undefined;
      } else if (this.#running?.id === running) {
        this.#running = undefined;
      }
    }
  }

  #hold(): void {
    this.#held = {
      from: this.#state,
      timer: this.#timers.set(() => {
        this.#release();
      }, HOLD_MS),
    };
  }

  #release(): void {
    if (this.#held !== undefined) this.#timers.clear(this.#held.timer);
    this.#held = undefined;
    if (!this.#sending) this.#pending = undefined;
  }

  /** Stops reading every open command, for a page moving to another printer. */
  abort(): void {
    this.#leaving.abort();
    this.#leaving = new AbortController();
    this.#release();
  }

  /**
   * Reads one command every `every` milliseconds until its record says how it
   * ended, or until `forMs` runs out or `signal` stops it. After
   * `SLOW_POLL_AFTER_MS` it reads every `SLOW_POLL_MS`. A read that failed in
   * a way `readAgain` names is read again. Any other refusal ends the reading.
   * Answers the last record read, or `NO_HISTORY` when none was read and no
   * history serves one.
   */
  async #settle(
    commandId: string,
    signal: AbortSignal,
    every = POLL_MS,
    forMs = POLL_FOR_MS,
  ): Promise<CommandRecord | typeof NO_HISTORY | undefined> {
    let last: CommandRecord | undefined;
    for (let waited = 0; ;) {
      try {
        last = await readCommand(this.#client, commandId, signal);
        if (last.status !== undefined || last.outcome_unknown === true) {
          return last;
        }
      } catch (thrown) {
        const fault = faultOf(thrown);
        if (signal.aborted) return last;
        if (fault.code === NO_HISTORY) return last ?? NO_HISTORY;
        if (!readAgain(fault)) return last;
      }
      const next = waited < SLOW_POLL_AFTER_MS ? every : SLOW_POLL_MS;
      if (waited >= forMs || !(await this.#wait(signal, next))) return last;
      waited += next;
    }
  }

  /**
   * Waits `ms`, and on while the page is hidden: a filament command may run
   * for hours in a tab nobody looks at. A page shown again reads at once.
   * Answers false when the wait was stopped.
   */
  #wait(signal: AbortSignal, ms: number): Promise<boolean> {
    return new Promise((resolve) => {
      if (signal.aborted) {
        resolve(false);

        return;
      }
      const page = this.#page;
      const end = (go: boolean): void => {
        signal.removeEventListener('abort', stop);
        page?.removeEventListener('visibilitychange', shown);
        resolve(go);
      };
      const stop = (): void => {
        this.#timers.clear(handle);
        end(false);
      };
      const shown = (): void => {
        if (page?.visibilityState !== 'visible') return;
        this.#timers.clear(handle);
        end(true);
      };
      const handle = this.#timers.set(() => {
        if (page?.visibilityState !== 'hidden') end(true);
      }, ms);
      signal.addEventListener('abort', stop, { once: true });
      page?.addEventListener('visibilitychange', shown);
    });
  }

  /**
   * Sends one or more G-code lines. Each line becomes one entry, so a person
   * reads which line stopped the run.
   */
  async sendGcode(text: string, force = false): Promise<void> {
    const lines = gcodeLines(text);
    if (lines.length === 0 || this.#sending) return;

    this.#sending = true;
    this.#error = undefined;
    try {
      const outcome = await sendGcode(
        this.#client,
        this.#deviceId,
        lines,
        force,
      );
      this.#appendSteps(outcome.steps ?? []);
    } catch (thrown) {
      const fault = faultOf(thrown);
      this.#error = fault;
      for (const line of lines) {
        this.#append({
          kind: 'gcode',
          sent: line,
          ok: false,
          answer: undefined,
          code: fault.code,
          reason: fault.message,
          ignored: [],
        });
      }
    } finally {
      this.#sending = false;
    }
  }

  /** Runs one stored preset and writes its steps into the log. */
  async runPreset(name: string): Promise<void> {
    if (this.#sending) return;

    this.#sending = true;
    this.#error = undefined;
    try {
      const outcome = await runGcodePreset(this.#client, this.#deviceId, name);
      this.#appendSteps(outcome.steps ?? []);
    } catch (thrown) {
      this.#error = faultOf(thrown);
    } finally {
      this.#sending = false;
    }
  }

  /** Empties the log. */
  clear(): void {
    this.#log = [];
  }

  #appendSteps(steps: readonly GcodeStep[]): void {
    for (const step of steps) {
      this.#append({
        kind: 'gcode',
        sent: step.gcode,
        ok: step.status === 'accepted',
        answer: textOf(step.answer),
        code: textOf(step.code) ?? step.status,
        reason: textOf(step.machine_reason) ?? textOf(step.detail),
        ignored: [],
      });
    }
  }

  #append(entry: Omit<CommandEntry, 'id' | 'at'>): void {
    const written: CommandEntry = {
      quiet: false,
      ...entry,
      id: this.#next,
      at: Date.now(),
    };
    this.#next += 1;
    const next = [...this.#log, written];
    this.#log = next.length > this.#limit ? next.slice(-this.#limit) : next;
  }
}

/** One store per printer, built where the application builds its `PrusaConnect`. */
export const createDeviceCommands = (
  client: DeviceCommandsClient,
  deviceId: string,
  options?: DeviceCommandsOptions,
): DeviceCommands => new DeviceCommands(client, deviceId, options);
