import { describe, expect, it } from 'vitest';

import { fakeDevice, fakeRemoteDevice } from '../../test/fakes';
import {
  printerArtworkOf,
  notReportingTitleOf,
  printerHref,
  printerModelLabelOf,
  printerProductNameOf,
  printerRowOf,
  resinRowOf,
  retiredReasonOf,
} from './presentation';

describe('printerProductNameOf', () => {
  it('names a known model by its product, the HT90 by its type id too', () => {
    expect(printerProductNameOf('MK4')).toBe('Original Prusa MK4');
    expect(printerProductNameOf('6.1.0')).toBe('Prusa Pro HT90');
  });

  it('shows a model it does not know as the printer spelled it', () => {
    expect(printerProductNameOf('ZX-42')).toBe('ZX-42');
    expect(printerModelLabelOf('ZX-42')).toBe('ZX-42');
  });

  it('gives the short label of a known model', () => {
    expect(printerModelLabelOf('6.1.0')).toBe('HT90');
  });

  // An XL upgraded to the XL+ reports XLP, and a printer waiting to be paired
  // reports its type id 3.1.1. The firmware names it XL+, so the app does.
  it('names an XLP, or its type id, as the XL+', () => {
    for (const spelling of ['XLP', 'xlp', '3.1.1']) {
      expect(printerProductNameOf(spelling)).toBe('Prusa XL+');
      expect(printerModelLabelOf(spelling)).toBe('XL+');
    }
    expect(printerProductNameOf('XL')).not.toBe('Prusa XL+');
  });
});

describe('printerHref', () => {
  it('names the printer page and one tab on it', () => {
    expect(printerHref('mk4')).toBe('/printers/mk4');
    expect(printerHref('mk4', 'files')).toBe('/printers/mk4/files');
  });

  // A device id is the adapter's own, and a slash or a colon in it must not
  // split it into two segments of the address.
  it('keeps an id with a slash or a colon in one segment', () => {
    expect(printerHref('shop/mk4:2')).toBe('/printers/shop%2Fmk4%3A2');
  });
});

describe('printerArtworkOf', () => {
  const device = (model: string, slots: number) => ({
    ...fakeDevice('p'),
    model,
    state: Object.fromEntries(
      Array.from({ length: slots }, (_, i) => [
        `/tools/${String(i)}/nozzle_temp`,
        215,
      ]),
    ),
  });

  it('draws an XL with as many toolheads as it reports slots', () => {
    expect(printerArtworkOf(device('XL', 0))).toBe('xl');
    expect(printerArtworkOf(device('XL', 1))).toBe('xl');
    expect(printerArtworkOf(device('XL', 3))).toBe('xlmultitool3');
    expect(printerArtworkOf(device('XL', 5))).toBe('xlmultitool5');
  });

  it('draws an XLP as an XL, with its toolheads', () => {
    expect(printerArtworkOf(device('XLP', 1))).toBe('xl');
    expect(printerArtworkOf(device('XLP', 5))).toBe('xlmultitool5');
  });

  // Slots on any other model are filament changer feeders.
  it('keeps the drawing of a model with slots that is not an XL', () => {
    expect(printerArtworkOf(device('MK4S', 5))).toBe('mk4s');
  });

  // The HT90 names its model by its Prusa Connect type id.
  it('draws an HT90 that registers as 6.1.0', () => {
    expect(printerArtworkOf(device('6.1.0', 1))).toBe('ht90');
  });
});

describe('printerRowOf issues', () => {
  const device = {
    ...fakeDevice('p'),
    issues: [
      {
        reason: 'filament_runout',
        severity: 'warning' as const,
        detail: 'raw',
      },
    ],
  };
  const entry = {
    action: 'Load filament.',
    description: '',
    reason: 'filament_runout',
    severity: 'warning',
    summary: 'The filament ran out.',
  };

  it('takes the sentence and the action from the vocabulary', () => {
    const row = printerRowOf(device, () => entry);

    expect(row.statusNote).toBe('The filament ran out.');
    expect(row.statusAction).toBe('Load filament.');
    expect(row.severity).toBe('warning');
  });

  it('falls back to what the machine said for a reason the vocabulary lacks', () => {
    const row = printerRowOf(device, () => undefined);

    expect(row.statusNote).toBe('raw');
    expect(row.statusAction).toBeUndefined();
  });
});

describe('retiredReasonOf', () => {
  it('shows a reason this build does not know as the server spelled it', () => {
    expect(retiredReasonOf('moved_to_mars')).toBe('moved_to_mars');
  });
});

describe('printerRowOf removable', () => {
  const administering = {
    ...fakeDevice('p'),
    actions: ['observe', 'operate', 'configure', 'administer'],
  };

  it('lets an administrator remove a printer', () => {
    expect(printerRowOf(administering).removable).toBe(true);
  });

  it('keeps a printer that runs this server', () => {
    expect(printerRowOf({ ...administering, resident: true }).removable).toBe(
      false,
    );
  });

  it('keeps a printer from a reader who may not administer it', () => {
    expect(
      printerRowOf({ ...administering, actions: ['observe'] }).removable,
    ).toBe(false);
  });

  it('keeps a printer of a server below while its session here is open', () => {
    const remote = {
      ...fakeRemoteDevice('p', ['brno']),
      actions: administering.actions,
    };

    expect(printerRowOf(remote).removable).toBe(false);
    expect(
      printerRowOf({
        ...remote,
        connected: false,
        departed: { at: '2026-12-19T07:00:00Z', reason: 'session_ended' },
      }).removable,
    ).toBe(true);
  });
});

describe('resinRowOf', () => {
  it('reads a resin printer for its card', () => {
    const device = fakeDevice('form');
    device.state = {
      '/formlabs/status': 'Printing',
      '/formlabs/tank/material': 'FLGPGR05',
      '/formlabs/print/material_name': 'Alpha Grey V1',
      '/formlabs/print/layer': 6,
      '/formlabs/print/layer_count': 577,
      '/formlabs/cartridges/a/volume_ml': 1000,
      '/formlabs/cartridges/a/remaining_ml': 620,
      '/formlabs/cartridges/b/volume_ml': 1000,
      '/formlabs/cartridges/b/remaining_ml': 905,
    };

    expect(resinRowOf(device)).toEqual({
      material: 'Alpha Grey V1',
      cartridgeLeft: 62,
      layer: 6,
      layerCount: 577,
    });
  });

  it('names the resin by its tank code between prints', () => {
    const device = fakeDevice('form');
    device.state = {
      '/formlabs/status': 'Ready',
      '/formlabs/tank/material': 'FLGPGR05',
    };

    expect(resinRowOf(device)?.material).toBe('FLGPGR05');
    expect(resinRowOf(device)?.cartridgeLeft).toBeUndefined();
  });

  it('is undefined for a filament printer', () => {
    expect(resinRowOf(fakeDevice('mk4'))).toBeUndefined();
  });
});

describe('printerRowOf of a printer of a server below', () => {
  it('reads a printer away from its server as not reporting, since when it was last heard', () => {
    const device = fakeRemoteDevice('p1', ['brno']);
    device.state['/state'] = 'PRINTING';
    device.state['/remote/connected'] = false;
    device.state['/remote/last_seen'] = Date.UTC(2026, 11, 19, 8, 30);
    const row = printerRowOf(device);

    expect(row.state).toBe('OFFLINE');
    expect(row.tier).toBe('not-reporting');
    expect(row.notReportingSince).toBe('2026-12-19T08:30:00.000Z');
    expect(notReportingTitleOf(row)).toMatch(/^Not reporting since /);
  });

  it('reads one that reports by the state it sent, with no since', () => {
    const device = fakeRemoteDevice('p1', ['brno']);
    device.state['/state'] = 'PRINTING';
    const row = printerRowOf(device);

    expect(row.state).toBe('PRINTING');
    expect(row.notReportingSince).toBeUndefined();
    expect(notReportingTitleOf(row)).toBeUndefined();
  });
});
