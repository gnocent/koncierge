// What the alerts and gestures, the commits, the lag and the moment of the History tab of a consumer group calculate: the bars, the place of two numbers, the discs of
// the moment and the frame of the last departure and its return. Pure: no Svelte, no DOM, no clock. Times are in seconds, lengths in px.
import type { Cells } from '../../../lib/fil.ts';
import type { CommitSlice } from './facts.ts';
import type { Rung } from './facts.ts';
import { MORE_LINES, type HistoryFrame } from './frame.ts';

const r = (n: number) => Math.round(n * 10) / 10;
/** Past this many rebalances, the last departure and its return are too thin to be framed alone. */
const CROWDED = 24;

export interface RungBox {
  key: string;
  kind: 'own' | 'near' | 'done' | 'more';
  y: number;
  /** The box; `open`: a right side left open, up to now. */
  x0: number;
  x1: number;
  open: boolean;
  /** The other times the same rule rang, on the same line. */
  also: { x0: number; x1: number; open: boolean }[];
  /** The hour of a gesture. */
  tick: number | null;
  /** The grey line of the row ends here. */
  line: number;
  /** The name, cut when it is too long, and whole. */
  name: string;
  full: string;
  /** `end`: the name ends at `x`, before the box or before the mark of the moment. */
  nameAt: { x: number; end: boolean };
  plate: { x: number; w: number } | null;
  /** The time from the start of the lag, or the departure of all, to the first alert. */
  delay: { x0: number; x1: number; from: number; to: number } | null;
}

/** The room a time takes between its two ends. */
const DELAY_ROOM = 66;
/** The least width of the box of an alert: one that just rang is still seen. */
const STUB = 14;
/** The pictogram and the margins of the label of a gesture. */
const LABEL = 42;

/**
 * The boxes of the alerts and gestures. When the mark of the moment would cross a name written in its box, or a box is too short, the names of the
 * alerts all go before the boxes, and before the mark where there is no room between the two. `width`: of a text, bold or not; `cut`: to a width.
 */
export function rungBoxes(
  f: HistoryFrame,
  width: (text: string, bold: boolean) => number,
  cut: (text: string, avail: number, bold: boolean) => string,
): RungBox[] {
  const { a, b, n } = f.cols;
  // Before a box, a name may reach into the column of the names of the members, empty in this band; not under what was not collected.
  const least = f.model.cut ? a : n + 24;
  const { moment } = f.facts;
  const at = moment ? f.x(moment.at) : 0;
  const spell = f.model.spell;
  const begun = moment?.kind === 'gone' ? moment.at : spell && spell.until === undefined ? spell.since : undefined;
  const alerts = f.told.flatMap((l) => (l.kind === 'done' || l.kind === 'more' || l.episodes ? [] : [{ p: f.x(l.rung.since), end: l.rung.until === null ? b : f.x(l.rung.until), w: width(l.rung.name, l.kind === 'own') }]));
  const aside = alerts.some((v) => (v.p < at && v.p + 34 + v.w > at) || v.p + 30 + v.w > v.end);
  const tight = aside && at > 0 && alerts.some((v) => v.p > at && v.p - at < v.w + 84);
  // The time before the first alert is drawn from the start of the lag: the names go before that start, when there is room for them.
  const start = begun === undefined ? at : Math.min(at, f.x(begun));
  const edge = tight && start - 9 - Math.max(...alerts.map((v) => v.w)) >= least ? start : at;

  /** A box an episode, and the name once, where the line has room for it: in a box that is wide enough, else between two. */
  function episodeBoxes(episodes: Rung[], full: string, bold: boolean) {
    const boxes = [...episodes].sort((p, q) => p.since - q.since).map((v) => {
      // One that just rang keeps its width inside the drawing.
      const x0 = r(Math.min(f.x(v.since), b - STUB));
      return { x0, x1: v.until === null ? b : r(Math.max(x0 + 10, f.x(v.until))), open: v.until === null };
    });
    const wide = width(full, bold);
    // The mark of the moment cuts a room in two.
    const split = (u: number, v: number): [number, number][] => (at > u && at < v ? [[u, at - 6], [at + 6, v]] : [[u, v]]);
    const inside = boxes.flatMap((v) => split(v.x0 + 25, v.x1 - 3));
    const between: [number, number][] = [];
    let end = least;
    for (const v of [...boxes, { x0: b, x1: b }]) {
      if (v.x0 - end > 0) between.push(...split(end, v.x0 - 4));
      end = Math.max(end, v.x1 + 4);
    }
    const rooms = [...inside, ...between];
    const [u, v] = rooms.find(([u, v]) => v - u >= wide + 10) ?? rooms.reduce((best, s) => (s[1] - s[0] > best[1] - best[0] ? s : best));
    const name = cut(full, v - u - 10, bold);
    const x = r(u + 5);
    const bare = between.some(([s]) => s === u);
    const [first, ...also] = boxes;
    return { ...first, also, line: b, name, nameAt: { x, end: false }, plate: bare ? { x: r(x - 5), w: r(width(name, bold) + 10) } : null };
  }

  return f.told.map((l, i): RungBox => {
    const y = f.rows[i];
    const bare = { y, kind: l.kind, plate: null, delay: null, tick: null, open: false, also: [] };
    if (l.kind === 'more') return { ...bare, key: MORE_LINES, x0: a, x1: a, line: b, name: '', full: '', nameAt: { x: r(a + 4), end: false } };
    if (l.kind === 'done') {
      const { done } = l;
      const p = f.x(done.at);
      const name = cut(done.text, Math.max(p - a, b - p) - LABEL - 8, true);
      const w = r(width(name, true) + LABEL);
      const x0 = r(p - a > w + 8 ? p - w : p);
      return { ...bare, key: done.mark.key, x0, x1: r(x0 + w), tick: p, line: b, name, full: done.text, nameAt: { x: r(x0 + 32), end: false } };
    }
    const { rung } = l;
    const bold = l.kind === 'own';
    const open = rung.until === null;
    const p = r(Math.min(f.x(rung.since), b - STUB));
    const x1 = open ? b : r(Math.max(p + 10, f.x(rung.until!)));
    if (l.episodes) return { ...bare, ...episodeBoxes(l.episodes, rung.name, bold), key: rung.key, full: rung.name };
    const x = r(!aside ? p + 30 : tight && p > at ? edge - 9 : p - 9);
    const name = aside ? cut(rung.name, x - least, bold) : rung.name;
    const wide = width(name, bold);
    const first = i === 0 && bold && begun !== undefined && rung.since > begun;
    const q = first ? f.x(begun) : 0;
    const to = aside && !tight ? r(p - wide - 14) : p;
    return {
      ...bare, key: rung.key, x0: p, x1, open, name, full: rung.name,
      line: first ? q : open ? p : b,
      nameAt: { x, end: aside },
      plate: aside ? { x: r(x - wide - 5), w: r(wide + 12) } : null,
      delay: first && to - q > DELAY_ROOM && (x < q || !tight) ? { x0: q, x1: to, from: begun, to: rung.since } : null,
    };
  });
}

export interface Bar { x: number; w: number; y: number; h: number }

/** A bar a slice on `base`, to the scale of the highest; `h`: of the band. Nothing for 0. */
export function commitBars(slices: CommitSlice[], x: (t: number) => number, base: number, h: number): { most: number; bars: Bar[] } {
  const most = Math.max(1, ...slices.map((s) => s.v));
  const bars = slices.flatMap((s) => {
    const p = x(s.from), wide = x(s.to) - p;
    if (!s.v || wide <= 0) return [];
    const high = r((s.v * (h - 4)) / most);
    return [{ x: r(p), w: r(wide > 5 ? wide - 1 : wide + 0.1), y: r(base - high), h: high }];
  });
  return { most, bars };
}

/** Where nothing was read between two slices, from one time to another: a slice read at 0 leaves none. */
export function commitHoles(slices: CommitSlice[]): { from: number; to: number }[] {
  return slices.slice(1).flatMap((s, i) => (s.from - slices[i].to > 1 ? [{ from: slices[i].to, to: s.from }] : []));
}

/** Two centres, `upper` above `lower`, `min` apart at least and between `lo` and `hi`. */
export function standApart(upper: number, lower: number, lo: number, hi: number, min = 34): [number, number] {
  if (lower - upper >= min) return [upper, lower];
  const mid = (upper + lower) / 2;
  const top = Math.max(lo, Math.min(hi - min, mid - min / 2));
  return [r(top), r(top + min)];
}

/** The y of the line drawn by `area` under the point `px`; `base` where nothing is known. */
export function lineAt(cells: Cells, x0: number, x1: number, base: number, k: number, px: number): number {
  const n = cells.length, at = ((px - x0) / (x1 - x0 || 1)) * n - 0.5;
  const i = Math.max(0, Math.min(n - 1, Math.floor(at)));
  const u = cells[i], v = cells[Math.min(n - 1, i + 1)] ?? u;
  if (u === null || u === undefined) return base;
  return r(base - (u + ((v ?? u) - u) * Math.max(0, Math.min(1, at - i))) * k);
}

/** Pixels a message on the lag, `h` high: a handful of them looks like a handful. */
export const lagScale = (cells: Cells, lag: number | null, h: number): number => (h - 3) / Math.max(1000, lag ?? 0, ...cells.map((v) => v ?? 0));

/** The centre of a text `width` wide pointing at `p`, kept between `a` and `b`. */
export const nameX = (p: number, width: number, a: number, b: number) => r(Math.max(a + width / 2, Math.min(b - width / 2, p)));

export interface Disc { id: string; x: number; y: number; k: number; good: boolean }

/** The discs on the mark of the moment; `lagY`: where the mark meets the lag. */
export function momentDiscs(f: HistoryFrame, lagY: number): Disc[] {
  const m = f.facts.moment;
  if (!m) return [];
  const x = f.x(m.at), { move, who, commit, lag } = f.bands;
  const disc = (id: string, y: number, good: boolean, k = 1): Disc => ({ id, x, y: r(y), k, good });
  const measured = !f.facts.commits.why && m.commits[0] !== null && m.commits[1] !== null;
  return [
    ...(move ? [disc('move', move.y + move.h / 2, m.near === 0)] : []),
    ...(commit && measured ? [disc('commit', commit.y + commit.h / 2, m.steady)] : []),
    // A part that is not late has not changed with the whole.
    ...(lag && (!f.filtered || f.late) ? [disc('lag', lagY, false)] : []),
    ...f.lanes.flatMap((l, i) => (l.culprit ? [disc(`lane-${i}`, l.y, false, 0.8)] : [])),
    ...(f.crowd?.marks ?? []).map((y, i) => disc(`row-${i}`, y, false, 0.8)),
    ...(m.kind === 'gone' && who ? [disc('who', who.y + who.h / 2, false)] : []),
  ];
}

/** Without a moment: around the last departure and the return that followed it, over the rebalances and the members. */
export function cycleBox(f: HistoryFrame): { x: number; y: number; w: number; h: number } | null {
  const { move, who } = f.bands;
  if (f.facts.moment || !move || !who) return null;
  const exact = f.moves.filter((m) => m.move.exact);
  const back = exact.filter((m) => m.move.joined.length).at(-1);
  const out = back && exact.filter((m) => m.move.left.length && m.move.at < back.move.at).at(-1);
  if (!back || !out) return null;
  // Many of them: it reaches back to the one before, to be seen.
  const before = f.moves.length > CROWDED ? exact.filter((m) => m.move.at < out.move.at).at(-1) : undefined;
  const more = before ? Math.max(0, Math.min(out.x - before.x - before.w, (back.x + back.w - out.x) * 0.4)) : 0;
  const x = r(out.x - more - 3), y = move.y - 4;
  return { x, y, w: r(back.x + back.w + 3 - x), h: r(who.y + who.h + 3 - y) };
}

/** What the band says of a consumer group without members: nothing since a date, nothing in the whole period, or not known. */
export function commitSaid(c: { slices: CommitSlice[]; last: number | null; lateSince: number | null }, left: number | null): { kind: 'since'; at: number } | { kind: 'zero' } | { kind: 'unknown' } {
  const at = left ?? c.last;
  if (at !== null) return { kind: 'since', at };
  // « Nothing » is a count of the whole period: each slice read, and each at zero.
  const whole = c.slices.length > 0 && c.lateSince === null && !commitHoles(c.slices).length && c.slices.every((s) => s.v === 0);
  return { kind: whole ? 'zero' : 'unknown' };
}
