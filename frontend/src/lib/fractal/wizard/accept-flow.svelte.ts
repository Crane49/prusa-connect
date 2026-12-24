// The steps of the wizard that lets other servers connect under this one
// (ADR-20261222-ayn rules 24 and 25).
import {
  type LinkAcceptRequest,
  type LinkInstance,
  type LinkNode,
  type LinkProcedure,
  type LinkSetup,
  nodeStateOf,
  serversBelow,
} from '@prusa/connect-ui/data';
import { isOwnAddress } from '@prusa/connect-ui/domain';

import { acceptCarriedOut, enteredHostOf, hostOf } from './carried-out';
import {
  type EncryptionDraft,
  encryptionOf,
  encryptionReady,
  newEncryption,
} from './encryption';
import {
  encryptionFrom,
  KeptDraft,
  textOf,
  type WizardStart,
} from './kept-draft';

export const ACCEPT_STEPS = ['server', 'check', 'connect', 'approve'] as const;
export type AcceptStep = (typeof ACCEPT_STEPS)[number];

export interface AcceptDraft {
  address: string;
  encryption: EncryptionDraft;
}

export class AcceptFlow {
  readonly setup: LinkSetup;

  readonly #pageHost: string;
  readonly #kept: KeptDraft;
  // Whether a reload left the step after the check, until it is open again.
  #resumes = $state(false);
  #draft = $state<AcceptDraft>({
    address: '',
    encryption: newEncryption(undefined),
  });
  #step = $state<AcceptStep>('server');
  // Built once for the dry run. The real call and the texts after it read this
  // one, so the server does what the person saw checked.
  #request = $state.raw<LinkAcceptRequest | undefined>(undefined);
  // What the dry run said it would install.
  #install = $state.raw<LinkProcedure['install']>(undefined);
  // The link right before the real call.
  #before = $state.raw<LinkInstance | undefined>(undefined);
  // The servers that were let in before the wizard opened.
  readonly #known: readonly string[];
  // The servers below when the person last chose a step. Only another one opens
  // the last step by itself, so a step chosen by hand stays open.
  #seen: readonly string[] = $state.raw([]);

  /** `pageHost` is the host this page was opened at. */
  constructor(
    setup: LinkSetup,
    pageHost: string,
    { change = false, storage = null }: WizardStart = {},
  ) {
    this.setup = setup;
    this.#pageHost = pageHost;
    this.#draft = this.#newDraft();
    this.#kept = new KeptDraft('accept', storage);
    const kept = this.#kept.read();
    if (kept !== undefined) {
      const { address, encryption } = this.#draft;
      this.#draft = {
        address: textOf(kept.address, address),
        encryption: encryptionFrom(kept.encryption, encryption),
      };
    }
    this.#resumes = kept?.step === 'check';
    this.#known = this.#below
      .filter(({ admission }) => admission === 'admitted')
      .map(({ id }) => id);
    this.#seen = this.#known;
    // A server that is set up has the values to hand out, so it shows them.
    if (!change && kept === undefined && this.#isSetUp) {
      this.#step = 'connect';
    }
  }

  get draft(): AcceptDraft {
    return this.#draft;
  }

  get step(): AcceptStep {
    const step =
      this.#step === 'check' && this.#carriedOut ? 'connect' : this.#step;

    return step === 'connect' &&
      [...this.waiting, ...this.arrived].some(
        ({ id }) => !this.#seen.includes(id),
      )
      ? 'approve'
      : step;
  }

  /** The servers that wait for approval. */
  get waiting(): readonly LinkNode[] {
    return this.#below.filter((node) => nodeStateOf(node) === 'waiting');
  }

  /** The servers that were let in since the wizard opened. */
  get arrived(): readonly LinkNode[] {
    return this.#below.filter(
      ({ id, admission }) =>
        admission === 'admitted' && !this.#known.includes(id),
    );
  }

  /** Whether any server may connect to this one already. */
  get hasServers(): boolean {
    return this.#below.some(({ admission }) => admission === 'admitted');
  }

  /** What the server checked, and what the real call sends. */
  get request(): LinkAcceptRequest | undefined {
    return this.#request;
  }

  /** The address the other servers use, as they enter it. */
  get address(): string {
    const address =
      this.setup.link?.procedure?.address ?? this.#request?.address ?? '';

    return hostOf(address);
  }

  /** Whether the request replaces an encryption the server has. */
  get replacesEncryption(): boolean {
    return (
      this.#draft.encryption.current !== undefined &&
      this.#request?.tls !== undefined
    );
  }

  /** The extension the operation installs, with everything it asks for. */
  get install(): LinkProcedure['install'] {
    return this.#install;
  }

  /** Whether the operation also installs the extension. */
  get installs(): boolean {
    return this.setup.link === undefined;
  }

  /**
   * Whether a new server waits for a person. Undefined while the link does
   * not run and so does not say.
   */
  get asksFirst(): boolean | undefined {
    const enrolment = this.setup.link?.enrolment;
    if (enrolment !== undefined) return enrolment !== 'inherit';

    return this.#request?.ask_first;
  }

  get canContinue(): boolean {
    return (
      this.step !== 'server' ||
      (this.#draft.address.trim() !== '' &&
        encryptionReady(this.#draft.encryption))
    );
  }

  async next(): Promise<void> {
    if (!this.canContinue || this.setup.busy) return;

    switch (this.step) {
      case 'server':
        await this.#check();

        return;
      case 'check':
        await this.#save();

        return;
      case 'connect':
        this.#open('approve');

        return;
      case 'approve':
    }
  }

  /** Checks again what a reload left at the step after the check. */
  async resume(): Promise<void> {
    if (!this.#resumes) return;
    await this.next();
    this.#resumes = false;
  }

  /** Keeps the draft while nothing was sent. Reads all it writes. */
  keep(): void {
    const { address, encryption } = this.#draft;
    const { step } = this;
    // A second reload may come before the wizard is back at its step.
    if (this.#resumes) return;
    if (
      (step === 'server' || step === 'check') &&
      !this.setup.running &&
      !this.setup.unanswered
    ) {
      this.#kept.write({ step, address, encryption });
    } else {
      this.#kept.forget();
    }
  }

  /**
   * Ends the wizard with its page. A server that is set up opens on what it
   * hands out the next time, and not on a change nobody finished.
   */
  close(): void {
    this.setup.dismiss();
    if (this.#isSetUp) this.#kept.forget();
  }

  back(): void {
    if (this.setup.running) return;
    this.setup.dismiss();
    this.#open(this.step === 'approve' ? 'connect' : 'server');
  }

  /** Keeps the last step open once no server waits any more. */
  stay(): void {
    this.#step = 'approve';
  }

  /** Goes to the first step of a server that is set up already. */
  change(): void {
    this.setup.dismiss();
    this.#draft = this.#newDraft();
    this.#open('server');
  }

  get #isSetUp(): boolean {
    return this.setup.link?.procedure?.address !== undefined;
  }

  get #below(): readonly LinkNode[] {
    const { link } = this.setup;

    return link === undefined ? [] : serversBelow(link);
  }

  get #carriedOut(): boolean {
    return (
      this.setup.unanswered &&
      acceptCarriedOut(this.#request, this.#before, this.setup.link)
    );
  }

  #open(step: AcceptStep): void {
    this.#seen = this.#below.map(({ id }) => id);
    this.#step = step;
  }

  async #check(): Promise<void> {
    // The servers below enter no port here either.
    this.#draft.address = hostOf(enteredHostOf(this.#draft.address));
    const request = this.#requestOf();
    this.#request = request;
    const answer = await this.setup.check({ kind: 'accept', body: request });
    if (answer === undefined) return;
    this.#install = answer.procedure?.install;
    this.#open('check');
  }

  async #save(): Promise<void> {
    if (this.#request === undefined) return;
    this.#before = this.setup.link;
    const answer = await this.setup.run({
      kind: 'accept',
      body: this.#request,
    });
    if (answer !== undefined) this.#step = 'connect';
  }

  #newDraft(): AcceptDraft {
    const now = this.setup.link?.procedure;
    const offered = isOwnAddress(this.#pageHost) ? '' : this.#pageHost;

    return {
      address: now?.address === undefined ? offered : hostOf(now.address),
      encryption: newEncryption(now?.tls),
    };
  }

  #requestOf(): LinkAcceptRequest {
    const { address, encryption } = this.#draft;

    return {
      address: address.trim(),
      // A server that is set up keeps what somebody chose over the API.
      ...(this.#isSetUp ? {} : { ask_first: true }),
      ...encryptionOf(encryption),
    };
  }
}
