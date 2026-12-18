// What the app's own load command takes of a picked material: its type and
// its colour. The app sends the load, so it learns these two and nothing of
// the spool.
import { cssColour } from '../css-colour';

export interface LoadPick {
  /** The material type, such as PETG. Empty when the printer should ask. */
  type: string;
  /** The colour as #rrggbb. Absent for a material with no colour. */
  color?: string;
}

/** What became of the load the app sent with a pick. */
export interface LoadOutcome {
  kind: 'accepted' | 'refused' | 'unsent';
  /**
   * Set on a refusal nobody saw the end of: the app stopped reading the
   * command, or no answer arrived. The printer may still run the load. An
   * app that never sets it answers every such load as a plain refusal.
   */
  unknown?: boolean | undefined;
}

// A printer takes a filament name of at most seven letters, digits, dashes
// and underscores, and the whole load is refused for any other name. The
// module matches the material a printer reports on the abbreviation as well
// as the type, so a type outside that gives way to the abbreviation. When
// neither fits, the type goes out empty and the printer asks for it on its
// screen.
const NAME = /^[\w-]{1,7}$/;

export const loadPick = (material: {
  type: string;
  abbreviation?: string | undefined;
  color_rgba: string;
}): LoadPick => {
  // The printer keeps no opacity, so the alpha byte stays here.
  const color = cssColour(material.color_rgba)?.slice(0, 7);

  return {
    type:
      [material.type, material.abbreviation ?? ''].find((name) =>
        NAME.test(name),
      ) ?? '',
    ...(color === undefined ? {} : { color }),
  };
};
