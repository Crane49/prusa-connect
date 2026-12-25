import type { LinkProcedure } from '@prusa/connect-ui/data';

/**
 * The fingerprint this server hands out, and the other server shows. Own
 * certificates and no encryption leave nothing to compare.
 */
export const handedOutOf = (
  procedure: LinkProcedure | undefined,
): string | undefined =>
  (procedure?.tls ?? 'auto') === 'auto'
    ? procedure?.authority_fingerprint
    : undefined;

/**
 * A fingerprint in the groups a person compares it by: the bytes of one
 * written with colons, and blocks of four of any other.
 */
export const fingerprintGroupsOf = (fingerprint: string): readonly string[] =>
  fingerprint.includes(':')
    ? fingerprint.split(':')
    : (fingerprint.match(/.{1,4}/gu) ?? []);
