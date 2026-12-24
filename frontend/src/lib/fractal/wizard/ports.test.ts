import { expect, it } from 'vitest';

import { composeLinesOf } from './ports';

it('writes the ports as a compose file does, tcp being the default', () => {
  const purpose = 'a server below asks to join here';

  expect(
    composeLinesOf([
      { name: 'join', port: 4222, protocol: 'tcp', purpose },
      { name: 'files', port: 8222, protocol: 'udp', purpose },
    ]),
  ).toBe('ports:\n  - "4222:4222"\n  - "8222:8222/udp"');
});
