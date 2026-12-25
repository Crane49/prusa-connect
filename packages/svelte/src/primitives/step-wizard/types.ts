import type { Snippet } from 'svelte';

import type { StepListStep } from '../step-list/types';

export interface StepWizardProps {
  /** The name of the list of steps, for a screen reader. */
  label: string;
  steps: readonly StepListStep[];
  /** The id of the open step. */
  current: string;
  /** The last step is reached, so every step is drawn as done. */
  finished?: boolean | undefined;
  /** The heading of the open step. */
  title: string;
  /** One sentence under the heading. */
  lead?: string | undefined;
  /**
   * The heading of the open step. The caller focuses it after the person
   * moved to another step. When a step opens by itself, the wizard focuses it
   * if the focus was inside.
   */
  heading?: HTMLElement | undefined;
  /** Draws the Back button. */
  onback?: (() => void) | undefined;
  backDisabled?: boolean | undefined;
  /** What the footer has at its start while there is no Back button. */
  leading?: Snippet | undefined;
  /** The primary button of the step, at the end of the footer. */
  actions?: Snippet | undefined;
  /** A card above the step that is not part of it. */
  before?: Snippet | undefined;
  children: Snippet;
}
