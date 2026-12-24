import type { Component } from 'svelte';

export interface ChoiceOption<Value extends string> {
  value: Value;
  title: string;
  /** One sentence under the title. */
  note?: string | undefined;
  icon?: Component<{ class?: string; 'aria-hidden'?: 'true' }>;
  /** A word beside the title, such as `Recommended`. */
  badge?: string | undefined;
}

export interface ChoiceCardsProps<Value extends string> {
  /** The question the cards answer, for a screen reader. */
  label: string;
  /** Undefined while the person has picked none. */
  value: Value | undefined;
  options: readonly ChoiceOption<Value>[];
  onchange: (value: Value) => void;
}
