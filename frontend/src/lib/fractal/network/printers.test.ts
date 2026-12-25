import type { Device } from '@prusa/connect-ui/domain';
import { describe, expect, it } from 'vitest';

import { device } from '../../../test/devices';
import { printersByServerOf, printerSummaryOf } from './printers';

const at = (path: string[], state: string, over: Partial<Device> = {}) =>
  device({
    id: `${path.join('-')}-${state}`,
    state: { '/state': state },
    ...(path.length === 0 ? {} : { source: { module: 'fractal', path } }),
    ...over,
  });

const server = (key: string, printers: number, reported = true) => ({
  key,
  reported,
  state: undefined,
  counts: { servers: 0, printers, lost: 0, waiting: 0, refused: 0 },
});

describe('printersByServerOf', () => {
  // ADR-20261222-ayn rule 16.
  it('counts each printer under its server and every server above it', () => {
    const printers = printersByServerOf([
      at([], 'PRINTING'),
      at(['lab'], 'READY'),
      at(['lab', 'desk'], 'PRINTING'),
      at(['lab', 'desk'], 'IDLE'),
    ]);

    expect(printers.get('lab/desk')).toEqual({
      printing: 1,
      ready: 0,
      notReporting: 0,
      read: 2,
    });
    expect(printers.get('lab')).toMatchObject({
      printing: 1,
      ready: 1,
      read: 3,
    });
    expect(printers.get('.')).toMatchObject({ printing: 2, ready: 1, read: 4 });
  });

  it('counts a printer that is away as not reporting, whatever it did last', () => {
    const printers = printersByServerOf([
      at(['lab'], 'PRINTING', { connected: false }),
      at(['lab'], 'READY', {
        state: { '/state': 'READY', '/remote/connected': false },
      }),
    ]);

    expect(printers.get('lab')).toEqual({
      printing: 0,
      ready: 0,
      notReporting: 2,
      read: 2,
    });
  });
});

describe('printerSummaryOf', () => {
  const printers = printersByServerOf([at(['lab'], 'READY')]);

  it('says how many printers have a state this person cannot see', () => {
    expect(printerSummaryOf(server('lab', 3), printers)).toMatchObject({
      total: 3,
      unread: 2,
    });
  });

  it('knows no state before the printers are read', () => {
    expect(printerSummaryOf(server('lab', 3), undefined)).toEqual({
      total: 3,
      states: undefined,
      lost: false,
      unread: 3,
    });
  });

  it('never says zero for a server that reported nothing', () => {
    expect(printerSummaryOf(server('hub', 0, false), printers).total).toBe(
      undefined,
    );
    expect(printerSummaryOf(server('empty', 0), printers).total).toBe(0);
  });

  it('says that nothing is known about what the printers of a lost server do', () => {
    expect(
      printerSummaryOf({ ...server('lab', 3), state: 'lost' }, printers).lost,
    ).toBe(true);
  });

  // The link of a server that has just started lists no printers yet.
  it('never says zero for this server before its printers are read', () => {
    expect(printerSummaryOf(server('.', 0), undefined).total).toBe(undefined);
    expect(printerSummaryOf(server('.', 0), new Map()).total).toBe(0);
  });
});
