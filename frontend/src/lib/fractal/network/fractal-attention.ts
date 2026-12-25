// The entry of the Fractal page in the main menu, and what its count says
// (ADR-20261222-ayn rules 2 and 28). It is read from the state of the link and
// the list of servers further below, so it is right after a reload.
import type { LinkAccess, LinkInstance } from '@prusa/connect-ui/data';
import { translateFor } from '@prusa/connect-ui/i18n';
import type { NavCount } from '@prusa/connect-ui/slots';

import { APP_NAMESPACE } from '../../i18n';
import { type NodeReading, problemsOf } from './network';

const t = translateFor(APP_NAMESPACE);

export interface FractalEntry {
  /** Undefined while no connection needs a person. */
  readonly count: NavCount | undefined;
}

/** Undefined for a person who may not see the page. */
export const fractalEntryOf = (
  {
    access,
    items,
    current,
  }: {
    readonly access: LinkAccess;
    readonly items: readonly LinkInstance[];
    readonly current: LinkInstance | undefined;
  },
  nodes: NodeReading | undefined,
): FractalEntry | undefined => {
  if (!access.configure && items.length === 0) return undefined;

  const { waiting, lost, refused } = problemsOf(current, nodes);
  const value = waiting + lost + refused;

  return {
    count:
      value === 0
        ? undefined
        : {
            value,
            label: t('app.fractal.network.attention', { count: value }),
            // The colours the page itself gives the two.
            tone: lost + refused > 0 ? 'destructive' : 'warning',
          },
  };
};
