// The words several parts of the Fractal page share.
import type { LinkInstance } from '@prusa/connect-ui/data';
import { formatRelative, translateFor } from '@prusa/connect-ui/i18n';

import { APP_NAMESPACE } from '../../i18n';
import { hostOf } from '../wizard/carried-out';
import { ownNameOf } from '../wizard/names';
import type { NetworkCounts, NetworkServer } from './network';

const t = translateFor(APP_NAMESPACE);
const KEY = 'app.fractal.network';

/** The name a person reads. */
export const nameOf = ({
  name,
  relation,
}: Pick<NetworkServer, 'name' | 'relation'>): string => {
  if (name !== '') return name;

  return t(relation === 'above' ? `${KEY}.unnamedAbove` : `${KEY}.unnamedSelf`);
};

/**
 * What the certificate authority of this server is called: the address the
 * other server entered, so both show the fingerprint under one name.
 */
export const authorityNameOf = (link: LinkInstance): string =>
  hostOf(link.procedure?.address ?? '') || ownNameOf(link);

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/** How long ago a moment was, such as "5 minutes ago". */
export const sinceText = (iso: string, now: number): string => {
  // The clock of the server may be a little ahead of this one.
  const past = Math.max(0, now - Date.parse(iso));
  if (past < MINUTE) return formatRelative(0, 'second');
  if (past < HOUR) return formatRelative(-Math.floor(past / MINUTE), 'minute');
  if (past < DAY) return formatRelative(-Math.floor(past / HOUR), 'hour');

  return formatRelative(-Math.floor(past / DAY), 'day');
};

/** How many servers and printers are under a server. */
export const underText = (
  servers: number,
  /** Undefined while the server has reported nothing. */
  printers: number | undefined,
): string =>
  printers === undefined
    ? t(`${KEY}.printers.notKnown`)
    : [
        ...(servers === 0 ? [] : [t(`${KEY}.servers`, { count: servers })]),
        t(`${KEY}.printers`, { count: printers }),
      ].join(' · ');

/** The problems below a server, such as "1 connection lost". */
export const problemsText = ({
  lost,
  waiting,
}: Pick<NetworkCounts, 'lost' | 'waiting'>): string =>
  [
    ...(lost === 0 ? [] : [t(`${KEY}.lost`, { count: lost })]),
    ...(waiting === 0 ? [] : [t(`${KEY}.waiting`, { count: waiting })]),
  ].join(' · ');
