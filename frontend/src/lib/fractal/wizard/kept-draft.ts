// What a person entered in a wizard of the Fractal page, kept for a reload in
// the storage of the tab. It holds no secret: a certificate is a path on the
// server, and a fingerprint is what both servers show.
import {
  forgetRemembered,
  readRemembered,
  type RememberedStorage,
  writeRemembered,
} from '@prusa/connect-ui';

import type { EncryptionDraft } from './encryption';

/** How a page opens a wizard. */
export interface WizardStart {
  /** Starts at the first step of what is set up already, to change it. */
  readonly change?: boolean;
  /** Where the draft waits for a reload. Kept nowhere without it. */
  readonly storage?: RememberedStorage | null;
}

type Fields = Readonly<Record<string, unknown>>;

const fieldsOf = (value: unknown): Fields | undefined =>
  typeof value === 'object' && value !== null
    ? // Every member is checked where it is read (typescript.md).
      (value as Fields)
    : undefined;

/** The text of a member, else what the wizard starts with. */
export const textOf = (value: unknown, start: string): string =>
  typeof value === 'string' ? value : start;

/** One of the values a member may have, else what the wizard starts with. */
export const oneOf = <T extends string, S>(
  value: unknown,
  all: readonly T[],
  start: S,
): T | S => all.find((one) => one === value) ?? start;

/** The encryption a person chose, over what the server uses now. */
export const encryptionFrom = (
  value: unknown,
  start: EncryptionDraft,
): EncryptionDraft => {
  const kept = fieldsOf(value) ?? {};

  return {
    current: start.current,
    choice: oneOf(kept.choice, ['auto', 'files', 'off'], start.choice),
    cleartextAccepted: kept.cleartextAccepted === true,
    certificate: textOf(kept.certificate, ''),
    key: textOf(kept.key, ''),
    authority: textOf(kept.authority, ''),
  };
};

/** The one draft of a wizard. */
export class KeptDraft {
  readonly #storage: RememberedStorage | null;
  readonly #key: string;

  constructor(name: 'accept' | 'join', storage: RememberedStorage | null) {
    this.#key = `pcl.fractal.${name}`;
    this.#storage = storage;
  }

  read(): Fields | undefined {
    try {
      const raw: unknown = JSON.parse(
        readRemembered(this.#storage, this.#key) ?? 'null',
      );

      return fieldsOf(raw);
    } catch {
      return undefined;
    }
  }

  write(draft: Fields): void {
    writeRemembered(this.#storage, this.#key, JSON.stringify(draft));
  }

  forget(): void {
    forgetRemembered(this.#storage, this.#key);
  }
}
