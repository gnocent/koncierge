// What the axis Write draws on the plan of the racks, as numbers: the scale shared by every column, what a tile of a broker shows, the mean of a
// rack, and the wires from the brokers that wait to the broker they wait for. Pure: no Svelte, no DOM, the words are given.
import type { WriteBroker, WriteStep, Writes } from '../../../lib/api/writes';
import { brokerLine, type WriteWords } from '../../../lib/writes/said';

const WRITE_STEPS: readonly WriteStep[] = ['queue', 'leader', 'copies', 'response'];
const known = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;

/** The scales a column can have, in ms: the smallest that holds the longest step of the screen. */
export const SCALES = [20, 60, 120, 250, 500, 1000, 2000, 5000, 10_000, 30_000, 60_000];

/** The smallest scale that holds `longest` (ms); past the last one, the next whole minute. */
export function scaleOf(longest: number): number {
  return SCALES.find((s) => longest <= s) ?? Math.ceil(longest / 60_000) * 60_000;
}

/** The scale of a screen: the longest step of any broker, so that a column means the same length everywhere. */
export function scaleOfWrites(brokers: readonly WriteBroker[] | null | undefined): number {
  return scaleOf(Math.max(0, ...(brokers ?? []).flatMap((b) => WRITE_STEPS.map((s) => b.steps?.[s]).filter(known))));
}

/** `steps`: the four columns; `mean`: the duration is known without its steps (an old file of rules): hatched columns; `none`: nothing is known. */
export type Look = 'steps' | 'mean' | 'none';

export function lookOf(b: WriteBroker | undefined): Look {
  if (!b || b.state === 'silent' || b.state === 'empty') return 'none';
  if (WRITE_STEPS.some((s) => known(b.steps?.[s]))) return 'steps';
  if (b.state === 'quiet') return 'steps'; // measured: nothing written, so nothing to draw in the columns, which are not hatched
  return known(b.mean_ms) ? 'mean' : 'none';
}

/** The broker that the others wait for: the cause of the verdict, when some other broker waits for it. */
export const isAwaited = (b: WriteBroker, w: Writes | null | undefined): boolean => w?.cause?.broker === b.id && (w.cause.waiting ?? []).some((id) => id !== b.id);

export interface WriteDraw {
  b: WriteBroker | undefined;
  /** The sentence under the name. */
  line: { text: string; warn: boolean; /** The same, shorter, for a tile too narrow for it. */ short?: string };
  scale: number;
  look: Look;
  /** The step in amber: the longest one of a slow broker. */
  fault?: WriteStep;
  /** Amber wash: the others wait for it. */
  awaited: boolean;
  silent: boolean;
}

/** What the tile of a broker draws; `b` is absent when the route does not know it (not read yet). */
export function writeDraw(b: WriteBroker | undefined, w: Writes | null | undefined, scale: number, words: WriteWords): WriteDraw {
  const look = lookOf(b);
  return {
    b, scale, look,
    line: b && w ? { ...brokerLine(b, w, words), short: isAwaited(b, w) ? words.tn('wr.line.waitedShort', w.cause!.waiting!.length, { n: w.cause!.waiting!.length }) : undefined } : { text: '–', warn: false },
    fault: b?.state === 'slow' && look === 'steps' ? b.step : undefined,
    awaited: !!b && isAwaited(b, w),
    silent: b?.state === 'silent',
  };
}

/** The mean time of a write over some brokers, weighted by the batches each one writes; null when none is measured. */
export function weightedMean(brokers: readonly (WriteBroker | undefined)[]): number | null {
  const seen = brokers.filter((b): b is WriteBroker => !!b && b.state !== 'silent' && known(b.mean_ms));
  if (!seen.length) return null;
  const weight = seen.reduce((x, b) => x + (known(b.lots) ? b.lots : 0), 0);
  return weight > 0 ? seen.reduce((x, b) => x + b.mean_ms! * (known(b.lots) ? b.lots : 0), 0) / weight : seen.reduce((x, b) => x + b.mean_ms!, 0) / seen.length;
}

// ---------- The wires ----------

export interface Spot {
  id: number;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Wire {
  from: number;
  to: number;
  d: string;
  width: number;
  /** The rectangles that hold the wire, its width included (along its row, then across to its target): a frame that crosses none has nothing to draw of it. */
  boxes: Rect[];
}

export interface Rect { x: number; y: number; w: number; h: number }

/** The wires that cross a frame: each frame draws only those. */
export function wiresIn(all: readonly Wire[], frame: Rect): Wire[] {
  return all.filter(({ boxes }) => boxes.some((b) => b.x < frame.x + frame.w && b.x + b.w > frame.x && b.y < frame.y + frame.h && b.y + b.h > frame.y));
}

const big = (s: Spot) => s.w >= 130 && s.h >= 150;
const round = (n: number) => Math.round(n * 10) / 10;

/**
 * One wire from each broker that waits for another (`waits_for`) to that broker, both on the plan. It leaves the edge of its tile and runs along its
 * row (under the tiles, so seen in the aisles), then all the wires that wait for one broker gather in the aisle that comes before it, on its left or
 * on its right, and reach its edge one above the other. A wire to a broker of the same column goes by the aisle on its left. Its width says the duration.
 * No wire is drawn for a broker that waits for none, or whose target is not on the plan.
 */
export function wires(spots: readonly Spot[], brokers: readonly WriteBroker[]): Wire[] {
  const at = new Map(spots.map((s) => [s.id, s]));
  interface Raw { from: Spot; to: Spot; side: 'left' | 'right'; column: boolean; w: number; ys: number; ye: number }
  const raws: Raw[] = [];
  for (const b of brokers) {
    if (b.waits_for === undefined || b.waits_for === b.id) continue;
    const from = at.get(b.id), to = at.get(b.waits_for);
    if (!from || !to) continue;
    const ms = known(b.mean_ms) ? b.mean_ms : 0;
    const overlap = Math.min(from.x + from.w, to.x + to.w) - Math.max(from.x, to.x);
    const column = overlap > 0.5 * Math.min(from.w, to.w);
    const side = column || from.x + from.w <= to.x + 1 ? 'left' : 'right';
    const [lo, hi] = big(from) ? [2.5, 9] : [1.2, 3.4];
    raws.push({ from, to, side, column, w: lo + (hi - lo) * Math.min(1, ms / 50), ys: 0, ye: 0 });
  }
  const pad = (r: Raw) => (big(r.from) ? 3 : 1.2);
  const stack = (rs: Raw[]) => rs.reduce((n, r, i) => n + r.w + (i ? pad(r) : 0), 0);
  const order = (a: Raw, b: Raw) => a.from.y - b.from.y || a.from.x - b.from.x || a.to.id - b.to.id;

  // Where they reach their target: one above the other around the middle of its edge.
  const groups = new Map<string, Raw[]>();
  for (const r of raws) groups.set(`${r.to.id}|${r.side}`, [...(groups.get(`${r.to.id}|${r.side}`) ?? []), r]);
  for (const rs of groups.values()) {
    rs.sort(order);
    const to = rs[0].to, room = to.h * 0.7, total = stack(rs);
    const k = total > room ? room / total : 1;
    for (const r of rs) r.w *= k;
    let y = to.y + to.h * 0.55 - (total * k) / 2;
    for (const r of rs) { r.ye = y + r.w / 2; y += r.w + pad(r) * k; }
  }
  // Where they leave: the wires of one row that go the same way are kept apart, in the order of their arrival.
  const rows = new Map<string, Raw[]>();
  for (const r of raws) { const key = `${r.from.y}|${r.side === 'left' && !r.column ? 'R' : 'L'}`; rows.set(key, [...(rows.get(key) ?? []), r]); }
  for (const rs of rows.values()) {
    rs.sort((a, b) => a.ye - b.ye);
    const from = rs[0].from, total = stack(rs);
    let y = Math.min(Math.max(from.y + from.h * 0.55 - total / 2, from.y + 6), Math.max(from.y + 6, from.y + from.h - 6 - total));
    for (const r of rs) { r.ys = y + r.w / 2; y += r.w + pad(r); }
  }

  /** The aisle that comes before a tile on one side: how wide it is, from its neighbour on that side (or 14 px when it has none). */
  const aisle = (to: Spot, side: 'left' | 'right') => {
    let wall = side === 'left' ? -Infinity : Infinity;
    for (const s of spots) {
      if (s === to || Math.min(s.y + s.h, to.y + to.h) - Math.max(s.y, to.y) <= 0) continue;
      if (side === 'left' && s.x + s.w <= to.x + 0.5) wall = Math.max(wall, s.x + s.w);
      if (side === 'right' && s.x >= to.x + to.w - 0.5) wall = Math.min(wall, s.x);
    }
    const g = side === 'left' ? to.x - wall : wall - (to.x + to.w);
    return Number.isFinite(g) ? Math.min(18, Math.max(4, g)) : 14;
  };

  return raws.map((r): Wire => {
    const { from, to, ys, ye } = r;
    const gap = aisle(to, r.side);
    let d: string;
    const pad = Math.max(r.w, 6) / 2;
    const span = (xa: number, xb: number, ya: number, yb: number): Rect => ({ x: Math.min(xa, xb) - pad, y: Math.min(ya, yb) - pad, w: Math.abs(xb - xa) + 2 * pad, h: Math.abs(yb - ya) + 2 * pad });
    let boxes: Rect[];
    if (r.column) {
      // Out by the left edge, down the aisle on the left of the target, in by its left edge.
      const xs = from.x + 6, xv = to.x - gap / 2, xe = to.x + 6, q = Math.min(4, gap / 2), sy = Math.sign(ye - ys);
      boxes = [span(xs, xv, ys, ys), span(xv, xv, ys, ye), span(xv, xe, ye, ye)];
      d = Math.abs(ye - ys) < 2 * q ? `M${round(xs)} ${round(ys)}H${round(xv)}V${round(ye)}H${round(xe)}` : `M${round(xs)} ${round(ys)}H${round(xv + q)}Q${round(xv)} ${round(ys)} ${round(xv)} ${round(ys + sy * q)}V${round(ye - sy * q)}Q${round(xv)} ${round(ye)} ${round(xv + q)} ${round(ye)}H${round(xe)}`;
    } else {
      const left = r.side === 'left';
      const xs = left ? from.x + from.w - 6 : from.x + 6, wall = left ? to.x - gap : to.x + to.w + gap, xe = left ? to.x + 6 : to.x + to.w - 6, mx = (wall + xe) / 2;
      boxes = [span(xs, wall, ys, ys), span(wall, xe, ys, ye)];
      d = `M${round(xs)} ${round(ys)}H${round(wall)}C${round(mx)} ${round(ys)} ${round(mx)} ${round(ye)} ${round(xe)} ${round(ye)}`;
    }
    return { from: from.id, to: to.id, d, width: round(r.w), boxes };
  });
}
