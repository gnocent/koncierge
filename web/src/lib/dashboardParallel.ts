// The drawing of a block of the form parallel (one vertical axis per measure, from zero to its largest, one smoothed line per object),
// from what the server answers and the size of the block. Pure: no DOM, no clock; the measure and the cut of a text are given in.
import type { DashboardParallel } from './api/dashboard';

export type ParallelMode = 'mini' | 'default' | 'maxi';

const LINE = 14; // a line of text at 12 px
const HEAD_GAP = 3; // between two headers
const MAX_GAP = 8; // between the figure at the head of an axis and its top
const FOOT = 20; // the zero under the axes
const NAME_GAP = 12; // between a name and its axis
const NAME_PITCH = 14;
const HIT = 12; // the pointer takes a line this close
const SAMPLES = 24; // per curve, to measure the distance of the pointer

/** The mode of a block of `cols` × `rows` cells: the smallest sizes are mini, 12×4 and over is maxi, the rest the default. */
export function parallelMode(cols: number, rows: number): ParallelMode {
  if (cols < 6 || rows < 3) return 'mini';
  if (cols >= 12 && rows >= 4) return 'maxi';
  return 'default';
}

export type ParallelSize = { w: number; h: number; cols: number; rows: number };

export type ParallelOptions = {
  /** The header of an axis, from its measure. Default: the name of the measure. */
  label?: (measure: string) => string;
  /** The width of a text of 12 px (lib/fitText), `strong` in the weight of the names. Default: an estimate. */
  width?: (text: string, strong?: boolean) => number;
  /** A text cut to a width (lib/fitText), whole when it fits: a header, or a name when `strong`. */
  cut?: (text: string, avail: number, strong?: boolean) => string;
  /** What is written for an object, at the left of its line. Default: its name. */
  name?: (row: { name: string; empty: boolean }) => string;
  /** A shorter header of a measure, taken when its whole title does not fit on one line; the title stays whole in `title`. */
  short?: (measure: string) => string | undefined;
};

export type ParallelAxis = {
  measure: string;
  unit: string;
  max: number;
  /** Every value is zero: all the lines sit at the bottom. */
  zero: boolean;
  x: number;
  /** The header, on one or two lines, the last one next to the figure. */
  lines: { text: string; y: number }[];
  /** The whole header, and whether a line was cut. */
  title: string;
  cut: boolean;
};

export type ParallelPoint = {
  axis: number;
  x: number;
  y: number;
  /** No value on either side: the point alone says the object here. */
  alone: boolean;
};

export type ParallelRow = {
  name: string;
  rack: string;
  /** A broker with no replica. */
  empty: boolean;
  /** First of two axes at least. */
  lead: boolean;
  leads: number[];
  values: (number | null)[];
  /** One smoothed path per run of two values or more. */
  paths: string[];
  points: ParallelPoint[];
};

export type ParallelName = {
  name: string;
  text: string;
  /** The whole text. */
  title: string;
  cut: boolean;
  /** The start of the text (anchor `start`) right of the first axis where the object has a value, under its line; its end (`end`) left of the axis when it is the last one. */
  x: number;
  y: number;
  anchor: 'start' | 'end';
  /** The index in rows. */
  row: number;
};

export type ParallelLayout = {
  mode: ParallelMode;
  /** No object or no axis: the empty phrase. */
  empty: boolean;
  axes: ParallelAxis[];
  /** The top and the bottom of the axes. */
  top: number;
  bottom: number;
  /** The baselines of the largest values (above) and of the zeros (below). */
  maxY: number;
  zeroY: number;
  /** In drawing order: the leaders last, so on top. */
  rows: ParallelRow[];
  names: ParallelName[];
};

const estimate = (text: string) => text.length * 7.5;
const cutEstimate = (text: string, avail: number) => (estimate(text) <= avail ? text : `${text.slice(0, Math.max(1, Math.floor(avail / 7.5) - 1))}…`);
const r1 = (v: number) => Math.round(v * 10) / 10;

/** A header on one line when it fits, else cut between the two words that balance two lines best. */
function headLines(text: string, avail: number, width: (s: string) => number): string[] {
  const words = text.split(/[ \t\n]+/);
  if (width(text) <= avail || words.length < 2) return [text];
  let best: string[] = [];
  let wide = Infinity;
  for (let i = 1; i < words.length; i++) {
    const two = [words.slice(0, i).join(' '), words.slice(i).join(' ')];
    const w = Math.max(width(two[0]), width(two[1]));
    if (w < wide) [best, wide] = [two, w];
  }
  return best;
}

type Pt = { x: number; y: number };

/** The curve between two points: flat at both ends, the control points at the middle. */
const curve = (a: Pt, b: Pt) => {
  const m = r1((a.x + b.x) / 2);
  return `C${m},${a.y} ${m},${b.y} ${b.x},${b.y}`;
};

/** The runs of consecutive axes that have a value. */
function runs(points: ParallelPoint[]): ParallelPoint[][] {
  const out: ParallelPoint[][] = [];
  for (const p of points) {
    const last = out[out.length - 1];
    if (last && last[last.length - 1].axis === p.axis - 1) last.push(p);
    else out.push([p]);
  }
  return out;
}

/** Keeps NAME_PITCH between the names of one axis, inside [lo, hi]; the ones that find no room, the last of the list first, are left out. */
function spread(names: (ParallelName & { rank: number })[], lo: number, hi: number): ParallelName[] {
  const room = Math.max(1, Math.floor((hi - lo) / NAME_PITCH) + 1);
  const kept = [...names].sort((a, b) => a.rank - b.rank).slice(0, room).sort((a, b) => a.y - b.y);
  let y = lo - NAME_PITCH;
  for (const n of kept) y = n.y = Math.max(n.y, y + NAME_PITCH, lo);
  y = hi + NAME_PITCH;
  for (let i = kept.length - 1; i >= 0; i--) y = kept[i].y = Math.min(kept[i].y, y - NAME_PITCH);
  return kept.map(({ rank: _, ...n }) => n);
}

export function layoutParallel(data: DashboardParallel | undefined, size: ParallelSize, opts: ParallelOptions = {}): ParallelLayout {
  const mode = parallelMode(size.cols, size.rows);
  const n = data?.axes.length ?? 0;
  if (!data || n === 0 || data.rows.length === 0) {
    return { mode, empty: true, axes: [], top: 0, bottom: 0, maxY: 0, zeroY: 0, rows: [], names: [] };
  }
  const width = opts.width ?? estimate;
  const cut = opts.cut ?? cutEstimate;
  const label = opts.label ?? ((m: string) => m);
  const written = opts.name ?? ((r: { name: string }) => r.name);

  // The leaders last: drawn on top. The sort is stable, the order of the server stays otherwise.
  const ordered = [...data.rows].sort((a, b) => Number(a.leads.length >= 2) - Number(b.leads.length >= 2));

  // Equal columns of w / n; the names are written right of their axis, under the line.
  const half = size.w / (2 * n);
  const left = half;
  const step = n > 1 ? (size.w - left - half) / (n - 1) : 0;
  const x = (i: number) => r1(left + i * step);

  const avail = Math.max(12, (n > 1 ? Math.min(step, 2 * half) : size.w) - HEAD_GAP);
  const heads = data.axes.map((a) => {
    const whole = label(a.measure);
    const short = width(whole) > avail ? opts.short?.(a.measure) : undefined;
    return short ? [short] : headLines(whole, avail, width);
  });
  const lines = Math.max(...heads.map((h) => h.length));
  const maxY = (lines + 1) * LINE;
  const top = maxY + MAX_GAP;
  const bottom = Math.max(top + 1, size.h - FOOT);
  const axes = data.axes.map((a, i): ParallelAxis => {
    const texts = heads[i].map((t) => cut(t, avail));
    return {
      measure: a.measure,
      unit: a.unit,
      max: a.max,
      zero: !(a.max > 0),
      x: x(i),
      lines: texts.map((text, j) => ({ text, y: (lines - texts.length + j + 1) * LINE - 2 })),
      title: label(a.measure),
      cut: texts.join(' ') !== label(a.measure),
    };
  });
  const y = (i: number, v: number) => r1(axes[i].zero ? bottom : bottom - (v / axes[i].max) * (bottom - top));

  const rows = ordered.map((r): ParallelRow => {
    const points: ParallelPoint[] = [];
    r.values.forEach((v, axis) => {
      if (v === null || axis >= n) return;
      const before = axis > 0 && r.values[axis - 1] !== null;
      const after = axis + 1 < n && r.values[axis + 1] !== null;
      points.push({ axis, x: x(axis), y: y(axis, v), alone: !before && !after });
    });
    const paths = runs(points)
      .filter((run) => run.length > 1)
      .map((run) => `M${run[0].x},${run[0].y} ${run.slice(1).map((p, i) => curve(run[i], p)).join(' ')}`);
    return { name: r.name, rack: r.rack, empty: r.empty, lead: r.leads.length >= 2, leads: r.leads, values: r.values, paths, points };
  });

  const byAxis = new Map<number, (ParallelName & { rank: number })[]>();
  rows.forEach((r, row) => {
    const first = r.points[0];
    if (!first || !(r.lead || r.empty)) return;
    const atEnd = n > 1 && first.axis === n - 1;
    const room = n === 1 ? left - NAME_GAP : step - NAME_GAP;
    const title = written(r);
    const text = cut(title, room, true);
    // The leaders keep their name first, the first of the server before the others.
    const rank = (r.lead ? 0 : rows.length) + row;
    const list = byAxis.get(first.axis) ?? [];
    list.push({ name: r.name, text, title, cut: text !== title, x: atEnd ? first.x - 8 : first.x + 8, y: first.y + 16, anchor: atEnd ? 'end' : 'start', row, rank });
    byAxis.set(first.axis, list);
  });
  const names = [...byAxis.values()].flatMap((list) => spread(list, top + 16, bottom + 4));

  return { mode, empty: false, axes, top, bottom, maxY, zeroY: bottom + LINE + 2, rows, names };
}

function toSegment(px: number, py: number, a: Pt, b: Pt): number {
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  const t = dx || dy ? Math.min(1, Math.max(0, ((px - a.x) * dx + (py - a.y) * dy) / (dx * dx + dy * dy))) : 0;
  return Math.hypot(px - a.x - t * dx, py - a.y - t * dy);
}

/** The point at t of the curve between two points (the one `curve` writes). */
function along(a: Pt, b: Pt, t: number): Pt {
  const u = 1 - t;
  const m = (a.x + b.x) / 2;
  const own = u * u * u + 3 * u * u * t;
  return { x: u * u * u * a.x + 3 * u * t * m + t * t * t * b.x, y: own * a.y + (1 - own) * b.y };
}

/** The index in rows of the line closest to the pointer, the one on top on a tie; null away from every line. */
export function hitParallel(layout: ParallelLayout, px: number, py: number): number | null {
  let best: number | null = null;
  let near = HIT;
  layout.rows.forEach((r, i) => {
    let d = Infinity;
    for (const p of r.points) d = Math.min(d, Math.hypot(px - p.x, py - p.y));
    for (const run of runs(r.points)) {
      for (let k = 1; k < run.length; k++) {
        let from: Pt = run[k - 1];
        for (let s = 1; s <= SAMPLES; s++) {
          const to = along(run[k - 1], run[k], s / SAMPLES);
          d = Math.min(d, toSegment(px, py, from, to));
          from = to;
        }
      }
    }
    if (d <= near) [best, near] = [i, d];
  });
  return best;
}

const VALUE_GAP = 6; // between a point and its value

export type ParallelValue = { axis: number; text: string; x: number; y: number; anchor: 'start' | 'end' };

/**
 * Where the values of one object are written, next to each of its points: right of it, left when the right has no room inside the
 * block of width `w`; a value that would cover the one before goes below it, or above at the foot of the axes. The largest of an axis
 * is not written: the head of the axis, right above the point, already says it.
 */
export function readingParallel(layout: ParallelLayout, row: number, w: number, text: (value: number, axis: number) => string, width: (s: string) => number = estimate): ParallelValue[] {
  const placed: { x0: number; x1: number; y: number }[] = [];
  const points = (layout.rows[row]?.points ?? []).filter((p) => layout.rows[row].values[p.axis] !== layout.axes[p.axis].max);
  return points.map((p): ParallelValue => {
    const value = text(layout.rows[row].values[p.axis] as number, p.axis);
    const wide = width(value);
    const sides = [p.x + VALUE_GAP, p.x - VALUE_GAP - wide].map((x0, i) => ({ x0, x1: x0 + wide, anchor: i === 0 ? ('start' as const) : ('end' as const) }));
    // The names of an object stand right of its first axis: its value there goes to the left first (the last axis keeps its names on the left).
    if (p === layout.rows[row].points[0] && !(layout.axes.length > 1 && p.axis === layout.axes.length - 1)) sides.reverse();
    const inside = sides.filter((s) => s.x0 >= 0 && s.x1 <= w);
    const clear = (s: { x0: number; x1: number }, y: number) => placed.every((o) => s.x1 <= o.x0 || o.x1 <= s.x0 || Math.abs(o.y - y) >= NAME_PITCH);
    let y = p.y + 4;
    let side = inside.find((s) => clear(s, y));
    if (!side) {
      side = inside[0] ?? sides[0];
      const step = y + NAME_PITCH > layout.bottom + 4 ? -NAME_PITCH : NAME_PITCH;
      while (!clear(side, y)) y += step;
    }
    placed.push({ x0: side.x0, x1: side.x1, y });
    return { axis: p.axis, text: value, x: r1(side.anchor === 'start' ? side.x0 : side.x1), y: r1(y), anchor: side.anchor };
  });
}
