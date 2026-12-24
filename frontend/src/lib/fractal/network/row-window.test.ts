import { describe, expect, it } from 'vitest';

import { rowWindowOf } from './row-window';

const HUNDRED = Array.from({ length: 100 }, () => 50);
const drawn = (over: Partial<Parameters<typeof rowWindowOf>[0]> = {}) => {
  const { rows, rest } = rowWindowOf({
    heights: HUNDRED,
    scrollTop: 0,
    viewport: 400,
    pinned: 0,
    ...over,
  });

  return { at: rows.map((row) => row.at), rows, rest };
};

describe('rowWindowOf', () => {
  it('draws the visible rows and a few after them', () => {
    const { at, rest } = drawn();

    // 400 pixels on screen and 240 beyond them.
    expect(at).toEqual(Array.from({ length: 13 }, (_, one) => one));
    expect(rest).toBe(87 * 50);
  });

  it('keeps the pinned row, and the height of what is left out around it', () => {
    const { rows, rest } = drawn({ scrollTop: 2000 });

    expect(rows[0]).toEqual({ at: 0, skipped: 0 });
    // The first row that reaches past 2000 - 240.
    expect(rows[1]).toEqual({ at: 35, skipped: 34 * 50 });
    expect(rows.at(-1)?.at).toBe(52);
    expect(rest).toBe(47 * 50);
  });

  it('draws the last rows for a list that got shorter', () => {
    expect(drawn({ scrollTop: 90_000 }).at.slice(-3)).toEqual([97, 98, 99]);
  });

  it('counts the height of each row', () => {
    const { at } = drawn({ heights: [1000, 50, 50], pinned: 2 });

    expect(at).toEqual([0, 2]);
  });

  it('draws nothing for an empty list', () => {
    expect(drawn({ heights: [], pinned: -1 })).toMatchObject({
      rows: [],
      rest: 0,
    });
  });
});
