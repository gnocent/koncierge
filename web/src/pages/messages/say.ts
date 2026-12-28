// The sentence of the Messages screen (« Lire [..] de [..] sur [..] »): it stays on one line. When it overflows, the wording gets
// shorter, then the pictograms leave, then the room around the words, then the long names are cut in their middle. Pure: the text is
// measured by the caller.
import { middle } from '../../lib/moves';

export interface Piece {
  /** Said in the bubble of the piece, shortened or not. */
  tip?: string;
  id: string;
  /** The word written before the piece (« de », « sur »…). */
  lead: string;
  icon: string;
  title: string;
  /** A shorter wording of the title, taken at the first step down. */
  short?: string;
  sub: string;
  /** A shorter wording of the small line, taken at the same step as `short`. */
  shortSub?: string;
  /** What is cut in the middle when room is missing: the name of a topic, the condition. */
  cut?: 'name' | 'condition';
}

export interface Said extends Piece {
  /** The title as written: shortened or cut. */
  shown: string;
  width: number;
}

export interface Sentence {
  /** The pictograms have left. */
  bare: boolean;
  /** The room around the words has left too. */
  tight: boolean;
  short: boolean;
  pieces: Said[];
  width: number;
  fits: boolean;
}

/** The width of a text: `strong` for the title of a piece, else the small line under it or the words between. */
export type Measure = (text: string, strong: boolean) => number;

// What the sentence takes besides its words, as its style writes it.
// The space, as the style writes it (--s2, and --s1 once the line is tight).
const AIR = 8;
const TIGHT = 4;
const BOX = { border: 2, icon: 18, caret: 10, edges: 22 };

/** The steps, in the order they are tried: short wording, width of a name, width of a condition, no pictogram, no room. */
const STEPS: [boolean, number, number, boolean, boolean][] = [
  [false, Infinity, Infinity, false, false],
  [false, 230, 230, false, false],
  [true, 230, 230, false, false],
  [true, 200, 170, false, false],
  [true, 200, 170, true, false],
  [true, 200, 170, true, true],
  [true, 160, 130, true, true],
  [true, 125, 112, true, true],
  [true, 100, 96, true, true],
];

/** A title cut in its middle to `most` px, both ends kept. */
export function cutMiddle(text: string, most: number, measure: Measure): string {
  if (measure(text, true) <= most) return text;
  let lo = 4;
  let hi = text.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (measure(middle(text, mid), true) <= most) lo = mid;
    else hi = mid - 1;
  }
  return middle(text, lo);
}

/**
 * The pieces as they are written in `avail` px. `rest` is what stands on the line besides the pieces and their words (the cost and the
 * button), already measured by the caller.
 */
export function fit(pieces: Piece[], avail: number, rest: number, measure: Measure): Sentence {
  let last: Sentence | undefined;
  for (const [short, name, condition, bare, tight] of STEPS) {
    const air = tight ? TIGHT : AIR;
    const said = pieces.map((p): Said => {
      const title = short && p.short ? p.short : p.title;
      const most = p.cut === 'name' ? name : p.cut === 'condition' ? condition : Infinity;
      const shown = cutMiddle(title, most, measure);
      const sub = short && p.shortSub !== undefined ? p.shortSub : p.sub;
      const text = Math.max(measure(shown, true), measure(sub, false));
      return { ...p, sub, shown, width: Math.ceil(text) + 2 * air + BOX.border + BOX.caret + air + (bare ? 0 : BOX.icon + air) };
    });
    const width = BOX.edges + rest + said.reduce((w, p) => w + p.width + (p.lead ? measure(p.lead, false) + air : 0) + air, 0);
    last = { short, bare, tight, pieces: said, width, fits: width <= avail };
    if (last.fits) return last;
  }
  return last!;
}
