import type { Snippet } from 'svelte';
import type { ClassValue } from 'svelte/elements';

import type { FaultText } from '../../i18n';

export interface FaultAlertProps {
  /** Nothing is drawn when the caller holds no refusal. */
  fault?: FaultText | undefined;
  /** The values the advice points at, drawn under it. */
  children?: Snippet;
  /**
   * Puts the server's own line, the code and the trace under a closed
   * Details section, for a page that says what to do in its own words.
   */
  folded?: boolean | undefined;
  /** Buttons drawn last inside the alert, such as a retry or a dismiss. */
  actions?: Snippet;
  class?: ClassValue | undefined;
}
