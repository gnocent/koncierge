// The geometry of the frieze of bands: one scale of time for a whole screen. Pure: no Svelte, no DOM, no clock. Times are in milliseconds.
import { holes, timeAxis, type TimeAxis } from './groupDraw.ts';
import type { Cells } from './fil.ts';

export { spreadLabels } from './lineLabels.ts';

const r = (n: number) => Math.round(n * 10) / 10;
const known = (l: Cells) => l.filter((v): v is number => v !== null && v !== undefined && Number.isFinite(v));

/** `n` columns between `from` and `end`, drawn from `a` to `b`. */
export function columns(from: number, end: number, n: number, a: number, b: number) {
  const span = end - from || 1, cols = Math.max(1, n), w = (b - a) / cols;
  return {
    x: (t: number) => r(a + ((t - from) / span) * (b - a)),
    /** The middle of a column, and its instant. */
    mid: (i: number) => r(a + (i + 0.5) * w),
    when: (i: number) => from + ((i + 0.5) * span) / cols,
    /** The column under an x, held inside the drawing. */
    col: (px: number) => Math.min(cols - 1, Math.max(0, Math.floor((px - a) / (w || 1)))),
  };
}

/** The hours at the foot; a period that ends before `now` writes its own end in place of « now ». */
export function friezeAxis(o: { from: number; end: number; now: number; a: number; b: number; today?: number; offsetMin: number | ((t: number) => number) }): TimeAxis {
  const now = Math.min(o.now, o.end);
  return timeAxis({ from: o.from / 1000, now: now / 1000, ahead: (o.end - now) / 1000, past: o.now - o.end > 60_000 && (o.today ?? o.now) / 1000, x0: o.a, x1: o.b, offsetMin: o.offsetMin });
}

/** The stretches not collected of a series, as instants. */
export function holeSpans(cells: Cells, from: number, end: number): { from: number; to: number }[] {
  const at = (i: number) => from + (i * (end - from)) / cells.length;
  return holes(cells).map((h) => ({ from: at(h.from), to: at(h.to) }));
}

/** A step of the scale that reads well, at most `max`: 1, 2 or 5 of its power of ten. */
export function nice(max: number): number {
  const p = 10 ** Math.floor(Math.log10(max || 1));
  return [5, 2, 1].map((m) => m * p).find((v) => v <= max) ?? p;
}

/** The same step for a number of bytes: 1, 2 or 5 of a power of ten of its binary unit. */
export function niceBytes(max: number): number {
  const k = 1024 ** Math.max(0, Math.floor(Math.log(max || 1) / Math.log(1024)));
  return nice(Math.max(1, max / k)) * k;
}

/** What goes in above the line and what comes out below it, on one scale, in a box of height `h` at `y`. `k`: pixels of one unit; `up`
 *  and `low`: the two baselines; `way`: the side the step of the scale is written on (-1 up, 1 down), the larger one. */
export function mirror(y: number, h: number, up: Cells, low: Cells, o: { gap?: number; /** The step of the scale: bytes by default, `nice` for a count. */ step?: (max: number) => number; /** The least the scale holds. */ floor?: number } = {}) {
  const { gap = 0, step = niceBytes, floor = 1 } = o;
  const u = (Math.max(floor, ...known(up)) || 1) * 1.04, l = Math.max(0, ...known(low)) * 1.04, room = h - gap;
  const under = Math.max(8, (room * l) / (u + l)), k = Math.min((room - under) / u, l ? under / l : Infinity), mid = y + room - under;
  return { k, up: mid, low: mid + gap, step: step(Math.max(u, l) * 0.95), way: l > u ? 1 : -1 };
}

export type PillMode = 'words' | 'short' | 'icon';
export interface PillAsk { px: number; words: string; short: string; on?: boolean }
export interface PillPlace { x: number; w: number; mode: PillMode }

const MODES: PillMode[] = ['words', 'short', 'icon'];
const ICON = 24;
const BETWEEN = 6;

/** The pills that stand less than `near` pixels from the first of their group, as one: the ranks of each group. */
export function groupPills(px: readonly number[], near = 26): number[][] {
  const out: number[][] = [];
  px.forEach((x, i) => {
    const last = out.at(-1);
    if (last && x - px[last[0]] < near) last.push(i);
    else out.push([i]);
  });
  return out;
}

/** The width of a pill: its pictogram, then its words (an estimate of a bold 13 px). */
export function pillWidth(q: PillAsk, mode: PillMode): number {
  if (mode === 'icon') return ICON;
  return [...(mode === 'words' ? q.words : q.short)].reduce((a, c) => a + (/[mwMW→]/.test(c) ? 11.5 : /[ilj.,: ]/.test(c) ? 4.2 : /[rtf]/.test(c) ? 5.4 : 7.8), 0) + 36;
}

/** The pills of the first line, given in the order of their instants: each stands over its moment `px`, between `lo` and `hi`. Short of
 *  room they slide, then take their short words, then their pictogram alone; the chosen one gives up last. */
export function placePills(list: readonly PillAsk[], lo: number, hi: number): PillPlace[] {
  const mode = list.map(() => 0), out: PillPlace[] = list.map(() => ({ x: 0, w: 0, mode: 'words' }));
  /** From the right to the left; the first pill that no longer stands over its moment, or -1. */
  const lay = () => {
    let limit = hi, bad = -1;
    for (let i = list.length - 1; i >= 0; i--) {
      const q = list[i], w = pillWidth(q, MODES[mode[i]]), x = Math.min(Math.max(q.px - 12, lo), limit - w);
      out[i] = { x, w, mode: MODES[mode[i]] };
      if (bad < 0 && x < Math.max(lo, Math.min(q.px - w + (mode[i] < 2 ? 12 : 2), hi - w))) bad = i;
      limit = x - BETWEEN;
    }
    return bad;
  };
  for (let bad = lay(); bad >= 0; bad = lay()) {
    const can = (from: number, chosen: boolean) => list.map((_, i) => i).filter((i) => i >= from && mode[i] < 2 && !!list[i].on === chosen);
    let give = can(bad, false);
    // The chosen one gives up its words only when the line cannot hold them.
    if (!give.length && out.reduce((a, p) => a + p.w + BETWEEN, -BETWEEN) > hi - lo) give = can(0, true);
    if (!give.length) break;
    mode[give.reduce((a, i) => (out[i].w > out[a].w ? i : a))]++;
  }
  for (let i = 0; i < list.length; i++) {
    while (mode[i] > 0) {
      mode[i]--;
      if (lay() < 0) continue;
      mode[i]++;
      break;
    }
  }
  lay();
  // What could not stand over its moment stays inside the line, side by side; more pictograms than the line holds overlap evenly.
  let next = lo;
  for (const p of out) {
    p.x = Math.max(p.x, next);
    next = p.x + p.w + BETWEEN;
  }
  let limit = hi;
  for (let i = out.length - 1; i >= 0; i--) {
    out[i].x = Math.min(out[i].x, limit - out[i].w);
    limit = out[i].x - BETWEEN;
  }
  if (out.length > 1 && out[0].x < lo) out.forEach((p, i) => (p.x = lo + (i * (hi - lo - p.w)) / (out.length - 1)));
  return out.map((p) => ({ ...p, x: r(Math.max(lo, p.x)) }));
}

/** Where the words on a peak stand, half `half` wide, asked over `px`: inside [a, b] and clear of the instants `marks`; null when no
 *  place near enough holds them. */
export function clearSpot(px: number, half: number, marks: readonly number[], a: number, b: number): number | null {
  const fits = (c: number) => c - half > a + 2 && c + half < b - 2 && marks.every((m) => Math.abs(m - c) > half + 5);
  const tries = [px, ...marks.flatMap((m) => [m - half - 9, m + half + 9]).sort((p, q) => Math.abs(p - px) - Math.abs(q - px))];
  const at = tries.find(fits) ?? Math.min(b - half - 4, Math.max(a + half + 4, px));
  return Math.abs(at - px) > half + 40 ? null : r(at);
}
