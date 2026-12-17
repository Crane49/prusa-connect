import { describe, expect, it, vi } from 'vitest';

import {
  createDeviceCommands,
  type DeviceCommandsClient,
} from './device-commands.svelte';
import type { CommandRecord } from './services/command-log';
import type { GcodeOutcome } from './services/gcode';
import { StubApiError } from './stubs';
import type { Timers } from './timers';

interface Calls {
  verbs: string[];
  keys: (string | undefined)[];
  reads: number;
  lines: string[][];
  presets: string[];
  listed: number;
}

const outcomeOf = (lines: readonly string[], refusedAt = -1): GcodeOutcome => ({
  completed: refusedAt < 0 ? lines.length : refusedAt,
  stopped: refusedAt >= 0,
  steps: lines.map((gcode, at) => {
    if (refusedAt >= 0 && at === refusedAt) {
      return {
        code: 'core.device/GCODE_REFUSED',
        gcode,
        status: 'refused' as const,
      };
    }
    if (refusedAt >= 0 && at > refusedAt) {
      return { gcode, status: 'not_attempted' as const };
    }

    return { answer: 'ok', gcode, status: 'accepted' as const };
  }),
});

const stubClient = (
  options: {
    readonly refusedAt?: number;
    readonly refuse?: Error;
    readonly commandOk?: boolean;
    readonly ignored?: readonly string[];
    readonly duplicate?: boolean;
    /** The printer took the command and still runs it. */
    readonly pending?: boolean;
    /** The one verb the printer takes and still runs, by name. */
    readonly running?: string;
    /** What each read of the command record answers, the last one repeated. */
    readonly records?: readonly (CommandRecord | Error)[];
    /** The same for one command, by its id. The nth send has the id c-n. */
    readonly recordsOf?: Readonly<
      Record<string, readonly (CommandRecord | Error)[]>
    >;
  } = {},
): { client: DeviceCommandsClient; calls: Calls } => {
  const calls: Calls = {
    verbs: [],
    keys: [],
    reads: 0,
    lines: [],
    presets: [],
    listed: 0,
  };
  const readsOf = new Map<string, number>();
  const client: DeviceCommandsClient = {
    sendDeviceCommand: (request) => {
      calls.keys.push(request.body.key);
      if (options.refuse) throw options.refuse;
      calls.verbs.push(request.body.verb);
      const id = `c-${String(calls.verbs.length)}`;
      if (options.pending === true || options.running === request.body.verb) {
        return Promise.resolve({ command_id: id, ok: true, pending: true });
      }
      if (options.duplicate === true) {
        return Promise.resolve({ command_id: id, duplicate: true, ok: false });
      }

      return Promise.resolve({
        answer: 'ok',
        command_id: id,
        ok: options.commandOk ?? true,
        ...(options.commandOk === false
          ? {
              fault_code: 'core.printer/COMMAND_REFUSED',
              machine_reason: 'Printer is busy',
            }
          : {}),
        ...(options.ignored === undefined
          ? {}
          : { ignored: [...options.ignored] }),
      });
    },
    sendPrinterGcode: (request) => {
      if (options.refuse) throw options.refuse;
      const lines = request.body.lines ?? [];
      calls.lines.push([...lines]);

      return Promise.resolve(outcomeOf(lines, options.refusedAt ?? -1));
    },
    listGcodePresets: () => {
      calls.listed += 1;

      return Promise.resolve({
        items: [{ name: 'home', steps: ['G28'], version: '1' }],
      });
    },
    getCommand: (request, signal) => {
      // The SDK sends nothing under a signal that was stopped, and rejects.
      if (signal?.aborted === true) {
        const stopped = new Error('stopped');
        stopped.name = 'NetworkError';

        return Promise.reject(stopped);
      }
      const id = request.path.command_id;
      const own = options.recordsOf?.[id];
      const answers = own ?? options.records ?? [];
      const read = own === undefined ? calls.reads : (readsOf.get(id) ?? 0);
      const answer = answers[Math.min(read, answers.length - 1)];
      calls.reads += 1;
      readsOf.set(id, read + 1);
      if (answer === undefined || answer instanceof Error) {
        return Promise.reject(
          answer ?? new StubApiError('core.resource/NOT_FOUND', 404),
        );
      }

      return Promise.resolve(answer);
    },
    runPrinterGcodePreset: (request) => {
      calls.presets.push(request.path.preset);

      return Promise.resolve(outcomeOf(['G28']));
    },
  };

  return { client, calls };
};

describe('DeviceCommands', () => {
  it('starts with an empty log', () => {
    const { client } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    expect(store.log).toEqual([]);
    expect(store.last).toBeUndefined();
    expect(store.answer).toBeUndefined();
    expect(store.deviceId).toBe('printer-1');
  });

  it('sends a verb and writes what the printer answered', async () => {
    const { client, calls } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    await store.send('core.command.pause');

    expect(calls.verbs).toEqual(['core.command.pause']);
    expect(store.log).toHaveLength(1);
    expect(store.last?.kind).toBe('command');
    expect(store.answer).toBe('ok');
    expect(store.refused).toBe(0);
  });

  // A caller that sends several verbs in a row waits on each, and learns
  // which ones the printer took.
  it('answers whether the printer took the verb', async () => {
    const took = createDeviceCommands(stubClient().client, 'printer-1');
    const refused = createDeviceCommands(
      stubClient({ commandOk: false }).client,
      'printer-1',
    );

    await expect(took.send('core.command.pause')).resolves.toEqual({
      kind: 'accepted',
    });
    // The printer's own words and the code come back with the refusal.
    await expect(refused.send('core.command.pause')).resolves.toEqual({
      kind: 'refused',
      fault: {
        code: 'core.printer/COMMAND_REFUSED',
        status: undefined,
        params: {},
        message: 'Printer is busy',
      },
    });
  });

  // A verb sent while another is on its way is not sent at all, and a caller
  // has to be able to tell that from a refusal.
  it('answers unsent for a verb sent while another is on its way', async () => {
    const { client, calls } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    const first = store.send('core.command.pause');
    await expect(store.send('core.command.resume')).resolves.toEqual({
      kind: 'unsent',
    });
    await expect(first).resolves.toEqual({ kind: 'accepted' });
    expect(calls.verbs).toEqual(['core.command.pause']);
  });

  // A caller that reports the outcome itself marks the entry, so the page's
  // own announcer does not say it a second time.
  it('marks an entry a caller asked to report itself', async () => {
    const { client } = stubClient({ commandOk: false });
    const store = createDeviceCommands(client, 'printer-1');

    await store.send(
      'core.command.delete_file',
      { path: 'usb/a.gcode' },
      {
        quiet: true,
      },
    );
    expect(store.last?.quiet).toBe(true);

    await store.send('core.command.pause');
    expect(store.last?.quiet).toBe(false);
  });

  it('keeps the fault code when a printer refused a verb', async () => {
    const { client } = stubClient({ commandOk: false });
    const store = createDeviceCommands(client, 'printer-1');

    await store.send('core.command.start_print');

    expect(store.last?.ok).toBe(false);
    expect(store.last?.code).toBe('core.printer/COMMAND_REFUSED');
    expect(store.last?.reason).toBe('Printer is busy');
    expect(store.refused).toBe(1);
  });

  // A driver whose wire form cannot carry an argument runs the command
  // without it and says which one it dropped.
  it('keeps the arguments the printer did not take', async () => {
    const { client } = stubClient({ ignored: ['filament'] });
    const store = createDeviceCommands(client, 'printer-1');

    await store.send('core.command.load_filament', { filament: 'PETG' });

    expect(store.last?.ok).toBe(true);
    expect(store.last?.ignored).toEqual(['filament']);
  });

  it('keeps no ignored argument when the printer took them all', async () => {
    const { client } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    await store.send('core.command.load_filament', { filament: 'PETG' });

    expect(store.last?.ignored).toEqual([]);
  });

  it('writes one entry per G-code line, with its status', async () => {
    const { client, calls } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    await store.sendGcode('G28\n; a comment\n\nM104 S200');

    expect(calls.lines).toEqual([['G28', 'M104 S200']]);
    expect(store.log.map((entry) => entry.sent)).toEqual(['G28', 'M104 S200']);
    expect(store.log.every((entry) => entry.kind === 'gcode')).toBe(true);
    expect(store.answer).toBe('ok');
  });

  it('says which line stopped the run', async () => {
    const { client } = stubClient({ refusedAt: 1 });
    const store = createDeviceCommands(client, 'printer-1');

    await store.sendGcode('G28\nM999\nM104 S200');

    expect(store.log.map((entry) => entry.code)).toEqual([
      'accepted',
      'core.device/GCODE_REFUSED',
      'not_attempted',
    ]);
    expect(store.refused).toBe(2);
  });

  it('sends nothing when there is nothing to send', async () => {
    const { client, calls } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    await store.sendGcode('  \n; only a comment\n');

    expect(calls.lines).toEqual([]);
    expect(store.log).toEqual([]);
  });

  it('reports a refusal by its code and never as a sentence', async () => {
    const { client } = stubClient({
      refuse: new StubApiError('core.auth/ACCESS_DENIED', 403),
    });
    const store = createDeviceCommands(client, 'printer-1');

    await store.sendGcode('G28');

    expect(store.error?.code).toBe('core.auth/ACCESS_DENIED');
    expect(store.error?.status).toBe(403);
    expect(store.last?.code).toBe('core.auth/ACCESS_DENIED');
  });

  it('keeps the log bounded, oldest first out', async () => {
    const { client } = stubClient();
    const store = createDeviceCommands(client, 'printer-1', { limit: 3 });

    await store.sendGcode('G1\nG2\nG3\nG4\nG5');

    expect(store.limit).toBe(3);
    expect(store.log.map((entry) => entry.sent)).toEqual(['G3', 'G4', 'G5']);
  });

  it('reads the presets and runs one', async () => {
    const { client, calls } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    await store.loadPresets();
    await store.runPreset('home');

    expect(calls.listed).toBe(1);
    expect(store.presets.map((row) => row.name)).toEqual(['home']);
    expect(calls.presets).toEqual(['home']);
    expect(store.log.map((entry) => entry.sent)).toEqual(['G28']);
  });

  it('empties the log when a person clears it', async () => {
    const { client } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');
    await store.send('core.command.pause');

    store.clear();

    expect(store.log).toEqual([]);
  });

  // A proxy replaying the request is answered by the key, so each press needs
  // a key of its own.
  it('sends each verb under a new idempotency key', async () => {
    const { client, calls } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    await store.send('core.command.pause');
    await store.send('core.command.pause');

    expect(calls.keys).toHaveLength(2);
    expect(calls.keys[0]).toMatch(/^[0-9a-f]{32}$/);
    expect(calls.keys[1]).not.toBe(calls.keys[0]);
  });

  it('says how long a command the printer answered took', async () => {
    const { client, calls } = stubClient();
    const store = createDeviceCommands(client, 'printer-1');

    await store.send('core.command.pause');

    expect(store.last?.status).toBe('succeeded');
    expect(store.last?.elapsedMs).toBeGreaterThanOrEqual(0);
    expect(calls.reads).toBe(0);
  });
});

/** Runs a waiting task as soon as the current one yields. */
/** A page whose visibility a test sets. */
class FakePage extends EventTarget {
  visibilityState: DocumentVisibilityState = 'visible';

  show(state: DocumentVisibilityState): void {
    this.visibilityState = state;
    this.dispatchEvent(new Event('visibilitychange'));
  }
}

const instant: Timers = {
  set: (task) => {
    queueMicrotask(task);

    return 0;
  },
  clear: () => undefined,
};

const record = (over: Partial<CommandRecord> = {}): CommandRecord => ({
  command_id: 'c-1',
  elapsed_ms: 1200,
  ok: true,
  origin: 'prusalink:printer-1',
  verb: 'core.command.pause',
  ...over,
});

const LOAD = 'core.command.load_filament';

describe('DeviceCommands, a command still open after the send', () => {
  // The record is written a moment after the command ends, so the first reads
  // answer not found or open.
  it('reads the record until it settles, and stays sending until then', async () => {
    const { client, calls } = stubClient({
      duplicate: true,
      records: [
        new StubApiError('core.resource/NOT_FOUND', 404),
        record({ ok: false }),
        record({ status: 'succeeded' }),
      ],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    const sent = store.send('core.command.pause');
    expect(store.sending).toBe(true);

    await expect(sent).resolves.toEqual({ kind: 'accepted' });
    expect(calls.reads).toBe(3);
    expect(store.sending).toBe(false);
    expect(store.last).toMatchObject({
      ok: true,
      status: 'succeeded',
      elapsedMs: 1200,
    });
  });

  it('says the outcome is unknown when the record never settles', async () => {
    const { client, calls } = stubClient({
      duplicate: true,
      records: [record({ ok: false })],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    await store.send('core.command.pause');

    // Ten seconds of reads, half a second apart, and the first one.
    expect(calls.reads).toBe(21);
    expect(store.last).toMatchObject({ ok: false, unknown: true });
  });

  // A filament load is answered once the printer starts it, and runs for as
  // long as the person at the printer takes.
  it('reads a command the printer still runs until it settles', async () => {
    const { client, calls } = stubClient({
      pending: true,
      records: [
        record({ ok: false }),
        record({ ok: false }),
        record({ status: 'succeeded' }),
      ],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    const sent = store.send(LOAD);
    expect(store.sending).toBe(true);
    expect(store.pending).toBe(LOAD);

    await expect(sent).resolves.toEqual({ kind: 'accepted' });
    expect(calls.reads).toBe(3);
    expect(store.last).toMatchObject({ ok: true, status: 'succeeded' });
    // The record settles when the printer finished, so nothing is held on.
    expect(store.pending).toBeUndefined();
  });

  // The core waits for a filament command for as long as the printer works
  // on it, up to twelve hours.
  it('reads a command the printer still runs for as long as the core waits', async () => {
    const { client, calls } = stubClient({
      pending: true,
      records: [record({ ok: false })],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    // The load may still run, so the caller must not read this as a refusal.
    await expect(store.send(LOAD)).resolves.toMatchObject({
      kind: 'refused',
      unknown: true,
    });

    // The first read, ten minutes of reads two seconds apart, and the rest
    // of twelve hours and a minute ten seconds apart.
    expect(calls.reads).toBe(1 + 10 * 30 + (12 * 60 + 1 - 10) * 6);
    expect(store.last).toMatchObject({ ok: false, unknown: true });
  });

  // Hours of reads meet a network that drops and a server that restarts. The
  // printer still runs the command, so one lost read must not end as unknown.
  it('goes on reading after a read that got no answer', async () => {
    const lost = new Error('fetch failed');
    lost.name = 'NetworkError';
    const { client, calls } = stubClient({
      pending: true,
      records: [
        record({ ok: false }),
        lost,
        new StubApiError('core.internal/UNAVAILABLE', 503),
        record({ status: 'succeeded' }),
      ],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    await expect(store.send(LOAD)).resolves.toEqual({ kind: 'accepted' });
    expect(calls.reads).toBe(4);
  });

  // The printer took the command, so it may still run it, and nothing read
  // says how it ended. A server that keeps no record leaves the send's own
  // answer to decide, and that answer says the command still runs.
  it.each([
    [
      'no record is kept',
      new StubApiError('core.resource/HISTORY_NOT_CONFIGURED', 501),
    ],
    [
      'the record could not be read',
      new StubApiError('core.internal/UNEXPECTED', 500),
    ],
  ])(
    'says the outcome is unknown for a command the printer still runs when %s',
    async (_name, failed) => {
      const { client, calls } = stubClient({
        pending: true,
        records: [failed],
      });
      const store = createDeviceCommands(client, 'printer-1', {
        timers: instant,
      });

      await expect(store.send(LOAD)).resolves.toMatchObject({
        kind: 'refused',
        unknown: true,
      });
      expect(calls.reads).toBe(1);
      expect(store.last).toMatchObject({ ok: false, unknown: true });
      expect(store.last?.status).toBeUndefined();
    },
  );

  describe('while the printer still runs a command', () => {
    // Each wait between two reads is kept here, so the test says when the
    // next read goes.
    const stepped = () => {
      const waits: (() => void)[] = [];
      const timers: Timers = {
        set: (task) => waits.push(task),
        clear: () => undefined,
      };

      return { timers, waits };
    };

    // The printer refuses a command while it loads, and the core answers
    // that at once.
    it('sends another verb, and shows its refusal like any other', async () => {
      const { timers, waits } = stepped();
      const { client, calls } = stubClient({
        running: LOAD,
        commandOk: false,
        records: [record({ ok: false }), record({ status: 'succeeded' })],
      });
      const store = createDeviceCommands(client, 'printer-1', { timers });

      const loaded = store.send(LOAD);
      await vi.waitFor(() => {
        expect(waits).toHaveLength(1);
      });
      expect(store.sending).toBe(false);
      expect(store.pending).toBe(LOAD);

      await expect(store.send('core.command.pause')).resolves.toMatchObject({
        kind: 'refused',
        fault: { code: 'core.printer/COMMAND_REFUSED' },
      });
      expect(calls.verbs).toEqual([LOAD, 'core.command.pause']);
      expect(store.last).toMatchObject({
        sent: 'core.command.pause',
        ok: false,
        status: 'refused',
        code: 'core.printer/COMMAND_REFUSED',
      });
      // The load still runs once the other verb was answered.
      expect(store.sending).toBe(false);
      expect(store.pending).toBe(LOAD);

      waits[0]?.();
      await expect(loaded).resolves.toEqual({ kind: 'accepted' });
      expect(store.pending).toBeUndefined();
      expect(store.last).toMatchObject({ sent: LOAD, status: 'succeeded' });
    });

    it('goes on reading it while another open command is read', async () => {
      const { timers, waits } = stepped();
      const { client } = stubClient({
        running: LOAD,
        duplicate: true,
        recordsOf: {
          'c-1': [record({ ok: false }), record({ status: 'succeeded' })],
          'c-2': [record({ ok: false, status: 'refused' })],
        },
      });
      const store = createDeviceCommands(client, 'printer-1', { timers });

      const loaded = store.send(LOAD);
      await vi.waitFor(() => {
        expect(waits).toHaveLength(1);
      });

      await expect(store.send('core.command.pause')).resolves.toMatchObject({
        kind: 'refused',
      });

      waits[0]?.();
      await expect(loaded).resolves.toEqual({ kind: 'accepted' });
    });

    // The page left while the send was on its way, so its answer starts no
    // reading that nothing would stop.
    it('reads no further for a send the page left before the answer', async () => {
      const { timers, waits } = stepped();
      const { client } = stubClient({
        running: LOAD,
        records: [record({ ok: false })],
      });
      const store = createDeviceCommands(client, 'printer-1', { timers });

      const loaded = store.send(LOAD);
      store.abort();

      await expect(loaded).resolves.toMatchObject({ unknown: true });
      expect(waits).toHaveLength(0);
      expect(store.pending).toBeUndefined();
    });

    // A load may run for hours in a tab nobody looks at.
    it('reads nothing while the page is hidden, and reads at once when shown', async () => {
      const { timers, waits } = stepped();
      const page = new FakePage();
      const { client, calls } = stubClient({
        running: LOAD,
        records: [record({ ok: false }), record({ status: 'succeeded' })],
      });
      const store = createDeviceCommands(client, 'printer-1', {
        timers,
        page,
      });

      const loaded = store.send(LOAD);
      await vi.waitFor(() => {
        expect(waits).toHaveLength(1);
      });
      page.show('hidden');
      waits[0]?.();
      await Promise.resolve();
      expect(calls.reads).toBe(1);

      page.show('visible');
      await expect(loaded).resolves.toEqual({ kind: 'accepted' });
      expect(calls.reads).toBe(2);
    });

    it('stops reading every open command when the page leaves', async () => {
      const { timers, waits } = stepped();
      const { client, calls } = stubClient({
        running: LOAD,
        duplicate: true,
        records: [record({ ok: false })],
      });
      const store = createDeviceCommands(client, 'printer-1', { timers });

      const loaded = store.send(LOAD);
      await vi.waitFor(() => {
        expect(waits).toHaveLength(1);
      });
      const paused = store.send('core.command.pause');
      await vi.waitFor(() => {
        expect(waits).toHaveLength(2);
      });
      store.abort();

      await expect(loaded).resolves.toMatchObject({ unknown: true });
      await expect(paused).resolves.toMatchObject({ unknown: true });
      expect(calls.reads).toBe(2);
      expect(store.sending).toBe(false);
      expect(store.pending).toBeUndefined();
    });
  });

  it('reads the record a failed send names', async () => {
    const { client } = stubClient({
      refuse: new StubApiError('core.printer/UNREACHABLE', 503, {
        command_id: 'c-1',
      }),
      records: [record({ ok: false, outcome_unknown: true, status: 'failed' })],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    await store.send('core.command.pause');

    expect(store.last).toMatchObject({ unknown: true, status: 'failed' });
  });

  // A server that keeps no command record will never have one to read.
  it('stops reading at any refusal other than not found', async () => {
    const { client, calls } = stubClient({
      refuse: new StubApiError('core.printer/TIMEOUT', 504, {
        command_id: 'c-1',
      }),
      records: [new StubApiError('core.resource/HISTORY_NOT_CONFIGURED', 501)],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    await store.send('core.command.pause');

    expect(calls.reads).toBe(1);
    expect(store.last).toMatchObject({
      ok: false,
      code: 'core.printer/TIMEOUT',
    });
  });

  // A server that keeps no command record has none to read, so the fault of
  // the send is all anybody gets. The server gave these refusals itself, and
  // the printer never got the command.
  it.each([
    ['core.printer/COMMAND_QUEUE_FULL', 409],
    ['core.validation/ARGUMENT_OUT_OF_RANGE', 422],
  ])(
    'answers the refusal %s with its reason when the server keeps no command record',
    async (code, status) => {
      const { client, calls } = stubClient({
        refuse: new StubApiError(code, status, { command_id: 'c-1' }),
        records: [
          new StubApiError('core.resource/HISTORY_NOT_CONFIGURED', 501),
        ],
      });
      const store = createDeviceCommands(client, 'printer-1', {
        timers: instant,
      });

      const outcome = await store.send('core.command.load_filament');

      expect(outcome).toMatchObject({ kind: 'refused', fault: { code } });
      expect(outcome.unknown).toBeUndefined();
      expect(calls.reads).toBe(1);
      expect(store.last).toMatchObject({
        ok: false,
        code,
        reason: `stub refusal ${code}`,
        unknown: false,
      });
    },
  );

  // The server opened the command a failed send names, so the printer may
  // still run it. A record that is kept and that nobody could read says
  // nothing against that, whatever fault the send ended with.
  it.each([
    ['failed', [new StubApiError('core.internal/UNEXPECTED', 500)], 1],
    ['found no record', [new StubApiError('core.resource/NOT_FOUND', 404)], 21],
  ])(
    'says the outcome is unknown when the read of an opened command %s',
    async (_, records, reads) => {
      const { client, calls } = stubClient({
        refuse: new StubApiError('core.printer/COMMAND_REFUSED', 409, {
          command_id: 'c-1',
        }),
        records,
      });
      const store = createDeviceCommands(client, 'printer-1', {
        timers: instant,
      });

      await expect(
        store.send('core.command.load_filament'),
      ).resolves.toMatchObject({
        kind: 'refused',
        unknown: true,
        fault: { code: 'core.printer/COMMAND_REFUSED' },
      });
      expect(calls.reads).toBe(reads);
      expect(store.last).toMatchObject({
        ok: false,
        code: 'core.printer/COMMAND_REFUSED',
        unknown: true,
      });
    },
  );

  // A record that was read says the server keeps one, whatever a later read
  // answers. It is still open, so nobody saw how the command ended.
  it('says the outcome is unknown when a record still open can no longer be read', async () => {
    const { client, calls } = stubClient({
      refuse: new StubApiError('core.printer/COMMAND_REFUSED', 409, {
        command_id: 'c-1',
      }),
      records: [
        record({ ok: false }),
        new StubApiError('core.resource/HISTORY_NOT_CONFIGURED', 501),
      ],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    await expect(
      store.send('core.command.load_filament'),
    ).resolves.toMatchObject({ kind: 'refused', unknown: true });
    expect(calls.reads).toBe(2);
    expect(store.last).toMatchObject({ ok: false, unknown: true });
  });

  it('says the outcome is unknown when the read of an opened command is stopped', async () => {
    const { client } = stubClient({
      refuse: new StubApiError('core.printer/COMMAND_REFUSED', 409, {
        command_id: 'c-1',
      }),
    });
    let reading = false;
    const store = createDeviceCommands(
      {
        ...client,
        // A read that ends only when the page stops it.
        getCommand: (_request, signal) =>
          new Promise((_resolve, reject) => {
            reading = true;
            signal?.addEventListener('abort', () => {
              reject(new DOMException('stopped', 'AbortError'));
            });
          }),
      },
      'printer-1',
      { timers: instant },
    );

    const sent = store.send('core.command.load_filament');
    await vi.waitFor(() => {
      expect(reading).toBe(true);
    });
    store.abort();

    await expect(sent).resolves.toMatchObject({
      kind: 'refused',
      unknown: true,
    });
    expect(store.last).toMatchObject({ ok: false, unknown: true });
  });

  // Another request under the same key runs the command, and its record is
  // the only thing that says how it ended.
  it('says the outcome is unknown when the record of a running command could not be read', async () => {
    const { client } = stubClient({
      duplicate: true,
      records: [new StubApiError('core.resource/HISTORY_NOT_CONFIGURED', 501)],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    await expect(store.send('core.command.pause')).resolves.toMatchObject({
      kind: 'refused',
      unknown: true,
    });
    expect(store.last).toMatchObject({ ok: false, unknown: true });
  });

  // A refusal the server gave before it opened a command names none, and
  // the printer never got it.
  it('answers a plain refusal for a failed send that names no command', async () => {
    const { client, calls } = stubClient({
      refuse: new StubApiError('core.authz/FORBIDDEN', 403),
    });
    const store = createDeviceCommands(client, 'printer-1');

    const outcome = await store.send('core.command.pause');

    expect(outcome.kind).toBe('refused');
    expect(outcome.unknown).toBeUndefined();
    expect(calls.reads).toBe(0);
    expect(store.last).toMatchObject({ ok: false, unknown: false });
  });

  // The printer got the command and gave no answer the server could use, so
  // it may have run it. A server that keeps no command record leaves the
  // fault as the only thing that says so.
  it('says the outcome is unknown when the printer did not answer and no record is kept', async () => {
    const { client } = stubClient({
      refuse: new StubApiError('core.printer/COMMAND_UNANSWERED', 409, {
        command_id: 'c-1',
      }),
      records: [new StubApiError('core.resource/HISTORY_NOT_CONFIGURED', 501)],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: instant,
    });

    await expect(
      store.send('core.command.load_filament'),
    ).resolves.toMatchObject({ kind: 'refused', unknown: true });
    expect(store.last).toMatchObject({ ok: false, unknown: true });
  });

  it('says the outcome is unknown when no answer arrived', async () => {
    const lost = new Error('fetch failed');
    lost.name = 'NetworkError';
    const { client, calls } = stubClient({ refuse: lost });
    const store = createDeviceCommands(client, 'printer-1');

    await expect(store.send('core.command.pause')).resolves.toMatchObject({
      kind: 'refused',
      unknown: true,
    });

    expect(calls.reads).toBe(0);
    expect(store.last?.unknown).toBe(true);
  });

  it('stops reading when the page leaves the printer', async () => {
    const held: (() => void)[] = [];
    const { client, calls } = stubClient({
      duplicate: true,
      records: [record({ ok: false })],
    });
    const store = createDeviceCommands(client, 'printer-1', {
      timers: {
        set: (task) => held.push(task),
        clear: () => undefined,
      },
    });

    const sent = store.send('core.command.pause');
    await vi.waitFor(() => {
      expect(held).toHaveLength(1);
    });
    store.abort();

    // The command is still open, and the printer may finish it.
    await expect(sent).resolves.toMatchObject({
      kind: 'refused',
      unknown: true,
    });
    expect(calls.reads).toBe(1);
    expect(store.sending).toBe(false);
  });
});

describe('DeviceCommands, the verb under way', () => {
  const manual = () => {
    const tasks = new Map<number, () => void>();
    let next = 1;
    const timers: Timers = {
      set: (task) => {
        tasks.set(next, task);

        return next++;
      },
      clear: (handle) => {
        tasks.delete(handle);
      },
    };

    return { timers, tasks };
  };

  it('is the verb while it is sent, and stays until the state changes', async () => {
    const { client } = stubClient();
    const { timers } = manual();
    const store = createDeviceCommands(client, 'printer-1', { timers });
    store.observe('PAUSED');

    const sent = store.send('core.command.resume_print');
    expect(store.pending).toBe('core.command.resume_print');
    await sent;
    expect(store.sending).toBe(false);
    expect(store.pending).toBe('core.command.resume_print');

    store.observe('PAUSED');
    expect(store.pending).toBe('core.command.resume_print');
    store.observe('PRINTING');
    expect(store.pending).toBeUndefined();
  });

  it('lets go when the state never changes', async () => {
    const { client } = stubClient();
    const { timers, tasks } = manual();
    const store = createDeviceCommands(client, 'printer-1', { timers });

    await store.send('core.command.resume_print');
    expect(store.pending).toBe('core.command.resume_print');
    for (const task of [...tasks.values()]) task();
    expect(store.pending).toBeUndefined();
  });

  it('is not pending after a refusal', async () => {
    const { client } = stubClient({ commandOk: false });
    const store = createDeviceCommands(client, 'printer-1');

    await store.send('core.command.resume_print');
    expect(store.pending).toBeUndefined();
  });
});
