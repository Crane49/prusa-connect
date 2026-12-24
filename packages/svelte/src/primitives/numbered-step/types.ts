import type { Snippet } from 'svelte';

export interface NumberedStepProps {
  number: number;
  /** A name for tests and for the screenshots of the guide. */
  part?: string | undefined;
  children: Snippet;
}
