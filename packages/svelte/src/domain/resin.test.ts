import { describe, expect, it } from 'vitest';

import { fakeDevice } from '../test/fakes';
import { cartridgeFill, resinOf } from './resin';

describe('resinOf', () => {
  it('answers nothing for a printer that reports no resin', () => {
    const device = fakeDevice('mk4');
    device.state = { '/state': 'PRINTING', '/tools/0/nozzle_temp': 215 };

    expect(resinOf(device)).toBeUndefined();
  });

  it('reads a Form Studio 1 as the Formlabs driver writes it', () => {
    const device = fakeDevice('form');
    device.state = {
      '/state': 'PRINTING',
      '/formlabs/status': 'Printing',
      '/formlabs/tank/material': 'FLAPCL01',
      '/formlabs/tank/layers_printed': 51234,
      '/formlabs/cartridges/b2/material': 'FLGPBK05',
      '/formlabs/cartridges/a1/material': 'FLAPCL01',
      '/formlabs/cartridges/a1/volume_ml': 1000,
      '/formlabs/cartridges/a1/dispensed_ml': 500,
      '/formlabs/cartridges/a1/remaining_ml': 500,
      '/formlabs/print/material_name': 'Clear V5',
      '/formlabs/print/layer': 300,
      '/formlabs/print/layer_count': 1200,
    };

    expect(resinOf(device)).toEqual({
      status: 'Printing',
      tankMaterial: 'FLAPCL01',
      tankLayers: 51234,
      cartridges: [
        { id: 'a1', material: 'FLAPCL01', volumeMl: 1000, remainingMl: 500 },
        {
          id: 'b2',
          material: 'FLGPBK05',
          volumeMl: undefined,
          remainingMl: undefined,
        },
      ],
      printMaterial: 'Clear V5',
      layer: 300,
      layerCount: 1200,
    });
  });

  it('reads what the Formlabs Dashboard adds', () => {
    const device = fakeDevice('form');
    device.state = {
      '/formlabs/status': 'Ready',
      '/formlabs/temperature': 31.3,
      '/formlabs/tank/name': 'Grey tank',
      '/formlabs/tank/print_time_s': 7201,
      '/formlabs/cartridges/a1/name': 'Grey V5',
      '/formlabs/cartridges/a1/slot': 'FRONT',
      '/formlabs/cartridges/a1/empty': true,
      '/formlabs/previous/name': 'bracket_v3',
      '/formlabs/previous/outcome': 'unknown',
      '/formlabs/previous/finished_at': '2026-12-20T09:38:55-05:00',
      '/formlabs/previous/volume_ml': 37.8,
      '/formlabs/previous/layer_count': 577,
      '/formlabs/print/volume_ml': 12.4,
      '/formlabs/events': [
        { at: '2026-12-20T09:38:55-05:00', label: 'Print finished' },
        'not an event',
        { at: '2026-12-20T08:00:00-05:00' },
      ],
    };

    const resin = resinOf(device);
    expect(resin?.temperature).toBe(31.3);
    expect(resin?.tankName).toBe('Grey tank');
    expect(resin?.tankPrintSeconds).toBe(7201);
    expect(resin?.cartridges).toEqual([
      { id: 'a1', name: 'Grey V5', slot: 'FRONT', empty: true },
    ]);
    expect(resin?.previous).toEqual({
      name: 'bracket_v3',
      outcome: 'unknown',
      finishedAt: '2026-12-20T09:38:55-05:00',
      volumeMl: 37.8,
      layerCount: 577,
    });
    expect(resin?.printVolumeMl).toBe(12.4);
    // A string and an event with no words are not shown.
    expect(resin?.events).toEqual([
      { at: '2026-12-20T09:38:55-05:00', label: 'Print finished' },
    ]);
  });

  it('has no events when the list is empty or not a list', () => {
    const device = fakeDevice('form');
    device.state = { '/formlabs/status': 'Ready', '/formlabs/events': [] };
    expect(resinOf(device)?.events).toBeUndefined();

    device.state = { '/formlabs/status': 'Ready', '/formlabs/events': 'x' };
    expect(resinOf(device)?.events).toBeUndefined();
  });

  it('takes a value of the wrong type as absent', () => {
    const device = fakeDevice('form');
    device.state = {
      '/formlabs/status': 7,
      '/formlabs/print/layer': 'three hundred',
    };

    const resin = resinOf(device);
    expect(resin?.status).toBeUndefined();
    expect(resin?.layer).toBeUndefined();
  });
});

describe('cartridgeFill', () => {
  it.each([
    [{ id: 'a', volumeMl: 1000, remainingMl: 500 }, 0.5],
    [{ id: 'a', volumeMl: 1000, remainingMl: 1200 }, 1],
    [{ id: 'a', volumeMl: 1000, remainingMl: -5 }, 0],
    [{ id: 'a', volumeMl: 0, remainingMl: 0 }, undefined],
    [{ id: 'a', remainingMl: 500 }, undefined],
  ])('reads %o as %s', (cartridge, want) => {
    expect(cartridgeFill(cartridge)).toBe(want);
  });
});
