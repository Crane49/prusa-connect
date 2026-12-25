import { expect, it } from 'vitest';

import { fingerprintGroupsOf } from './fingerprint';

it.each([
  ['B7:1D:44', ['B7', '1D', '44']],
  ['UABJ7WVQ2X', ['UABJ', '7WVQ', '2X']],
  ['', []],
])('groups %s without breaking a byte', (fingerprint, groups) => {
  expect(fingerprintGroupsOf(fingerprint)).toEqual(groups);
});
