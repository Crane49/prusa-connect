// What the wizard says about a refusal (ADR-20261222-ayn rules 5, 6 and 24).
// The registry of the core speaks to a caller of the API, so its advice names
// members of a request. A person at this page gets the words of the page.
import { type DataFault, NETWORK_FAULT } from '@prusa/connect-ui/data';
import {
  describeFault,
  type FaultText,
  translateFor,
} from '@prusa/connect-ui/i18n';

import { APP_NAMESPACE } from '../../i18n';
import { hostOf } from './carried-out';

const t = translateFor(APP_NAMESPACE);
const KEY = 'app.fractal.network.wizard.fault';

const INVALID = 'core.validation/REQUEST_INVALID';

const ADVICE = {
  'core.internal/LINK_NOT_ANSWERING': 'notAnswering',
  'core.resource/LINK_ADDRESS_UNKNOWN': 'addressUnknown',
  'core.resource/LINK_AUTHORITY_NOT_PRESENTED': 'authorityNotPresented',
  'core.resource/LINK_AUTHORITY_NOT_TRUSTED': 'authorityNotTrusted',
  'core.resource/LINK_CERTIFICATE_MISMATCH': 'certificateMismatch',
  'core.resource/LINK_CHANGED': 'changed',
  'core.resource/LINK_DATA_ELSEWHERE': 'dataElsewhere',
  'core.resource/LINK_DECLARED_IN_FILE': 'declaredInFile',
  'core.resource/LINK_ENCRYPTION_DIFFERS': 'encryptionDiffers',
  'core.resource/LINK_ENCRYPTION_IN_USE': 'encryptionInUse',
  'core.resource/LINK_FOLDER_NOT_WRITABLE': 'folderNotWritable',
  'core.resource/LINK_HAS_PLACE': 'hasPlace',
  'core.resource/LINK_HAS_SERVERS_BELOW': 'hasServersBelow',
  'core.resource/LINK_NOT_FRACTAL': 'notFractal',
  'core.resource/LINK_NOT_JOINED': 'notJoined',
  'core.resource/LINK_NO_ANSWER': 'noAnswer',
  'core.resource/LINK_OTHER_EXISTS': 'otherExists',
  'core.resource/LINK_PORT_REFUSED': 'portRefused',
  'core.resource/LINK_PORT_UNREACHABLE': 'portUnreachable',
  'core.resource/LINK_REQUEST_CHANGED': 'requestChanged',
  'core.resource/LINK_REVOCATIONS_NOT_KEPT': 'revocationsNotKept',
  'core.validation/MODULE_NOT_OFFERED': 'notOffered',
  [INVALID]: 'invalid',
  [NETWORK_FAULT]: 'network',
} as const;

const isKnown = (code: string): code is keyof typeof ADVICE => code in ADVICE;

const adviceOf = (
  { code }: DataFault,
  unanswered: boolean,
): string | undefined => {
  if (unanswered) return 'unanswered';
  if (isKnown(code)) return ADVICE[code];

  // A newer core may refuse for a reason this page has no words for.
  return code.includes('/LINK_') ? 'other' : undefined;
};

// The server the fault is about. A person in the wizard to join has entered an
// address and knows no server above yet.
const addressOf = ({ params }: DataFault): string | undefined =>
  typeof params.address === 'string' && params.address !== ''
    ? hostOf(params.address)
    : undefined;

/**
 * The refusal in the words of the page, with the server's own line under it.
 * `unanswered` says that the server may still carry the operation out, and
 * `above` is what the page calls the other server where the fault names none.
 */
export const setupFaultTextOf = (
  fault: DataFault,
  {
    unanswered = false,
    above = t('app.fractal.network.unnamedAbove'),
  }: { readonly unanswered?: boolean; readonly above?: string } = {},
): FaultText => {
  const described = describeFault(fault);
  const advice = adviceOf(fault, unanswered);
  if (advice === undefined) return described;
  const address = addressOf(fault) ?? above;

  return {
    ...described,
    title: t(`${KEY}.${advice}.title`, { address }),
    detail: fault.message,
    action: t(`${KEY}.${advice}.action`, { address }),
  };
};

/** The member of the request the server refused, such as `address`. */
export const refusedFieldOf = (
  fault: DataFault | undefined,
): string | undefined =>
  fault?.code === INVALID && typeof fault.params.location === 'string'
    ? fault.params.location.replace(/^body\./, '')
    : undefined;

const FIELDS: Readonly<Record<string, string>> = {
  address: 'fault.field.address',
  name: 'join.name',
  messages_port: 'join.ports.title',
  files_port: 'join.ports.title',
  devices: 'printers.label',
  parent_access: 'join.step.access',
  fingerprint: 'fault.field.fingerprint',
  tls: 'encryption.title',
  accept_cleartext: 'encryption.title',
  tls_files: 'encryption.files',
  'tls_files.certificate': 'encryption.files.certificate',
  'tls_files.key': 'encryption.files.key',
  'tls_files.authority': 'encryption.files.authority',
};

/** What the page calls a member of the request. */
export const fieldLabelOf = (field: string): string => {
  const key = FIELDS[field.replace(/\[\d+\]$/, '')];

  return key === undefined ? field : t(`app.fractal.network.wizard.${key}`);
};
