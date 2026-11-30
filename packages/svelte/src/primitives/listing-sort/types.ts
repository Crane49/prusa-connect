import type { Sort } from '../listing-state/types';

export interface ListingSortChoice {
  field: string;
  label: string;
  /** The direction a field picked from the menu starts in. */
  order: Sort['order'];
}

export interface ListingSortProps {
  choices: readonly ListingSortChoice[];
  /** A field no choice names leaves the menu empty and draws no directions. */
  field: string | undefined;
  order: Sort['order'];
  onSort: (field: string, order: Sort['order']) => void;
}
