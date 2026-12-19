import { describe, expect, it } from 'vitest';

import { fakeDevice, fakeRemoteDevice } from '../test/fakes';
import {
  controlRefusedByOf,
  holdingServerOf,
  isMadeUpNameOf,
  isReporting,
  notReportingSinceOf,
  parentNodeOf,
  sourcePathOf,
} from './remote';

describe('sourcePathOf', () => {
  it('answers nothing for a printer of this server', () => {
    expect(sourcePathOf(fakeDevice('p1'))).toBeUndefined();
    expect(
      sourcePathOf({ ...fakeDevice('p1'), source: { module: 'f', path: [] } }),
    ).toBeUndefined();
  });

  it('answers the servers down to the one that holds the printer', () => {
    const device = fakeRemoteDevice('p1', ['brno', 'zabovresky']);

    expect(sourcePathOf(device)).toEqual(['brno', 'zabovresky']);
    expect(holdingServerOf(device)).toBe('zabovresky');
  });
});

describe('isReporting', () => {
  it('reads a printer away from its server as not reporting', () => {
    const device = fakeRemoteDevice('p1', ['brno']);
    device.state['/remote/connected'] = false;

    expect(isReporting(device)).toBe(false);
  });

  it('reads a printer whose session here ended as not reporting', () => {
    expect(isReporting({ ...fakeDevice('p1'), connected: false })).toBe(false);
    expect(isReporting(fakeDevice('p1'))).toBe(true);
  });
});

describe('notReportingSinceOf', () => {
  it('answers when the server below last heard from the printer', () => {
    const device = fakeRemoteDevice('p1', ['brno']);
    device.state['/remote/connected'] = false;
    device.state['/remote/last_seen'] = Date.UTC(2026, 11, 19, 8, 30);

    expect(notReportingSinceOf(device)).toBe('2026-12-19T08:30:00.000Z');
  });

  it('answers when the session here ended first', () => {
    const device = {
      ...fakeRemoteDevice('p1', ['brno']),
      connected: false,
      departed: {
        at: '2026-12-19T07:00:00Z',
        reason: 'session_ended' as const,
      },
    };

    expect(notReportingSinceOf(device)).toBe('2026-12-19T07:00:00Z');
  });

  it('answers nothing for a printer that reports', () => {
    expect(notReportingSinceOf(fakeRemoteDevice('p1', ['brno']))).toBe(
      undefined,
    );
  });
});

describe('controlRefusedByOf', () => {
  it('names the server that holds the printer when it refuses control', () => {
    const device = fakeRemoteDevice('p1', ['brno', 'zabovresky']);
    device.state['/remote/control'] = false;

    expect(controlRefusedByOf(device)).toBe('zabovresky');
  });

  it('refuses nothing while the switch is on or not reported', () => {
    const open = fakeRemoteDevice('p1', ['brno']);
    const unsaid = fakeRemoteDevice('p2', ['brno']);
    delete unsaid.state['/remote/control'];

    expect(controlRefusedByOf(open)).toBeUndefined();
    expect(controlRefusedByOf(unsaid)).toBeUndefined();
    expect(
      controlRefusedByOf({
        ...fakeDevice('p3'),
        state: { '/remote/control': false },
      }),
    ).toBeUndefined();
  });
});

describe('isMadeUpNameOf', () => {
  it('tells the name made of the model and the serial', () => {
    const device = {
      ...fakeRemoteDevice('p1', ['brno'], 'MK4 …0000'),
      model: 'MK4',
      serial: 'SN10000',
    };

    expect(isMadeUpNameOf(device)).toBe(true);
    expect(isMadeUpNameOf({ ...device, name: 'Left MK4' })).toBe(false);
  });

  it('reads the key without a serial', () => {
    const device = {
      ...fakeRemoteDevice('p1', ['brno'], 'MK4 …a1b2'),
      model: 'MK4',
      serial: '',
      unit_uid: 'fractal:hq/brno/0190a1b2',
    };

    expect(isMadeUpNameOf(device)).toBe(true);
  });

  it('never reads a printer of this server as named by this server', () => {
    expect(
      isMadeUpNameOf({
        ...fakeDevice('p1', 'MK4 …0000'),
        model: 'MK4',
        serial: '0000',
      }),
    ).toBe(false);
  });
});

describe('parentNodeOf', () => {
  it('reads the server directly above', () => {
    expect(parentNodeOf('hq/brno/lab')).toBe('brno');
  });

  it('names none for a root, or before the link joined', () => {
    expect(parentNodeOf('hq')).toBeUndefined();
    expect(parentNodeOf(undefined)).toBeUndefined();
  });
});
