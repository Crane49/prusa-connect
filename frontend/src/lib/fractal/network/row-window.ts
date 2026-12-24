// Which rows of a long list are in the DOM (svelte-testing.md: only the rows
// on screen). A row may wrap, so each one has a height of its own.

export interface RowWindow {
  /** The indexes to draw, in the order of the list. */
  readonly rows: readonly {
    readonly at: number;
    /** The height of the rows left out right before this one. */
    readonly skipped: number;
  }[];
  /** The height of the rows left out at the end. */
  readonly rest: number;
}

// Rows drawn beyond each edge, in pixels, so a scroll meets no blank space.
const OVERSCAN = 240;

/** The part of a scrolled drawing worth having in the DOM, in its own units. */
export const bandOf = ({
  total,
  scrollTop,
  viewport,
}: {
  readonly total: number;
  readonly scrollTop: number;
  readonly viewport: number;
}): { readonly from: number; readonly to: number } => ({
  // A drawing that got shorter is scrolled past its end until the browser says
  // so.
  from: Math.min(scrollTop, Math.max(0, total - viewport)) - OVERSCAN,
  to: Math.max(0, scrollTop) + viewport + OVERSCAN,
});

/**
 * The rows near the visible part. `pinned` is always among them: a row that
 * leaves the DOM takes the focus with it.
 */
export const rowWindowOf = ({
  heights,
  scrollTop,
  viewport,
  pinned,
}: {
  readonly heights: readonly number[];
  readonly scrollTop: number;
  readonly viewport: number;
  readonly pinned: number;
}): RowWindow => {
  const total = heights.reduce((sum, height) => sum + height, 0);
  const { from, to } = bandOf({ total, scrollTop, viewport });

  const rows: { at: number; skipped: number }[] = [];
  let top = 0;
  let skipped = 0;
  heights.forEach((height, at) => {
    if (at === pinned || (top + height > from && top < to)) {
      rows.push({ at, skipped });
      skipped = 0;
    } else {
      skipped += height;
    }
    top += height;
  });

  return { rows, rest: skipped };
};
