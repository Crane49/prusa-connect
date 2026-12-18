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
