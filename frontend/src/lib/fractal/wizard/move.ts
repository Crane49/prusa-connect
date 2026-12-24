import { tick } from 'svelte';

/**
 * Does what a person asked for, and takes the focus to the heading when that
 * opened another step (svelte-5.md, focus on a change of view). `StepWizard`
 * does it for a step that opens by itself.
 */
export const moveStep = async (
  wizard: {
    readonly step: () => string;
    readonly heading: () => HTMLElement | undefined;
  },
  act: () => void | Promise<void>,
): Promise<void> => {
  const from = wizard.step();
  await act();
  if (wizard.step() === from) return;
  await tick();
  wizard.heading()?.focus();
};
