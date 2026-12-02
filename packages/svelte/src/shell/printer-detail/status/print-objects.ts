// The objects of a running print, joined to the outlines its file labels.
import type { JobObject, PrintObject } from '../../../domain';

/** One object as the bed drawing and the list beside it show it. */
export interface DrawnObject {
  readonly id: number;
  readonly name: string | undefined;
  readonly cancelled: boolean;
  /** SVG points on a bed `depth` deep, front at the bottom; undefined with no outline. */
  readonly points: string | undefined;
  /** Where the object's number sits: the mean of its points. */
  readonly label: { readonly x: number; readonly y: number } | undefined;
}

/** The fewest points that enclose an area. */
const MIN_POINTS = 3;

/**
 * Joins what the machine reports to the outlines by id, never by position:
 * the ids can have gaps, and the file can label an object the machine has not
 * reported yet. The machine's name wins, and the slicer's fills in.
 */
export const drawnObjects = (
  reported: readonly JobObject[],
  outlines: readonly PrintObject[] | undefined,
  depth: number | undefined,
): readonly DrawnObject[] => {
  const byId = new Map(outlines?.map((outline) => [outline.id, outline]));

  return reported.map((object) => {
    const outline = byId.get(object.id);
    const points = outline?.outline ?? [];
    const drawn = depth !== undefined && points.length >= MIN_POINTS;

    return {
      id: object.id,
      name: object.name ?? outline?.name,
      cancelled: object.cancelled,
      points: drawn
        ? points
            .map((point) => `${String(point.x)},${String(depth - point.y)}`)
            .join(' ')
        : undefined,
      label: drawn
        ? {
            x: points.reduce((sum, point) => sum + point.x, 0) / points.length,
            y:
              depth -
              points.reduce((sum, point) => sum + point.y, 0) / points.length,
          }
        : undefined,
    };
  });
};
