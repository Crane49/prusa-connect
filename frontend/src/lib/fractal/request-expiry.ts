// When a request to join ends. A server that waits asks again by itself every
// few seconds and moves the time, so a countdown would never get anywhere.
import type { LinkNode } from '@prusa/connect-ui/data';
import { formatList, formatNumber, translateFor } from '@prusa/connect-ui/i18n';

import { APP_NAMESPACE } from '../i18n';

const t = translateFor(APP_NAMESPACE);

// In whole words, because a sentence holds it.
const timeOf = (seconds: number): string => {
  const minutes = Math.max(1, Math.floor(seconds / 60));
  const parts = [
    { value: Math.floor(minutes / 60), unit: 'hour' },
    { value: minutes % 60, unit: 'minute' },
  ].filter(({ value }) => value > 0);

  return formatList(
    parts.map(({ value, unit }) =>
      formatNumber(value, { style: 'unit', unit, unitDisplay: 'long' }),
    ),
    'unit',
  );
};

/** How long a request stays after the server asked, where the link says it. */
export const requestExpiryText = ({
  expires_at: expires,
  last_heartbeat: asked,
}: Pick<LinkNode, 'expires_at' | 'last_heartbeat'>): string | undefined => {
  if (expires === undefined || asked === undefined) return undefined;
  const seconds = Math.round((Date.parse(expires) - Date.parse(asked)) / 1000);

  return seconds > 0
    ? t('app.fractal.network.approve.expires', {
        time: timeOf(seconds),
      })
    : undefined;
};
