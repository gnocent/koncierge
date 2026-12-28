// Where the words of the curve of the Settings tab stand: beside their line, never on each other, on a line of the drawing or past its edges.
// A word takes one line where it can, two where not, then the other side of its line, then the next row. Pure: the width of a text is given.

export interface Word {
  id: string;
  /** The ways to write it, the best first: one line, then two. */
  forms: string[][];
  /** The x of the line it names. */
  at: number;
  prefer: 'left' | 'right';
  /** Pixels taken between the line and the text, for a sign. */
  sign?: number;
}

export interface Box { x0: number; x1: number; y0: number; y1: number }
export interface Placed { id: string; lines: string[]; side: 'left' | 'right'; x: number; y: number; box: Box }

const GAP = 8;
export const LINE = 17;
const ROWS = 6;

const meet = (a: Box, b: Box) => a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1;

/** `x`: where the text is anchored (its left end on the right of the line, its right end on the left); `y`: the baseline of its first line. */
export function place(words: Word[], o: { x0: number; x1: number; top: number; taken?: Box[]; rules?: number[]; wide: (text: string) => number }): Placed[] {
  const taken = [...(o.taken ?? [])];
  const rules = (o.rules ?? []).map((x) => ({ x0: x - 2, x1: x + 2, y0: 0, y1: 1e4 }));
  return words.map((w) => {
    const sides = w.prefer === 'left' ? (['left', 'right'] as const) : (['right', 'left'] as const);
    const at = (row: number, side: 'left' | 'right', lines: string[]): Placed => {
      const sign = w.sign ?? 0, width = Math.max(...lines.map(o.wide)) + sign;
      const near = side === 'left' ? w.at - GAP : w.at + GAP;
      const box = { x0: side === 'left' ? near - width : near, x1: side === 'left' ? near : near + width, y0: o.top + row * LINE, y1: o.top + (row + lines.length) * LINE };
      return { id: w.id, lines, side, x: side === 'left' ? near - sign : near + sign, y: box.y0 + 13, box };
    };
    let found: Placed | undefined;
    // Clear of the lines first; where no such place exists, across a line, never across a word.
    for (const busy of [[...taken, ...rules], taken])
      for (let row = 0; row < ROWS && !found; row++)
        for (const lines of w.forms) {
          found = sides.map((side) => at(row, side, lines)).find((p) => p.box.x0 >= o.x0 && p.box.x1 <= o.x1 && !busy.some((b) => meet(p.box, b)));
          if (found) break;
        }
    found ??= at(ROWS, sides[0], w.forms.at(-1)!);
    taken.push(found.box);
    return found;
  });
}

export interface Threshold { name: string; value: number; y: number; x: number; text: string }

/**
 * The thresholds of the rules on the unread messages, on the curve: only those the scale holds (none stretches the axis), and no relative rule, whose
 * value is a variation. Each label stands above its line, at the left; one that would touch another moves to its right.
 */
export function thresholds(rules: { name: string; value: number; vs?: string }[], o: { x0: number; base: number; max: number; k: number; label: (v: number) => string; wide: (text: string) => number }): Threshold[] {
  const out: Threshold[] = [];
  for (const r of [...rules].sort((a, b) => b.value - a.value)) {
    if (r.vs || r.value <= 0 || r.value > o.max) continue;
    const y = o.base - r.value * o.k, text = o.label(r.value);
    let x = o.x0 + 10;
    for (const t of out) if (Math.abs(t.y - y) < 21) x = Math.max(x, t.x + o.wide(t.text) + 20);
    out.push({ name: r.name, value: r.value, y, x, text });
  }
  return out;
}
