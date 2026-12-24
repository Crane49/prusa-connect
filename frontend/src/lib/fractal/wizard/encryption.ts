// How a person asks for the connection to be encrypted, and the members of the
// request that say it (ADR-20261222-34r rule 19).
import type { LinkAcceptRequest } from '@prusa/connect-ui/data';

export type EncryptionChoice = NonNullable<LinkAcceptRequest['tls']>;

export interface EncryptionDraft {
  /** What the server uses now. Undefined before it accepts or joins. */
  readonly current: EncryptionChoice | undefined;
  choice: EncryptionChoice;
  /** The person said that they accept a connection without encryption. */
  cleartextAccepted: boolean;
  certificate: string;
  key: string;
  authority: string;
}

/** Starts from the encryption the server uses now. */
export const newEncryption = (
  current: EncryptionChoice | undefined,
): EncryptionDraft => ({
  current,
  choice: current ?? 'auto',
  cleartextAccepted: false,
  certificate: '',
  key: '',
  authority: '',
});

const filled = (text: string): boolean => text.trim() !== '';

/**
 * Whether the server keeps what it uses now. It never names its own files, so
 * the paths stay empty until a person enters other ones.
 */
const keeps = (draft: EncryptionDraft): boolean =>
  draft.choice === draft.current &&
  (draft.choice !== 'files' ||
    ![draft.certificate, draft.key, draft.authority].some(filled));

/** Whether the person gave everything their choice needs. */
export const encryptionReady = (draft: EncryptionDraft): boolean => {
  if (keeps(draft)) return true;
  if (draft.choice === 'off') return draft.cleartextAccepted;
  if (draft.choice !== 'files') return true;

  return [draft.certificate, draft.key, draft.authority].every(filled);
};

/** Nothing for an encryption that stays, which the server then keeps. */
export const encryptionOf = (
  draft: EncryptionDraft,
): Pick<LinkAcceptRequest, 'tls' | 'tls_files' | 'accept_cleartext'> => {
  if (keeps(draft)) return {};
  if (draft.choice === 'off') {
    return { tls: 'off', accept_cleartext: draft.cleartextAccepted };
  }
  if (draft.choice === 'auto') return { tls: 'auto' };

  return {
    tls: 'files',
    tls_files: {
      certificate: draft.certificate.trim(),
      key: draft.key.trim(),
      authority: draft.authority.trim(),
    },
  };
};
