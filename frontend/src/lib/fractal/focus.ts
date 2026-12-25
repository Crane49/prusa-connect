// Where the keyboard focus goes when the control that had it is gone
// (svelte-5.md, focus management).
import { tick } from 'svelte';

const CLOSED_DIALOG = '[role="alertdialog"][data-state="closed"]';

/** Whether the keyboard can do nothing with an element any more. */
export const isGone = (element: Element | null): boolean =>
  element === null ||
  element === document.body ||
  !element.isConnected ||
  element.matches(':disabled') ||
  element.closest(`[inert], ${CLOSED_DIALOG}`) !== null;

/**
 * Focuses what `find` answers once the page is drawn, unless a person moved
 * on to something else meanwhile.
 */
export const restoreFocus = async (
  find: () => HTMLElement | null | undefined,
): Promise<void> => {
  await tick();
  if (isGone(document.activeElement)) find()?.focus();
};

/** The part of the app shell that holds the page. */
export const mainOf = (): HTMLElement | null => document.querySelector('main');
