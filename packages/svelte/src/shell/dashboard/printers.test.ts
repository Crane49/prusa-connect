import { describe, expect, it } from 'vitest';

import { fakeDevice, fakeRemoteDevice } from '../../test/fakes';
import { onServer, selected, serversOf, viewOf } from './printers';

const here = viewOf(fakeDevice('here'));
const brno = viewOf(fakeRemoteDevice('brno-1', ['brno']));
const zabovresky = viewOf(fakeRemoteDevice('zab-1', ['brno', 'zabovresky']));
const olomouc = viewOf(fakeRemoteDevice('olo-1', ['olomouc']));

describe('onServer', () => {
  it('keeps every printer when no server is asked for', () => {
    expect([here, brno].every((view) => onServer(view, ''))).toBe(true);
  });

  it('keeps the printers of this server for local', () => {
    expect(onServer(here, 'local')).toBe(true);
    expect(onServer(brno, 'local')).toBe(false);
  });

  it('keeps the printers of a server and of every server under it', () => {
    const kept = [here, brno, zabovresky, olomouc].filter((view) =>
      onServer(view, 'brno'),
    );

    expect(kept.map((view) => view.id)).toEqual(['brno-1', 'zab-1']);
    expect(onServer(zabovresky, 'brno/zabovresky')).toBe(true);
    expect(onServer(brno, 'brno/zabovresky')).toBe(false);
  });

  it('narrows a card of many with the tag and the chosen printers', () => {
    expect(selected(zabovresky, { devices: [], tag: '', server: 'brno' })).toBe(
      true,
    );
    expect(
      selected(zabovresky, { devices: ['here'], tag: '', server: 'brno' }),
    ).toBe(false);
    // A card saved before the setting existed has no server.
    expect(selected(here, { devices: [], tag: '' })).toBe(true);
  });
});

describe('serversOf', () => {
  it('lists none when every printer is this server’s', () => {
    expect(serversOf([here])).toEqual([]);
  });

  it('lists this server, then each server below with every server above it', () => {
    expect(serversOf([here, zabovresky, olomouc, brno])).toEqual([
      'local',
      'brno',
      'brno/zabovresky',
      'olomouc',
    ]);
  });
});
