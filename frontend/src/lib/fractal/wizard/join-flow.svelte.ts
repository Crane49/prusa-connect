// The steps of the wizard that connects this server under another one
// (ADR-20261222-ayn rules 24, 26 and 27).
import type {
  LinkInstance,
  LinkJoinRequest,
  LinkProcedure,
  LinkSetup,
} from '@prusa/connect-ui/data';

import { type AccessDraft, accessOf, accessReady } from './access';
import { enteredHostOf, hostOf, joinCarriedOut } from './carried-out';
import {
  type EncryptionChoice,
  type EncryptionDraft,
  encryptionOf,
  encryptionReady,
  newEncryption,
} from './encryption';
import {
  encryptionFrom,
  KeptDraft,
  oneOf,
  textOf,
  type WizardStart,
} from './kept-draft';
import { leaveNetwork } from './leave';
import { portOf } from './ports';
import { nameFaultOf } from './server-name';

export const JOIN_STEPS = [
  'server',
  'fingerprint',
  'access',
  'approval',
  'connected',
] as const;
export type JoinStep = (typeof JOIN_STEPS)[number];

/** The ports of the server above that a person can enter. */
export const JOIN_PORTS = ['messages', 'files'] as const;
export type JoinPort = (typeof JOIN_PORTS)[number];

export interface JoinDraft extends AccessDraft {
  address: string;
  name: string;
  /** As they were entered. Sent once the wizard asked for them. */
  ports: Record<JoinPort, string>;
  encryption: EncryptionDraft;
  /** The person gives up the place this server has. */
  placeGivenUp: boolean;
  /** What the person said about the two fingerprints. */
  fingerprints: 'same' | 'differ' | undefined;
}

type ProcedureStep = LinkProcedure['step'];

const HAS_PLACE = 'core.resource/LINK_HAS_PLACE';
const NOT_TRUSTED = 'core.resource/LINK_AUTHORITY_NOT_TRUSTED';
const PORT_UNREACHABLE = 'core.resource/LINK_PORT_UNREACHABLE';

// A request that is on its way. The wizard comes back to it after a reload.
const ASKING: readonly (ProcedureStep | undefined)[] = [
  'joining',
  'waiting_for_approval',
  'refused',
  'unreachable',
];

export class JoinFlow {
  readonly setup: LinkSetup;
  readonly draft: JoinDraft;

  #step = $state<JoinStep>('server');
  #asksPorts = $state(false);
  #place = $state<string | undefined>(undefined);
  #fingerprint = $state<string | undefined>(undefined);
  // The body of the last dry run. The real call and the texts after it read
  // this one, so the server does what the person saw checked.
  #request = $state.raw<LinkJoinRequest | undefined>(undefined);
  // What the dry run said it would install.
  #install = $state.raw<LinkProcedure['install']>(undefined);
  // The settings the dry run said the join removes.
  #resets = $state.raw<readonly string[]>([]);
  #sent = $state(false);
  // The link right before the real call.
  #before = $state.raw<LinkInstance | undefined>(undefined);
  readonly #kept: KeptDraft;
  // Where a reload left the wizard, until it is back there.
  #resumes = $state.raw<
    | { readonly step: JoinStep; readonly fingerprint: string | undefined }
    | undefined
  >(undefined);

  constructor(
    setup: LinkSetup,
    { change = false, storage = null }: WizardStart = {},
  ) {
    this.setup = setup;
    this.#kept = new KeptDraft('join', storage);
    const kept = this.#kept.read();
    const link = setup.link;
    const now = link?.procedure;
    const asking = ASKING.includes(now?.step);
    const start: JoinDraft = {
      address: asking ? hostOf(link?.uplink?.address ?? '') : '',
      name: link?.node_id ?? '',
      // The ones the core asks when a request names none.
      ports: { messages: '7422', files: '8443' },
      encryption: newEncryption(now?.tls),
      placeGivenUp: false,
      fingerprints: undefined,
      access: (asking ? now?.parent_access : undefined) ?? 'view',
      devices: asking ? [...(now?.devices ?? [])] : [],
    };
    const draft = $state<JoinDraft>(
      kept === undefined
        ? start
        : {
            ...start,
            address: textOf(kept.address, start.address),
            name: textOf(kept.name, start.name),
            ports: {
              messages: textOf(kept.messages, start.ports.messages),
              files: textOf(kept.files, start.ports.files),
            },
            encryption: encryptionFrom(kept.encryption, start.encryption),
            access: oneOf(
              kept.access,
              ['view', 'all', 'selected'],
              start.access,
            ),
            devices: Array.isArray(kept.devices)
              ? kept.devices.filter((one) => typeof one === 'string')
              : start.devices,
          },
    );
    this.draft = draft;
    this.#asksPorts = kept?.asksPorts === true;
    const step = oneOf(kept?.step, ['fingerprint', 'access'], undefined);
    this.#resumes =
      step === undefined
        ? undefined
        : { step, fingerprint: textOf(kept?.same, '') || undefined };
    this.#sent = asking && !change && kept === undefined;
  }

  get step(): JoinStep {
    if (this.outcome === undefined) return this.#step;

    return this.outcome === 'connected' ? 'connected' : 'approval';
  }

  /** Whether a port of the server above did not work, so a person may enter it. */
  get asksPorts(): boolean {
    return this.#asksPorts || this.failedPort !== undefined;
  }

  /** The port the last check could not reach. */
  get failedPort(): JoinPort | undefined {
    const { fault } = this.setup;

    return fault?.code === PORT_UNREACHABLE
      ? JOIN_PORTS.find((name) => name === fault.params.port)
      : undefined;
  }

  /** The place this server has now, once the server asked to give it up. */
  get place(): string | undefined {
    return this.#place;
  }

  /** The fingerprint the server above presents. */
  get fingerprint(): string | undefined {
    return this.#fingerprint;
  }

  /**
   * How the connection is encrypted when that leaves nothing to compare: own
   * certificates and no encryption trust no authority a person has to check.
   */
  get uncompared(): Exclude<EncryptionChoice, 'auto'> | undefined {
    const { choice } = this.draft.encryption;

    return choice === 'auto' ? undefined : choice;
  }

  /** The extension the operation installs, with everything it asks for. */
  get install(): LinkProcedure['install'] {
    return this.#install;
  }

  /** The settings of the link the join removes, by name. */
  get resets(): readonly string[] {
    return this.#resets;
  }

  /** Whether the operation also installs the extension. */
  get installs(): boolean {
    return this.link === undefined;
  }

  /** Where the link is after the request. Undefined while there is none. */
  get outcome(): Exclude<ProcedureStep, 'not_configured'> | undefined {
    if (!this.#sent && !this.#carriedOut) return undefined;
    const step = this.link?.procedure?.step ?? 'joining';

    return step === 'not_configured' ? undefined : step;
  }

  get link(): LinkInstance | undefined {
    return this.setup.link;
  }

  /** The address of the server above, as a person enters it. */
  get address(): string {
    const { address } = this.link?.uplink ?? {};
    if (this.outcome !== undefined && address !== undefined) {
      return hostOf(address);
    }

    return hostOf(this.#request?.address ?? this.draft.address.trim());
  }

  /** What the server above may do once it approved this one. */
  get access(): AccessDraft['access'] {
    return (
      this.link?.procedure?.parent_access ??
      this.#request?.parent_access ??
      'view'
    );
  }

  get canContinue(): boolean {
    const { draft } = this;
    switch (this.step) {
      case 'server':
        return (
          draft.address.trim() !== '' &&
          nameFaultOf(draft.name.trim()) === undefined &&
          (!this.#asksPorts ||
            JOIN_PORTS.every((name) => portOf(draft.ports[name]))) &&
          encryptionReady(draft.encryption)
        );
      case 'fingerprint':
        return (
          this.uncompared !== undefined ||
          (this.#fingerprint !== undefined && draft.fingerprints === 'same')
        );
      case 'access':
        return (
          accessReady(draft) &&
          (this.#place === undefined || draft.placeGivenUp)
        );
      case 'approval':
      case 'connected':
        return false;
    }
  }

  async next(): Promise<void> {
    if (!this.canContinue || this.setup.busy) return;

    switch (this.step) {
      case 'server':
        await this.#look();

        return;
      case 'fingerprint':
        this.setup.dismiss();
        this.#step = 'access';

        return;
      case 'access':
        await this.#join();

        return;
      case 'approval':
      case 'connected':
    }
  }

  /**
   * Checks again what a reload left at a later step. The answer about the
   * fingerprints counts only while the other server shows the same one.
   */
  async resume(): Promise<void> {
    const resumes = this.#resumes;
    if (resumes === undefined) return;
    if (this.canContinue) await this.#look();
    this.#resumes = undefined;
    if (this.#step !== 'fingerprint') return;
    if (
      resumes.fingerprint !== undefined &&
      resumes.fingerprint === this.#fingerprint
    ) {
      this.draft.fingerprints = 'same';
    }
    if (resumes.step === 'access' && this.canContinue) this.#step = 'access';
  }

  /** Keeps the draft while nothing was sent. Reads all it writes. */
  keep(): void {
    const { draft, step } = this;
    const { address, name, ports, encryption, access, devices } = draft;
    if (
      this.outcome !== undefined ||
      this.setup.running ||
      this.setup.unanswered
    ) {
      this.#kept.forget();

      return;
    }
    // A second reload may come before the wizard is back at its step.
    if (this.#resumes !== undefined) return;
    this.#kept.write({
      step,
      address,
      name,
      ...ports,
      encryption,
      access,
      devices,
      asksPorts: this.asksPorts,
      ...(draft.fingerprints === 'same' ? { same: this.#fingerprint } : {}),
    });
  }

  /**
   * Ends the wizard with its page. A server that is connected or asks shows
   * that the next time, and not a change nobody finished.
   */
  close(): void {
    this.setup.dismiss();
    if ((this.link?.procedure?.step ?? 'not_configured') !== 'not_configured') {
      this.#kept.forget();
    }
  }

  back(): void {
    if (this.setup.running) return;
    this.setup.dismiss();
    this.#step = this.#step === 'access' ? 'fingerprint' : 'server';
  }

  /** Goes back to the first step after a request that did not work out. */
  restart(): void {
    this.#sent = false;
    this.setup.dismiss();
    this.#step = 'server';
  }

  /** Takes the request back. True once this server stopped asking. */
  async cancel(): Promise<boolean> {
    if ((await this.setup.check({ kind: 'leave' })) === undefined) return false;

    return leaveNetwork(this.setup);
  }

  get #carriedOut(): boolean {
    return (
      this.setup.unanswered &&
      joinCarriedOut(this.#request, this.#before, this.link)
    );
  }

  // Keeps the body it checks, and asks for the ports once one of them failed.
  async #check(
    over: Partial<LinkJoinRequest> = {},
  ): Promise<LinkInstance | undefined> {
    const { draft } = this;
    const request: LinkJoinRequest = {
      address: draft.address.trim(),
      name: draft.name.trim(),
      ...encryptionOf(draft.encryption),
      ...(this.#asksPorts
        ? {
            messages_port: Number(draft.ports.messages),
            files_port: Number(draft.ports.files),
          }
        : {}),
      ...over,
    };
    this.#request = request;

    const answer = await this.setup.check({ kind: 'join', body: request });
    if (this.setup.fault?.code === PORT_UNREACHABLE) this.#asksPorts = true;

    return answer;
  }

  // Asks what is at the address. What a person said before belongs to the
  // answer before this one.
  async #look(): Promise<void> {
    this.draft.address = enteredHostOf(this.draft.address);
    this.#fingerprint = undefined;
    this.draft.fingerprints = undefined;
    this.#place = undefined;
    this.draft.placeGivenUp = false;

    let answer = await this.#check();
    // A dry run changes nothing. The person gives the place up at the step
    // that sends the request.
    if (answer === undefined && this.#learnPlace()) {
      answer = await this.#check({ replace_place: true });
    }
    if (answer === undefined) return;

    this.#fingerprint = answer.procedure?.parent_fingerprint;
    this.#install = answer.procedure?.install;
    this.#resets = answer.procedure?.resets ?? [];
    this.#step = 'fingerprint';
  }

  // Whether the last check was refused for a place the page did not know of.
  #learnPlace(): boolean {
    const { fault } = this.setup;
    if (fault?.code !== HAS_PLACE || this.#place !== undefined) return false;
    this.#place = String(fault.params.place ?? '');

    return true;
  }

  async #join(): Promise<void> {
    const { draft } = this;
    const checked = await this.#check({
      ...accessOf(draft),
      ...(draft.placeGivenUp ? { replace_place: true } : {}),
      ...(this.#fingerprint === undefined
        ? {}
        : { fingerprint: this.#fingerprint }),
    });
    if (checked !== undefined && this.#request !== undefined) {
      this.#before = this.link;
      this.#sent =
        (await this.setup.run({ kind: 'join', body: this.#request })) !==
        undefined;
    }

    // This server got a place after the check of the address.
    if (this.#learnPlace()) this.setup.dismiss();
    // Another authority answers now than the one the person compared.
    const { fault } = this.setup;
    if (fault?.code === NOT_TRUSTED && this.#fingerprint !== undefined) {
      this.#fingerprint = String(fault.params.found ?? '');
      draft.fingerprints = undefined;
      this.#step = 'fingerprint';
    }
    // The ports are entered beside the address.
    if (fault?.code === PORT_UNREACHABLE) this.#step = 'server';
  }
}
