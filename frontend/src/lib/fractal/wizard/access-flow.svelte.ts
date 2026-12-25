// The change of what the server above may do after a join (ADR-20261222-ayn
// rules 20 and 24).
import type { LinkSetup } from '@prusa/connect-ui/data';

import {
  type AccessDraft,
  accessOf,
  accessReady,
  type ParentAccess,
} from './access';
import { accessCarriedOut } from './carried-out';

export class AccessFlow {
  readonly setup: LinkSetup;
  readonly draft: AccessDraft;
  /** What the server above may do now. */
  readonly before: ParentAccess;
  // The settings the last check said the change removes.
  #resets = $state.raw<readonly string[]>([]);

  constructor(setup: LinkSetup) {
    this.setup = setup;
    const now = setup.link?.procedure;
    const access = now?.parent_access ?? 'view';
    this.before = access;
    const draft = $state<AccessDraft>({
      access,
      devices: [...(now?.devices ?? [])],
    });
    this.draft = draft;
  }

  /** Whether the server above can get control of a printer right away. */
  get connected(): boolean {
    return this.setup.link?.uplink?.state === 'connected';
  }

  /** The settings of the link the change removes, by name. */
  get resets(): readonly string[] {
    return this.#resets;
  }

  get canSave(): boolean {
    return !this.setup.busy && accessReady(this.draft);
  }

  /**
   * Checks the choice, then sends the body it checked. True once it holds.
   * A check that names a setting the change removes ends there, so the person
   * reads it and saves again (ADR-20261222-34r rule 35).
   */
  async save(): Promise<boolean> {
    if (!this.canSave) return false;

    const body = accessOf(this.draft);
    const checked = await this.setup.check({ kind: 'access', body });
    if (checked === undefined) return false;

    const shown = this.#resets;
    this.#resets = checked.procedure?.resets ?? [];
    if (this.#resets.some((name) => !shown.includes(name))) return false;

    const before = this.setup.link;
    const answer = await this.setup.run({ kind: 'access', body });

    return (
      answer !== undefined ||
      (this.setup.unanswered && accessCarriedOut(body, before, this.setup.link))
    );
  }
}
