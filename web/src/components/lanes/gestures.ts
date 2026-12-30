// The arrangement of the rows of the open lane of gestures: their order, the height of each, and those the lane has no room for, added to
// the others. Pure.
import type { Cell, GestureRow, Mark, Panel } from './types.ts';

/** Above the rows: the name of the lane. */
const HEAD = 32;
const LEAST = 20;
/** The row of the others, at least. */
const OTHERS = 32;

export interface Others {
  /** How many rows it stands for, their gestures, and those that went wrong. */
  n: number;
  total: number;
  bad: number;
  unsure?: number;
  cells?: Cell[];
}

export interface PlacedRow {
  row: GestureRow;
  y: number;
  h: number;
  opened: boolean;
}

export interface Arranged {
  rows: PlacedRow[];
  /** `rows`: those the lane had no room for, to be drawn with `cells`. */
  rest?: Others & { rows: GestureRow[]; y: number; h: number };
}

/** The height of the « before and after » of an opened gesture. */
export const panelHeight = (p?: Panel): number => (p ? (p.kind === 'cols' ? 3 : p.rows.length) * 17 + (p.rest ? 26 : 10) : 0);

/** `y`, `h`: the open lane. `rest`: the rows the server left out already. */
export function arrange(o: { rows: GestureRow[]; rest?: Others; opened?: { id: string; panel?: Panel }; chosen?: string; y: number; h: number }): Arranged {
  const holds = (r: GestureRow) => r.items.some((m) => m.id === o.opened?.id);
  // What was done outside last; refusals and failures first, then what was left without an answer, what was done out of hours, and the opened one.
  const weight = (r: GestureRow) => (r.blind ? -1e6 : 0) + (r.bad ? 1e5 + r.bad * 100 : 0) + (r.unsure ? 7e4 : 0) + (r.items.some((m) => m.tone === 'off') ? 5e4 : 0) + (holds(r) ? 2e4 : 0) + r.total;
  const rows = [...o.rows].sort((p, q) => weight(q) - weight(p));
  // The row of the sign chosen is never one of the others.
  const picked = (r: GestureRow) => r.items.some((m) => m.id === o.chosen);
  // The gesture it made possible stands just above it, so that the one leads to the other.
  const then = rows.find((r) => !holds(r) && r.items.some((m) => m.from !== undefined && m.from === o.opened?.id));
  if (then && rows.some(holds)) {
    rows.splice(rows.indexOf(then), 1);
    rows.splice(rows.findIndex(holds), 0, then);
  }
  const room = o.h - HEAD - 6;
  const tall = 26 + Math.max(46, panelHeight(o.opened?.panel)) + 8;
  const least = (r: GestureRow) => (holds(r) ? tall : LEAST);
  const need = (l: GestureRow[]) => l.reduce((s, r) => s + least(r), 0);
  const kept = [...rows];
  const out: GestureRow[] = [];
  if (need(rows) + (o.rest ? OTHERS : 0) > room) {
    while (need(kept) + OTHERS > room) {
      let i = kept.length - 1;
      while (i >= 0 && (holds(kept[i]) || picked(kept[i]) || kept[i] === then)) i--;
      if (i < 0) break;
      out.unshift(...kept.splice(i, 1));
    }
  }
  const others = !!o.rest || out.length > 0;
  // What is left of the room is shared, a little: rows stay close.
  const most = kept.some(holds) ? (o.h > 480 ? 28 : 16) : 10;
  const spare = Math.max(0, Math.min(most, (room - need(kept) - (others ? OTHERS : 0)) / Math.max(1, kept.length)));
  let y = o.y + HEAD;
  const placed = kept.map((row) => {
    const place = { row, y, h: least(row) + spare, opened: holds(row) };
    y += place.h;
    return place;
  });
  if (!others) return { rows: placed };
  const sum = (of: 'total' | 'bad' | 'unsure') => (o.rest?.[of] ?? 0) + out.reduce((s, r) => s + (r[of] ?? 0), 0);
  return { rows: placed, rest: { n: (o.rest?.n ?? 0) + out.length, total: sum('total'), bad: sum('bad'), unsure: sum('unsure'), cells: o.rest?.cells, rows: out, y, h: Math.max(0, o.y + o.h - y - 5) } };
}

/** The height at which the open lane holds every row and leaves no ground under them. */
export function needed(o: { rows: GestureRow[]; rest?: Others; opened?: { id: string; panel?: Panel } }): number {
  const holds = (r: GestureRow) => r.items.some((m) => m.id === o.opened?.id);
  // The most air `arrange` gives a row on a lane this low.
  const air = o.rows.some(holds) ? 16 : 10;
  const tall = 26 + Math.max(46, panelHeight(o.opened?.panel)) + 8;
  return HEAD + 6 + o.rows.reduce((s, r) => s + (holds(r) ? tall : LEAST) + air, 0) + (o.rest ? OTHERS : 0);
}

/** Gestures counted by columns `width` px apart from `x0`, where there are too many to draw one by one. `x`: where a date stands. */
export function bins(items: Mark[], x: (ms: number) => number, x0: number, width = 7): { x: number; n: number; bad: number; off: number }[] {
  const by = new Map<number, { x: number; n: number; bad: number; off: number }>();
  for (const m of items) {
    const k = Math.floor((x(m.at) - x0) / width);
    const b = by.get(k) ?? { x: x0 + k * width, n: 0, bad: 0, off: 0 };
    b.n += m.count ?? 1;
    if (m.tone === 'bad' || m.tone === 'refused') b.bad += m.count ?? 1;
    else if (m.tone === 'off' || m.tone === 'warn') b.off += m.count ?? 1;
    by.set(k, b);
  }
  return [...by.values()].sort((p, q) => p.x - q.x);
}
