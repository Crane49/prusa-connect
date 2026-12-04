import { describe, expect, it } from 'vitest';

import { drawnObjects } from './print-objects';

const square = (x: number, y: number, side: number) => [
  { x, y },
  { x: x + side, y },
  { x: x + side, y: y + side },
  { x, y: y + side },
];

describe('drawnObjects', () => {
  it('flips the outline so the front of the bed is at the bottom', () => {
    const [cube] = drawnObjects(
      [{ id: 0, cancelled: false }],
      [{ id: 0, name: 'Cube', outline: square(10, 20, 10) }],
      210,
    );

    expect(cube?.points).toBe('10,190 20,190 20,180 10,180');
    expect(cube?.label).toEqual({ x: 15, y: 185 });
    expect(cube?.name).toBe('Cube');
  });

  it('joins by id, so a gap in the ids keeps each outline on its object', () => {
    const drawn = drawnObjects(
      [
        { id: 2, cancelled: true },
        { id: 5, name: 'Named by the printer', cancelled: false },
      ],
      [
        { id: 0, name: 'Zero', outline: square(0, 0, 5) },
        { id: 2, name: 'Two', outline: square(100, 100, 10) },
        { id: 5, name: 'Five', outline: square(50, 50, 10) },
      ],
      200,
    );

    expect(
      drawn.map((object) => [object.id, object.name, object.label]),
    ).toEqual([
      [2, 'Two', { x: 105, y: 95 }],
      [5, 'Named by the printer', { x: 55, y: 145 }],
    ]);
    expect(drawn[0]?.cancelled).toBe(true);
  });

  it('lists an object with no outline, or no bed, without drawing it', () => {
    const reported = [{ id: 0, cancelled: false }];
    const line = [
      {
        id: 0,
        name: 'Line',
        outline: [
          { x: 0, y: 0 },
          { x: 1, y: 1 },
        ],
      },
    ];

    expect(drawnObjects(reported, undefined, 210)[0]?.points).toBeUndefined();
    expect(drawnObjects(reported, line, 210)[0]?.points).toBeUndefined();
    expect(
      drawnObjects(
        reported,
        [{ id: 0, name: 'A', outline: square(0, 0, 1) }],
        undefined,
      )[0]?.points,
    ).toBeUndefined();
  });
});
