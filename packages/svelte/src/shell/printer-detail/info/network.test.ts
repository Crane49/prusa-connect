import type { StreamEvent } from '@prusa/connect';
import { describe, expect, it } from 'vitest';

import { createLiveTelemetry, type LiveTelemetry } from '../../../data';
import { hubEvent, noEvents } from '../../../data/stubs';

import { t } from '../../../i18n';
import { fakeDevice } from '../../../test/fakes';
import { networkRows } from './network';

const withState = (state: Record<string, unknown>) => ({
  ...fakeDevice('printer-1'),
  state,
});

const ids = (state: Record<string, unknown>): string[] =>
  networkRows(withState(state)).map((row) => row.id);

const value = (
  state: Record<string, unknown>,
  id: string,
): string | undefined =>
  networkRows(withState(state)).find((row) => row.id === id)?.value;

describe('networkRows', () => {
  it('reads Ethernet alone', () => {
    const state = {
      '/network/lan_ipv4': '192.168.1.20',
      '/network/lan_mac': 'aa:bb:cc:dd:ee:01',
    };

    expect(ids(state)).toEqual(['interface', 'lan-ipv4', 'lan-mac']);
    expect(value(state, 'interface')).toBe(
      t('printerDetailInfo.network.ethernet'),
    );
  });

  it('reads Wi-Fi alone, with no Ethernet rows', () => {
    const state = {
      '/network/wifi_ipv4': '10.0.0.7',
      '/network/wifi_mac': 'aa:bb:cc:dd:ee:02',
    };

    expect(ids(state)).toEqual(['interface', 'wifi-ipv4', 'wifi-mac']);
    expect(value(state, 'interface')).toBe(t('printerDetailInfo.network.wifi'));
  });

  it('names both interfaces when both have an address', () => {
    const state = {
      '/network/lan_ipv4': '192.168.1.20',
      '/network/lan_mac': 'aa:bb:cc:dd:ee:01',
      '/network/wifi_ipv4': '10.0.0.7',
      '/network/wifi_mac': 'aa:bb:cc:dd:ee:02',
      '/network/hostname': 'prusa-mk4s',
    };

    expect(ids(state)).toEqual([
      'interface',
      'lan-ipv4',
      'lan-mac',
      'wifi-ipv4',
      'wifi-mac',
      'hostname',
    ]);
    expect(value(state, 'interface')).toBe(t('printerDetailInfo.network.both'));
  });

  it('shows a MAC without its address and derives the connection from addresses only', () => {
    const state = {
      '/network/lan_mac': 'aa:bb:cc:dd:ee:01',
      '/network/wifi_ipv4': '10.0.0.7',
    };

    expect(ids(state)).toEqual(['interface', 'lan-mac', 'wifi-ipv4']);
    expect(value(state, 'interface')).toBe(t('printerDetailInfo.network.wifi'));
  });

  it('shows the hostname alone with no connection row', () => {
    expect(ids({ '/network/hostname': 'prusa-mk4s' })).toEqual(['hostname']);
  });

  it('returns no rows when the printer reported no network node', () => {
    expect(networkRows(withState({ '/state': 'IDLE' }))).toEqual([]);
  });

  it('counts an empty string as absent', () => {
    expect(ids({ '/network/lan_ipv4': '', '/network/hostname': '' })).toEqual(
      [],
    );
  });

  it('marks every reading but the interface as copyable mono text', () => {
    const rows = networkRows(
      withState({
        '/network/lan_ipv4': '192.168.1.20',
        '/network/lan_mac': 'aa:bb:cc:dd:ee:01',
        '/network/wifi_ipv4': '10.0.0.7',
        '/network/wifi_mac': 'aa:bb:cc:dd:ee:02',
        '/network/hostname': 'prusa-mk4s',
      }),
    );

    expect(rows).toHaveLength(6);
    for (const row of rows.filter((held) => held.id !== 'interface')) {
      expect(row, row.id).toMatchObject({ copyable: true, mono: true });
    }
    expect(rows.find((row) => row.id === 'interface')?.copyable).toBeFalsy();
  });

  describe('with a live stream', () => {
    const frame = (path: string, value: unknown): StreamEvent =>
      hubEvent(
        'com.prusa.connect.device.telemetry.sampled',
        { path, value },
        'device:printer-1',
      );
    const record = withState({
      '/network/lan_ipv4': '192.168.1.20',
      '/network/hostname': 'prusa-mk4s',
    });
    const addressOf = (live: LiveTelemetry) =>
      networkRows(record, live).find((row) => row.id === 'lan-ipv4')?.value;

    it('shows the newest address from the stream over the record', () => {
      const live = createLiveTelemetry({ events: noEvents }, 'printer-1');
      live.apply(frame('/network/lan_ipv4', '192.168.1.99'));

      expect(addressOf(live)).toBe('192.168.1.99');
    });

    it('drops a reading the stream removes, though the record still has it', () => {
      const live = createLiveTelemetry({ events: noEvents }, 'printer-1');
      live.apply(frame('/network/lan_ipv4', null));
      const rows = networkRows(record, live);

      expect(rows.map((row) => row.id)).toEqual(['hostname']);
    });

    it('reads the record again for a path the stream never mentioned', () => {
      const live = createLiveTelemetry({ events: noEvents }, 'printer-1');
      live.apply(frame('/network/wifi_ipv4', '10.0.0.7'));

      expect(addressOf(live)).toBe('192.168.1.20');
    });

    it('shows an address that comes back after a removal', () => {
      const live = createLiveTelemetry({ events: noEvents }, 'printer-1');
      live.apply(frame('/network/lan_ipv4', null));
      live.apply(frame('/network/lan_ipv4', '192.168.1.30'));

      expect(addressOf(live)).toBe('192.168.1.30');
    });
  });
});
