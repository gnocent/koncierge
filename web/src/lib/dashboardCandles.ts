// The drawing of a block of the form candles (one candle per step, one object), from what the server answers and the size of
// the body of the block. Pure: no DOM, no clock, no zone of the machine (the offset of the written hours is given).
import type { DashboardCandles } from './api/dashboard';

const L = 58; // the figures of the scale
const R = 16;
const FOOT = 22; // the marks of the bottom
const HEAD = 22;
const HEAD_MINI = 8;
const BODY_RATIO = 0.66;
const BODY_MAX = 18; // few candles: no slabs
const BODY_MIN_H = 2.5;
const WICK_PAD = 0.08; // the room above the highest
const STILL = 0.004; // of the scale
const TICK_PITCH = 45; // the height one graduation asks for
const HOUR_MARK = 6 * 3600;
const DAY_MARK = 86400;
const HOUR_GAP = 28; // between two hour labels
const DAY_GAP = 56; // between two day labels, which are wider
const NOTE_W = 130; // the room of the text of the strongest rise
const NOTE_PAD = 4;
const NOTE_ABOVE = 12; // of the text, above and below its baseline
const NOTE_BELOW = 4;
const NOTE_REACH = 64; // how far from the middle of its candle the text may look for a free place
const SCALE_PAD = 9; // between a figure of the scale and the frame
const HOUR_HALF = 14; // half the width of a mark of the bottom
const DAY_HALF = 28;
const KEY_PAD = 18; // between the candles and the key
const KEY_TEXT = 30; // from the left of the key to its words: the sample candle and its air
const KEY_H = 172;
const KEY_PLOT_MIN = 400; // the candles keep at least this width beside the key

export type CandlesSize = { w: number; h: number };

export type CandlesOptions = {
  /** Seconds east of UTC of the clock the marks of the bottom are written in: `from` and `step` do not give it. */
  offset: number | ((t: number) => number);
  /** The width of a figure of the scale, as written: the margin of the left grows with the widest. */
  labelWidth?: (value: number) => number;
  /** The width of the text of the strongest move, as written. */
  noteWidth?: (delta: number) => number;
  /** The cells of the block: they say the smallest size better than its pixels do. */
  cells?: { w: number; h: number };
  /** The width of the widest word of the key, which stands at the right of the candles when there is room; absent: no key. */
  key?: number;
  /** Width of the words « axis cut ». */
  cutWidth?: number;
};

type Point = { x: number; y: number };
type Sample = { x: number; y1: number; y2: number; body: { x: number; y: number; w: number; h: number } };

/** A candle that rises and one that falls, named: where each shape and each word stands (baseline, left). */
export type CandleKey = {
  rise: Sample;
  fall: Sample;
  max: Point;
  end: Point;
  start: Point;
  min: Point;
  riseName: Point;
  fallName: Point;
};

/** Toward the bad, toward the good, up or down when the measure has no bad side, or about where it started. */
export type CandleSense = 'worse' | 'better' | 'up' | 'down' | 'still';

export type Candle = {
  /** The place of the cell in the answer. */
  index: number;
  /** The start of its slice, unix s. */
  t: number;
  o: number;
  c: number;
  lo: number;
  hi: number;
  sense: CandleSense;
  /** The middle: of the wick and of the body. */
  x: number;
  /** The wick, from the highest (y1) down to the lowest (y2). */
  y1: number;
  y2: number;
  /** The body, from its left and top. */
  body: { x: number; y: number; w: number; h: number };
};

export type CandleTick = {
  /** Where the grid line stands. */
  x: number;
  /** The middle of its label, kept inside the frame. */
  labelX: number;
  kind: 'hour' | 'day';
  hour: number;
  /** "2026-12-22", in the clock of `offset`. */
  date: string;
  /** 0 = Sunday. */
  weekday: number;
};

export type CandleNote = {
  index: number;
  /** End minus start: positive, or negative when the bad side is down (the strongest fall). */
  delta: number;
  x: number;
  /** The baseline of the text. */
  y: number;
  anchor: 'start' | 'end';
};

export type CandlesLayout = {
  candles: Candle[];
  /** The graduations of the scale, lowest first. */
  grid: { value: number; y: number }[];
  ticks: CandleTick[];
  note: CandleNote | null;
  key: CandleKey | null;
  /** The box of the candles; `slot` is the width of one step. */
  plot: { x: number; y: number; w: number; h: number; slot: number };
  /** No candle at all: the empty phrase. */
  empty: boolean;
  /** The scale does not start at zero. */
  cut: boolean;
};

/** The round steps of a duration, in seconds, up to half a day; beyond, 1, 2 and 5 times a power of ten days. */
const SECONDS = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200];

/** The finest figure `value` of lib/chart writes for this unit, up to `top`: a step below it would be written rounded. */
function resolution(unit: string, top: number): number {
  if (unit.startsWith('bytes') || unit.startsWith('milliseconds')) return 1;
  const messages = unit.startsWith('messages per second');
  if (unit.startsWith('percent') || (!messages && unit.includes(' per second'))) return 0.1;
  // Messages and counts, written short: whole from 10, in tenths of a thousand from 1000, in thousands from 10 000.
  if (top >= 10_000) return 1000;
  if (top >= 1000) return 100;
  return messages && top < 10 ? 0.1 : 1;
}

/** The round step at or above `raw`; `top` is the largest graduation in size. */
function niceStep(raw: number, unit: string, top: number): number {
  if (unit === 'seconds') {
    // A duration from a minute on is written without its seconds: 60 and 90 would both read "1 min".
    const step = SECONDS.find((c) => c >= raw && !(c === 30 && top >= 90));
    if (step) return step;
    for (let p = 86400; ; p *= 10) for (const m of [1, 2, 5]) if (m * p >= raw) return m * p;
  }
  // 1, 2, 2,5 or 5 times a power of ten; for bytes, of the binary unit written.
  const base = unit.startsWith('bytes') && raw >= 1024 ? 1024 ** Math.floor(Math.log(raw) / Math.log(1024)) : 1;
  const res = base > 1 ? 0 : resolution(unit, top);
  const v = raw / base;
  for (let p = 10 ** Math.floor(Math.log10(v)); ; p *= 10) {
    for (const m of [1, 2, 2.5, 5]) {
      const c = m * p;
      if (c >= v * (1 - 1e-9) && (!res || Math.abs(c / res - Math.round(c / res)) < 1e-6)) return c * base;
    }
  }
}

function senseOf(o: number, c: number, span: number, worse: DashboardCandles['worse']): CandleSense {
  if (Math.abs(c - o) < STILL * span) return 'still';
  const dir = c > o ? 'up' : 'down';
  if (!worse) return dir;
  return dir === worse ? 'worse' : 'better';
}

/** The marks of the bottom: round hours for candles of up to 3 h, midnights beyond. */
function ticksOf(from: number, step: number, n: number, offset: number | ((t: number) => number), plot: CandlesLayout['plot'], right: number): CandleTick[] {
  const { slot } = plot;
  const kind = step <= 3 * 3600 ? 'hour' : 'day';
  const period = kind === 'hour' ? HOUR_MARK : DAY_MARK;
  const gap = kind === 'hour' ? HOUR_GAP : DAY_GAP;
  const stride = Math.max(1, Math.ceil(gap / ((period / step) * slot)));
  const off = typeof offset === 'number' ? () => offset : offset;
  const first = off(from);
  const at = (m: number) => m - off(m - first);
  const marks: number[] = [];
  for (let m = Math.ceil((from + first) / period) * period; at(m) < from + n * step; m += period) if (at(m) >= from && at(m) + off(at(m)) === m) marks.push(m);
  // Hours stay on midnight and noon when one in two is kept; days count from the last one, the most recent.
  const kept = marks.filter((m, i) => (kind === 'hour' ? (m / period) % stride === 0 : (marks.length - 1 - i) % stride === 0));
  return kept.map((m) => {
    const d = new Date(m * 1000);
    const x = plot.x + ((at(m) - from) / step) * slot;
    const labelX = Math.min(x, right - (kind === 'hour' ? HOUR_HALF : DAY_HALF));
    return { x, labelX, kind, hour: d.getUTCHours(), date: d.toISOString().slice(0, 10), weekday: d.getUTCDay() };
  });
}

/** The strongest move toward the bad side (a rise when the measure has none), beside its candle and inside the drawing. */
function noteOf(
  candles: Candle[],
  worse: DashboardCandles['worse'],
  plot: CandlesLayout['plot'],
  bottom: number,
  widthOf: (delta: number) => number,
): CandleNote | null {
  const sign = worse === 'down' ? -1 : 1;
  let best: Candle | null = null;
  for (const k of candles) if (sign * (k.c - k.o) > (best ? sign * (best.c - best.o) : 0)) best = k;
  if (!best) return null;
  const width = widthOf(best.c - best.o);
  const right = plot.x + plot.w;
  const before = best.x - plot.slot / 2 - NOTE_PAD;
  const after = best.x + plot.slot / 2 + NOTE_PAD;
  const preferred = before - width >= plot.x ? 'end' : after + width <= right || right - after > before - plot.x ? 'start' : 'end';
  // Too narrow on both sides: the text slides over the candles rather than out of the frame.
  const xOf = (anchor: CandleNote['anchor']) => (anchor === 'end' ? Math.max(before, plot.x + width) : Math.min(after, right - width));
  const within = (y: number) => Math.min(bottom, Math.max(plot.y + NOTE_ABOVE, y));
  const free = (anchor: CandleNote['anchor'], y: number) => {
    const x0 = anchor === 'end' ? xOf(anchor) - width : xOf(anchor);
    return candles.every((k) => k.body.x + k.body.w <= x0 || k.body.x >= x0 + width || k.y2 <= y - NOTE_ABOVE || k.y1 >= y + NOTE_BELOW);
  };
  const note = (anchor: CandleNote['anchor'], y: number): CandleNote => ({ index: best.index, delta: best.c - best.o, x: xOf(anchor), y, anchor });
  const middle = within(best.body.y + best.body.h / 2 + 4);
  const sides: CandleNote['anchor'][] = [preferred, preferred === 'end' ? 'start' : 'end'];
  // The nearest place where it covers no candle; none near enough: beside its candle all the same.
  for (let d = 0; d <= NOTE_REACH; d += 4) {
    for (const anchor of sides) {
      for (const y of [within(middle - d), within(middle + d)]) if (free(anchor, y)) return note(anchor, y);
    }
  }
  return note(preferred, middle);
}

/** The key at the right of the candles, in the middle of their height. */
function keyOf(left: number, plot: CandlesLayout['plot']): CandleKey {
  const x = left + 10;
  const y = plot.y + (plot.h - KEY_H) / 2;
  const sample = (top: number, bottom: number): Sample => ({
    x,
    y1: y + top,
    y2: y + bottom,
    body: { x: x - 10, y: y + top + 18, w: 20, h: bottom - top - 36 },
  });
  const word = (dy: number): Point => ({ x: left + KEY_TEXT, y: y + dy });
  return {
    rise: sample(8, 84),
    fall: sample(118, 166),
    max: word(12),
    end: word(30),
    start: word(70),
    min: word(88),
    riseName: word(50),
    fallName: word(146),
  };
}

export function layoutCandles(data: DashboardCandles | undefined, size: CandlesSize, opts: CandlesOptions): CandlesLayout {
  const mini = opts.cells ? opts.cells.w <= 4 && opts.cells.h <= 2 : size.h < 180 && size.w < 400;
  const head = mini ? HEAD_MINI : HEAD;
  const n = data?.cells.length ?? 0;
  const h = Math.max(24, size.h - head - FOOT);
  const plot = { x: L, y: head, w: Math.max(24, size.w - L - R), h, slot: 0 };
  if (n) plot.slot = plot.w / n;
  const cells = data?.cells ?? [];
  const known = cells.filter((c) => c !== null && c !== undefined);
  if (!data || known.length === 0) return { candles: [], grid: [], ticks: [], note: null, key: null, plot, empty: true, cut: false };
  // From zero, or from the lowest when it is below. Values far from zero (farther than they are wide) are drawn over their own range.
  const low = Math.min(...known.map((c) => c.lo));
  const high = Math.max(...known.map((c) => c.hi));
  const cut = low > high - low && high > low;
  const min = cut ? low : Math.min(0, low);
  const max = Math.max(0, high);
  const pad = (max - min) * WICK_PAD || 1;
  const bottom = cut || min < 0 ? min - pad : 0;
  const top = max > 0 || min === 0 ? max + pad : 0;
  const span = top - bottom;
  const sy = (v: number) => head + h - ((v - bottom) / span) * h;
  const step = niceStep(span / Math.min(4, Math.max(1, Math.floor(h / TICK_PITCH))), data.unit, Math.max(top, -bottom));
  const grid: { value: number; y: number }[] = [];
  for (let k = Math.ceil(bottom / step); k * step <= top; k++) grid.push({ value: k * step || 0, y: sy(k * step) }); // never "-0"
  if (opts.labelWidth) plot.x = Math.max(L, Math.ceil(Math.max(0, ...grid.map((g) => opts.labelWidth!(g.value)))) + SCALE_PAD);
  if (cut && opts.cutWidth !== undefined) plot.x = Math.max(plot.x, Math.ceil(opts.cutWidth) + SCALE_PAD);
  const keyW = opts.key === undefined ? 0 : KEY_PAD + KEY_TEXT + Math.ceil(opts.key);
  const keyed = keyW > 0 && h >= KEY_H && size.w - plot.x - R - keyW >= KEY_PLOT_MIN;
  plot.w = Math.max(24, size.w - plot.x - R - (keyed ? keyW : 0));
  plot.slot = plot.w / n;
  const bw = Math.max(1, Math.min(BODY_MAX, plot.slot * BODY_RATIO));
  const candles: Candle[] = [];
  cells.forEach((c, index) => {
    if (!c) return;
    const x = plot.x + (index + 0.5) * plot.slot;
    const up = sy(Math.max(c.o, c.c));
    const down = sy(Math.min(c.o, c.c));
    const bh = Math.max(BODY_MIN_H, down - up);
    candles.push({
      index,
      t: data.from + index * data.step,
      ...c,
      sense: senseOf(c.o, c.c, span, data.worse),
      x,
      y1: sy(c.hi),
      y2: sy(c.lo),
      body: { x: x - bw / 2, y: (up + down - bh) / 2, w: bw, h: bh },
    });
  });
  return {
    candles,
    grid,
    cut,
    ticks: ticksOf(data.from, data.step, n, opts.offset, plot, size.w),
    note: mini ? null : noteOf(candles, data.worse, plot, head + h, opts.noteWidth ?? (() => NOTE_W)),
    key: keyed ? keyOf(plot.x + plot.w + KEY_PAD, plot) : null,
    plot,
    empty: false,
  };
}

/** The candle of the slice under the pointer, over the whole height of the box; null outside and on a slice without point. */
export function hitCandle(layout: CandlesLayout, px: number, py: number): Candle | null {
  const { x, y, w, h, slot } = layout.plot;
  if (!(slot > 0) || px < x || px >= x + w || py < y || py > y + h) return null;
  const index = Math.floor((px - x) / slot);
  return layout.candles.find((c) => c.index === index) ?? null;
}
