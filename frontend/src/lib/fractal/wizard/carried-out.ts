// Whether the reading of a link shows an operation the server never answered.
// The server finishes an operation whose answer got lost, so the reading is
// the only thing that says how it went.
import type {
  LinkAcceptRequest,
  LinkAccessRequest,
  LinkInstance,
  LinkJoinRequest,
} from '@prusa/connect-ui/data';

/** The host of an address, without its scheme and its port. */
export const hostOf = (address: string): string => {
  const bare = address.replace(/^[a-z][a-z+-]*:\/\//i, '');
  const port = /^(\[.+\]|[^:]+):\d+$/.exec(bare);

  return port?.[1] ?? bare;
};

/**
 * What a person entered as the address of a server. The one in their hand is
 * often that of its web page, which has a port the servers do not use.
 */
export const enteredHostOf = (address: string): string =>
  /^https?:\/\//i.test(address.trim())
    ? hostOf(address.trim().replace(/^(https?:\/\/[^/?#]*).*$/i, '$1'))
    : address.trim().replace(/\/+$/, '');

const sameHost = (a: string, b: string): boolean =>
  hostOf(a).toLowerCase() === hostOf(b).toLowerCase();

const accepts = (
  link: LinkInstance | undefined,
  { address, ask_first: askFirst }: LinkAcceptRequest,
): boolean =>
  link?.accepting === true &&
  link.procedure?.address !== undefined &&
  sameHost(link.procedure.address, address) &&
  (askFirst === undefined ||
    link.enrolment === undefined ||
    (link.enrolment !== 'inherit') === askFirst);

const isUnder = (
  link: LinkInstance | undefined,
  { address, name, parent_access: access }: LinkJoinRequest,
): boolean => {
  const { step, parent_access: given } = link?.procedure ?? {};

  return (
    step !== undefined &&
    step !== 'not_configured' &&
    given === access &&
    link?.node_id === name &&
    link.uplink?.address !== undefined &&
    sameHost(link.uplink.address, address)
  );
};

const sameSet = (a: readonly string[], b: readonly string[]): boolean =>
  a.length === b.length && a.every((one) => b.includes(one));

const allows = (
  link: LinkInstance | undefined,
  { parent_access: access, devices }: LinkAccessRequest,
): boolean =>
  link?.procedure?.parent_access === access &&
  sameSet(link.procedure.devices ?? [], devices ?? []);

/**
 * True when `now` is what the request asks for and `before` was not. A server
 * that was like that already does not show whether the rest was carried out.
 */
const appeared =
  <Request>(
    matches: (link: LinkInstance | undefined, request: Request) => boolean,
  ) =>
  (
    request: Request | undefined,
    before: LinkInstance | undefined,
    now: LinkInstance | undefined,
  ): boolean =>
    request !== undefined && matches(now, request) && !matches(before, request);

export const acceptCarriedOut = appeared(accepts);
export const joinCarriedOut = appeared(isUnder);
export const accessCarriedOut = appeared(allows);
