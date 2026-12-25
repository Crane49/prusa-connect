import { beforeAll, expect, it } from 'vitest';

import { startLocale } from '../i18n';
import { requestExpiryText } from './request-expiry';

beforeAll(() => {
  startLocale(['en']);
});

it.each([
  ['2026-12-22T10:00:00Z', '2026-12-23T10:00:00Z', /stays for 24 hours after/],
  // The two times are rounded on their own.
  [
    '2026-12-22T10:00:00.4Z',
    '2026-12-22T11:30:00Z',
    /stays for 1 hour, 30 minutes after/,
  ],
  ['2026-12-22T10:00:00Z', '2026-12-22T09:00:00Z', undefined],
  ['2026-12-22T10:00:00Z', undefined, undefined],
  [undefined, '2026-12-23T10:00:00Z', undefined],
])('reads a request asked at %s that ends at %s', (asked, expires, text) => {
  const node = {
    ...(asked === undefined ? {} : { last_heartbeat: asked }),
    ...(expires === undefined ? {} : { expires_at: expires }),
  };

  if (text === undefined) expect(requestExpiryText(node)).toBeUndefined();
  else expect(requestExpiryText(node)).toMatch(text);
});
