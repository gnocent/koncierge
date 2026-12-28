// The geometry of the drawing of the list of consumer groups, in px: one row a consumer group, the late ones taller, those past what fits
// folded in thin lines. Pure: no Svelte, no DOM, no clock. No sentence and no colour. Times are in seconds, ages too.
import type { BoardRow } from '../../lib/api/groups';
import type { Cells } from '../../lib/fil.ts';
import { timeAxis, type TimeAxis } from '../../lib/groupDraw.ts';
import { LATE_MS } from '../../lib/groupFacts.ts';

export const isLate = (r: BoardRow) => (r.behind?.age ?? 0) >= LATE_MS;

/** A consumer group that is not late: up to date, or why that cannot be said (« at least 20 s », just after a start, is not up to date). */
export const calmKind = (r: BoardRow) => (r.commits_refused ? 'refused' : (!r.behind || r.behind.open) && r.lag !== 0 ? 'unknown' : 'ok');
export function calmCounts(rows: BoardRow[]) {
  const n = { ok: 0, refused: 0, unknown: 0 };
  for (const r of rows) n[calmKind(r)]++;
  return n;
}

/** The rows of a list, and the thin lines of a fold, are forty at most. */
export const LINES = 40;
/** Under this width, a phone: each consumer group is written on lines of its own and nothing scrolls sideways. */
export const PHONE = 600;
export const PHONE_LATE = 20, PHONE_CALM = 12;
const ROW = 24, TOP = 38, FOOT = 26, MIN_W = 900, MIN_H = 360, REF_H = 568, NARROW = 1050;

export interface PlanInput {
  /** As served: the late ones first, the oldest first. */
  rows: BoardRow[];
  /** By name, the age of the oldest unread message, column by column over the period. */
  ages: Map<string, Cells>;
  width: number;
  height: number;
  from: number;
  now: number;
  past: false | number;
  offsetMin: number | ((t: number) => number);
  /** A screen narrower than `PHONE`. */
  phone?: boolean;
}

/** Name, lag, the curve from h0 to h1, the reading, the margin before a loss, the end. */
export interface Columns { n: number; a: number; h0: number; h1: number; p: number; l: number; e: number }

/** `c`: the middle of the row; `base`, `areaH`: where the area of a tall row stands and how high it may rise. */
export interface Place { row: BoardRow; y: number; h: number; c: number; base: number; areaH: number }

/** What a late row writes, in px from its middle, by its height: three lines from 58, two from 40, one below (the row is then as the
 * others). `name`: the name, the verdict, the members; `age`: the age, the unread; `reading`: under the two bars; `loss`: the margin and
 * its word; `idle`: « reads nothing » and since when; `room`: the top of the bar of the margin. */
export interface Written {
  lines: 1 | 2 | 3;
  picto: number;
  name: number[];
  age: number[];
  bars: { y: number; h: number; gap: number };
  reading: number[];
  room: number;
  loss: number[];
  idle: number[];
}

const HIGH: Written = { lines: 3, picto: -25, name: [-9, 10, 28], age: [-1, 18], bars: { y: -29, h: 9, gap: 4 }, reading: [12, 28], room: -22, loss: [6, 24], idle: [-1, 18] };
const THREE: Written = { lines: 3, picto: -24, name: [-10, 6, 21], age: [-1, 18], bars: { y: -26, h: 8, gap: 3 }, reading: [8, 22], room: -22, loss: [5, 21], idle: [-1, 18] };
const TWO: Written = { lines: 2, picto: -16, name: [-3, 13], age: [-3, 13], bars: { y: -16, h: 6, gap: 2 }, reading: [13], room: -15, loss: [12], idle: [-3, 13] };

export function written(h: number): Written {
  // The rows of one line are drawn by their own snippet: nothing of this is read but `lines`.
  return h >= 70 ? HIGH : h >= 58 ? THREE : h >= 40 ? TWO : { ...TWO, lines: 1 };
}

/** A thin line that stands for neighbours, with the worst of their ages column by column. */
export interface Thin { rows: BoardRow[]; y: number; h: number; c: number; ages: Cells }

export interface Fold {
  rows: BoardRow[];
  y: number;
  h: number;
  c: number;
  lines: Thin[];
  /** Those late at some time of the period. */
  hadLag: number;
  /** Those whose period was not read. */
  unseen: number;
  /** The least age of the late ones folded, ms; 0 for the calm ones. */
  leastAge: number;
}

export interface Plan {
  w: number;
  h: number;
  top: number;
  foot: number;
  narrow: boolean;
  phone?: boolean;
  x: Columns;
  /** The width of the two bars of the reading. */
  barW: number;
  time: TimeAxis;
  hoursY: number;
  /** The late rows are high enough for their figures on several lines. */
  tall: boolean;
  late: Place[];
  lateFold: Fold | null;
  /** The line between the late ones and the others; null when there is only one kind. */
  ruleY: number | null;
  calm: Place[];
  calmFold: Fold | null;
}

/** How high each part is: `few` late rows are named, the others are folded in `more` px. */
function heights(n: number, m: number, room: number, tall: number) {
  const gap = n && m ? 12 : 0;
  const named = m > 0 && n + m <= LINES && m * 18 + n * ROW + gap <= room;
  const calm = named ? Math.max(18, Math.min(27 * tall, (room - gap - n * 84 * tall) / m)) : 0;
  let thin = !named && m ? Math.max(40, Math.min(92, Math.min(LINES, m) * 2.3)) * tall : 0;
  const left = room - gap - (named ? calm * m : thin);
  // One or two rows alone have the room to be read: they take more of it.
  const each = n ? Math.min(n + m < 3 ? 160 : 96 * tall, left / n) : 0;
  const fits = !n || (each >= ROW && n <= LINES);
  const few = fits ? n : Math.max(0, Math.min(n, LINES - 2, Math.floor((left - 46) / ROW)));
  const more = n > few ? 40 : 0;
  const late = Math.max(ROW, each);
  // What the named rows leave goes to the thin lines of the calm ones.
  if (thin && (!n || !fits)) thin = room - gap - few * late - more;
  return { gap, calm, thin, late, few, more };
}

const worst = (l: Cells[]): Cells => Array.from({ length: Math.max(0, ...l.map((c) => c.length)) }, (_, i) => l.reduce<number | null>((a, c) => (c[i] === null || c[i] === undefined ? a : Math.max(a ?? 0, c[i]!)), null));
const peak = (c: Cells) => c.reduce<number>((a, v) => Math.max(a, v ?? 0), 0);

function fold(rows: BoardRow[], ages: Map<string, Cells>, y: number, h: number, inset: number): Fold {
  const of = (r: BoardRow) => ages.get(r.name) ?? [];
  const by = Math.ceil(rows.length / LINES), count = Math.ceil(rows.length / by), pitch = (h - 2 * inset) / count;
  const lines = Array.from({ length: count }, (_, i) => {
    const mine = rows.slice(i * by, (i + 1) * by), top = y + inset + i * pitch;
    return { rows: mine, y: top, h: pitch * 0.72, c: top + pitch * 0.36, ages: worst(mine.map(of)) };
  });
  return { rows, y, h, c: y + h / 2, lines, unseen: rows.filter((r) => !of(r).some((v) => v !== null)).length, hadLag: rows.filter((r) => peak(of(r)) >= LATE_MS / 1000).length, leastAge: rows.length ? Math.min(...rows.map((r) => r.behind?.age ?? 0)) : 0 };
}

/** As tall as what it says: the late ones on four lines, the others on two, past the first ones folded. */
function phonePlan({ rows, ages, width: w, from, now, past, offsetMin }: PlanInput): Plan {
  const x: Columns = { n: 8, a: w - 8, h0: 8, h1: w - 8, p: 8, l: Math.round(w / 2) + 8, e: w - 8 };
  const late = rows.filter(isLate), calm = rows.filter((r) => !isLate(r));
  let y = 8;
  const place = (row: BoardRow, high: number): Place => {
    const at = { row, y, h: high, c: y + high / 2, base: y + 70, areaH: 30 };
    y += high;
    return at;
  };
  const folded = (l: BoardRow[], high: number) => {
    if (!l.length) return null;
    const f = { ...fold(l, ages, y + 24, high - 28, 0), y, h: high, c: y + 16 };
    y += high;
    return f;
  };
  const named = late.slice(0, PHONE_LATE).map((r) => place(r, 104));
  const lateFold = folded(late.slice(PHONE_LATE), 64);
  const ruleY = late.length && calm.length ? (y += 8) - 4 : null;
  const calmNamed = calm.slice(0, PHONE_CALM).map((r) => place(r, 44));
  const calmFold = folded(calm.slice(PHONE_CALM), 64);
  return {
    w, h: y + FOOT, top: 8, foot: y, narrow: true, phone: true, x, barW: 40,
    time: timeAxis({ from, now, past, x0: x.h0, x1: x.h1, offsetMin }),
    hoursY: y + 17, tall: true,
    late: named, lateFold, ruleY, calm: calmNamed, calmFold,
  };
}

export function plan(input: PlanInput): Plan {
  if (input.phone) return phonePlan(input);
  const { rows, ages, width, height, from, now, past, offsetMin } = input;
  const w = Math.max(MIN_W, width), h = Math.max(MIN_H, height), narrow = w < NARROW, foot = h - FOOT;
  const x: Columns = { n: 14, a: narrow ? 232 : 268, h0: narrow ? 330 : 372, h1: w - (narrow ? 330 : 382), p: w - (narrow ? 316 : 362), l: w - (narrow ? 156 : 186), e: w - 14 };
  const late = rows.filter(isLate), calm = rows.filter((r) => !isLate(r));
  const s = heights(late.length, calm.length, foot - TOP, Math.min(1.5, h / REF_H));
  const place = (row: BoardRow, y: number, high: number): Place => ({ row, y, h: high, c: y + high / 2, base: y + high - 14, areaH: Math.max(0, high - 30) });

  let y = TOP;
  const named = late.slice(0, s.few).map((r) => place(r, (y += s.late) - s.late, s.late));
  const lateFold = s.more ? fold(late.slice(s.few), ages, y, s.more, 3) : null;
  y += s.more + s.gap;
  const ruleY = s.gap ? y - 6 : null;
  const calmNamed = s.calm ? calm.map((r) => place(r, (y += s.calm) - s.calm, s.calm)) : [];
  // Those that had lag during the period first, so that they are not lost among the others.
  const calmFold = s.thin ? fold([...calm].sort((a, b) => peak(ages.get(b.name) ?? []) - peak(ages.get(a.name) ?? [])), ages, y, s.thin, 0) : null;

  return {
    w, h, top: TOP, foot, narrow, x, barW: narrow ? 80 : 96,
    time: timeAxis({ from, now, past, x0: x.h0, x1: x.h1, offsetMin }),
    hoursY: foot + 17,
    tall: written(s.late).lines === 3,
    late: named, lateFold, ruleY, calm: calmNamed, calmFold,
  };
}
