import { describe, expect, it } from 'vitest';

import { loadPick } from './load-pick';

describe('loadPick', () => {
  // The app sends the colour to the printer as #rrggbb, with no opacity.
  it.each([
    ['#ff8000ff', '#ff8000'],
    ['#FF800080', '#FF8000'],
    ['#ff8000', '#ff8000'],
  ])('hands the colour %s over as %s', (stored, color) => {
    expect(loadPick({ type: 'PETG', color_rgba: stored })).toEqual({
      type: 'PETG',
      color,
    });
  });

  it.each(['', 'orange', '#ff80', 'red;x:y'])(
    'hands no colour over for %j',
    (stored) => {
      expect(loadPick({ type: 'PETG', color_rgba: stored })).toEqual({
        type: 'PETG',
      });
    },
  );

  // A load is refused for a filament name that holds any other character,
  // and for one longer than seven.
  it.each([
    ['PETG', 'PETG'],
    ['PA6-CF', 'PA6-CF'],
    ['PC_CF', 'PC_CF'],
    ['PA11-CF', 'PA11-CF'],
    ['PLA-Silk', ''],
    ['PC_Blend', ''],
    ['PLA+', ''],
    ['PC Blend', ''],
    ['PLA"\nM104 S300', ''],
    ['', ''],
  ])('hands the type %j over as %j', (stored, type) => {
    expect(loadPick({ type: stored, color_rgba: '' })).toEqual({ type });
  });

  // The module matches the material a printer reports on the abbreviation as
  // well as the type, so the abbreviation goes out where the type does not
  // fit.
  it.each([
    ['PLA-Silk', 'SILK', 'SILK'],
    ['', 'PLA', 'PLA'],
    ['PETG', 'PET-G', 'PETG'],
    ['PLA-Silk', 'Silk PLA+', ''],
    ['PLA-Silk', 'PLA"\nM104 S300', ''],
    ['PLA-Silk', '', ''],
    ['PLA-Silk', undefined, ''],
  ])(
    'hands the type %j of a material abbreviated %j over as %j',
    (stored, abbreviation, type) => {
      expect(loadPick({ type: stored, abbreviation, color_rgba: '' })).toEqual({
        type,
      });
    },
  );
});
