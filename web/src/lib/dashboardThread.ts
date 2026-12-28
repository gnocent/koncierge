// The drawing of a block of the form thread, from the thread the server answers and the size of the block: the mode, the shared scale, the
// reference of the lag, the paths and the figures of the left column. Pure: no DOM, no clock (the UTC offset is a parameter).
import type { DashboardThread } from './api/dashboard';
import { hourTicks, lens, niceScale, resample, ribbon, type Cells, type Ribbon, type Win } from './fil.ts';

const LEFT_DEFAULT = 132; // the column of the figures, at the default size
const LEFT_MAXI = 196;
const TOP = 4;
/** A block of two rows writes the peak of the lag above its drawing, never over a crest. */
const HEAD_MINI = 16;
const FOOT = 18; // the room of the hour ticks under the plot
const SIDE = 6;
const NARROW = 500; // under this width the column of the figures is a quarter of the block, not 30 %

const LENS_SHARE = 0.4; // the lens at its fullest is this share of the height of a side
const MAXI_READERS = 3;
const PROD_SHARE = 0.3; // maxi: the share of the plot height of the production above the first band
/** The lag is measured against at least this many seconds of production (a lag of two seconds is a thin line, not a full lens). */
const LAG_SECONDS = 60;

export type ThreadMode = 'mini' | 'default' | 'maxi';
type Reader = DashboardThread['readers'][number];

/** The mode of a block of `cols` × `rows` cells: under 3 rows is mini (whatever its width), 12×4 and over is maxi, the rest the default. */
export function threadMode(cols: number, rows: number): ThreadMode {
  if (rows < 3) return 'mini';
  if (cols >= 12 && rows >= 4) return 'maxi';
  return 'default';
}

/** The readers drawn, the most behind first (the first on a tie): none for a thread without reader, one for mini and default, three at most for maxi. */
export function shownReaders(readers: Reader[], mode: ThreadMode): Reader[] {
  const ranked = readers.map((r, i) => ({ r, i })).sort((a, b) => (b.r.lag_unknown ? 0 : b.r.lag_now) - (a.r.lag_unknown ? 0 : a.r.lag_now) || a.i - b.i).map((e) => e.r);
  return ranked.slice(0, mode === 'maxi' ? MAXI_READERS : 1);
}

const finite = (cells: Cells) => cells.filter((v): v is number => v != null && isFinite(v));
const maxOf = (cells: Cells) => finite(cells).reduce((m, v) => Math.max(m, v), 0);
/** The last cell that has a measure, null when none. */
export function lastValue(cells: Cells): number | null {
  for (let i = cells.length - 1; i >= 0; i--) if (cells[i] != null) return cells[i];
  return null;
}

/** The thickness reference of the lag: the strongest lag of the series, and at least 60 s of the mean production. */
export function lagReference(lags: Cells[], produced: Cells): number {
  const v = finite(produced);
  const mean = v.length ? v.reduce((s, c) => s + c, 0) / v.length : 0;
  return Math.max(...lags.map(maxOf), LAG_SECONDS * mean);
}

/** A reader that no longer reads (state Empty or Dead). */
export const isStopped = (r: Reader) => r.state === 'Empty' || r.state === 'Dead';

/** The lag still climbs on the window: its last measure is above its first. */
export function lagRising(cells: Cells): boolean {
  const v = finite(cells);
  return v.length > 1 && v[v.length - 1] > v[0];
}

/** One band of reading: its axis, the reading hanging under it, the lag lens on it, its figures. */
export interface ThreadBand {
  reader: Reader;
  axisY: number;
  /** The height of the reading under the axis. */
  half: number;
  read: Ribbon;
  lag: string;
  readNow: number | null;
  /** Null: the lag is not read. */
  lagNow: number | null;
  /** The highest lag of the window (null: no measure). */
  lagPeak: number | null;
  /** The time of the first column of the peak, unix seconds (null: no measure). */
  lagPeakAt: number | null;
  stopped: boolean;
  /** Stopped and its lag still rises. */
  rising: boolean;
  partial: boolean;
}

export interface ThreadModel {
  mode: ThreadMode;
  /** No cell has a measure on the window, or the object is gone: nothing to draw. */
  empty: boolean;
  /** The object is gone. */
  lost: boolean;
  /** The block follows a group: its number of topics (0: a topic). */
  topics: number;
  /** The readers drawn (the most behind first; three at most in maxi, one otherwise; none for a group's topics list); `more` counts those not drawn. */
  readers: Reader[];
  more: number;
  /** The plot, in pixels in the body; the paths are relative to its left (draw them in a group translated by `plot.x`). */
  plot: { x: number; y: number; w: number; h: number };
  /** The axis of the production and the height of its side (in maxi, the production only; the bands have their own). */
  axisY: number;
  half: number;
  win: Win;
  scale: { max: number; ticks: number[] };
  lref: number;
  produced: Ribbon;
  /** The first band's reading and lens (same as `bands[0]`), kept for the default size. */
  read: Ribbon;
  lag: string;
  /** One band per reader drawn (none without reader). */
  bands: ThreadBand[];
  /** The production curve is a partial one. */
  partial: boolean;
  /** The curve drawn follows only `n` series of `of` (the production's, else the first band's). */
  partialOf: { n: number; of: number } | null;
  /** The production is not served (`na`). */
  producedNa: boolean;
  /** The highest production of the window (null: no measure). */
  producedPeak: number | null;
  /** The hour ticks, `x` relative to the plot. */
  ticks: { col: number; x: number; label: string }[];
  /** The series on the columns of the window (null: no measure), for the reading under the pointer. */
  series: { produced: Cells; reads: Cells[]; lags: Cells[] };
  /** The figures of the left column: last produced, last read, lag now (null: no measure, no reader). */
  values: { produced: number | null; read: number | null; lag: number | null };
}

const none: Ribbon = { segments: [], gaps: [] };

/** The model of a thread in `width` × `height` pixels and `cols` × `rows` cells; `offsetMin` is the UTC offset for the hour ticks. */
export function layoutThread(thread: DashboardThread, width: number, height: number, cols: number, rows: number, offsetMin: number | ((t: number) => number) = 0): ThreadModel {
  const mode = threadMode(cols, rows);
  const topics = thread.topics ?? 0;
  // A group lists no readers: it says how many topics it reads, and its reading is drawn as one band.
  const shown = shownReaders(thread.readers ?? [], topics > 0 ? 'default' : mode);
  const n = Math.max(thread.produced?.cells?.length ?? 0, ...shown.map((r) => Math.max(r.read?.cells?.length ?? 0, r.lag?.cells?.length ?? 0)));
  const win: Win = { from: thread.from, step: thread.step, cols: n };
  const prod = resample(thread.produced?.cells ?? [], thread.from, thread.step, win);
  const reads = shown.map((r) => resample(r.read?.cells ?? [], thread.from, thread.step, win));
  const lags = shown.map((r) => resample(r.lag?.cells ?? [], thread.from, thread.step, win));

  const W = Math.max(0, isFinite(width) ? width : 0), H = Math.max(0, isFinite(height) ? height : 0);
  const left = mode === 'mini' ? 0 : Math.min(mode === 'maxi' ? LEFT_MAXI : LEFT_DEFAULT, Math.round(W * (W < NARROW ? 0.24 : 0.3)));
  const top = TOP + (mode === 'mini' && shown.length > 0 ? HEAD_MINI : 0);
  const plot = { x: left, y: top, w: Math.max(0, W - left - SIDE), h: Math.max(0, H - top - FOOT) };
  const multi = mode === 'maxi' && shown.length > 0;
  const half = multi ? plot.h * PROD_SHARE : plot.h / 2;
  const axisY = plot.y + half;
  const scale = niceScale(Math.max(maxOf(prod), ...reads.map(maxOf)));
  const lref = lagReference(lags, prod);
  const empty = !!thread.lost || (finite(prod).length === 0 && reads.every((r) => finite(r).length === 0));
  const drawn = !empty && n > 0 && plot.w > 0 && plot.h > 0;

  const bh = multi ? (plot.h - half) / shown.length : 0;
  const bands: ThreadBand[] = shown.map((reader, i) => {
    const bAxis = multi ? axisY + i * bh + bh * 0.3 : axisY;
    const bHalf = multi ? bh * 0.65 : half;
    const lensHalf = multi ? bh * 0.22 : half * LENS_SHARE;
    const stopped = isStopped(reader);
    return {
      reader, axisY: bAxis, half: bHalf,
      read: drawn ? ribbon(reads[i], -1, win, plot.w, bAxis, bHalf, scale.max) : none,
      lag: drawn ? lens(lags[i], win, plot.w, bAxis, lensHalf, lref || 1) : '',
      readNow: lastValue(reads[i]), lagNow: reader.lag_unknown ? null : reader.lag_now,
      lagPeak: finite(lags[i]).length ? maxOf(lags[i]) : null,
      lagPeakAt: finite(lags[i]).length ? win.from + lags[i].indexOf(maxOf(lags[i])) * win.step : null,
      stopped, rising: stopped && lagRising(lags[i]),
      partial: !!reader.read?.partial || !!reader.lag?.partial,
    };
  });

  let ticks = drawn ? hourTicks(win, offsetMin, plot.w) : [];
  if (mode === 'mini' && ticks.length > 2) ticks = [ticks[0], ticks[ticks.length - 1]];
  const b0 = bands[0];
  const partialOf = thread.produced?.partial ?? bands.map((b) => b.reader.read?.partial ?? b.reader.lag?.partial).find((x) => !!x) ?? null;
  return {
    mode, empty, lost: !!thread.lost, topics, readers: shown, more: Math.max(0, (thread.more ?? 0) + (thread.readers?.length ?? 0) - shown.length), plot, axisY, half, win, scale, lref,
    produced: drawn ? ribbon(prod, 1, win, plot.w, axisY, half, scale.max) : none,
    read: b0?.read ?? none, lag: b0?.lag ?? '', bands,
    partial: !!thread.produced?.partial,
    partialOf: partialOf ? { n: partialOf.n, of: partialOf.of } : null,
    producedNa: !!thread.produced?.na,
    producedPeak: finite(prod).length ? maxOf(prod) : null,
    series: { produced: prod, reads, lags },
    ticks,
    values: { produced: lastValue(prod), read: b0 ? b0.readNow : null, lag: b0 ? b0.lagNow : null },
  };
}

/** The column of the window under a pointer at `px` pixels from the left of the plot (null: outside the plot or no column). */
export function columnAt(px: number, plotW: number, cols: number): number | null {
  if (!(plotW > 0) || cols <= 0 || !isFinite(px) || px < 0 || px > plotW) return null;
  return Math.min(cols - 1, Math.floor((px / plotW) * cols));
}

/** What the thread says at a column: its time (unix seconds), the production, and for each reader drawn the reading and the lag (null: no measure, never 0). */
export interface ThreadReading {
  at: number;
  produced: number | null;
  readers: { name: string; read: number | null; lag: number | null }[];
}
export function readingAt(m: ThreadModel, col: number): ThreadReading | null {
  if (!Number.isInteger(col) || col < 0 || col >= m.win.cols) return null;
  const v = (cells: Cells) => (cells[col] == null ? null : cells[col]);
  return {
    at: m.win.from + col * m.win.step,
    produced: v(m.series.produced),
    readers: m.bands.map((b, i) => ({ name: b.reader.name, read: v(m.series.reads[i] ?? []), lag: v(m.series.lags[i] ?? []) })),
  };
}

/** The strip of the plot of band `i`, in pixels in the body: the reading side under the axis (a share of the height of the bands in maxi). */
export function bandRect(m: ThreadModel, i: number): { y: number; h: number } {
  if (m.mode === 'maxi') {
    const bh = (m.plot.h - m.half) / Math.max(1, m.bands.length);
    return { y: m.axisY + i * bh, h: bh };
  }
  return { y: m.axisY, h: m.half };
}

/** The room under a baseline that the next group's title needs: a line is kept only when it ends this far above the next title's baseline. */
export const LEGEND_GAP = 15;
/** Under this width of the left column the figures drop their word (« 47,3 k msg », not « retard 47,3 k msg »): the colour already says it. */
export const LEGEND_SHORT = 110;

/** The short form of the figures of the left column: true when the column is narrower than LEGEND_SHORT. */
export const legendShort = (colW: number) => colW < LEGEND_SHORT;

/** How many of the lines of a group are written, in the order of priority (title, value, then the others): those whose baseline is at or above `limit`, the title always. */
export function legendKeep(baselines: number[], limit: number): number {
  let n = 0;
  while (n < baselines.length && baselines[n] <= limit) n++;
  return baselines.length ? Math.max(1, n) : 0;
}

/**
 * The lines of the left column that fit the measured height, group by group: the production, then each reader's band (the lag; in the default
 * size the reading is a group of its own: `read`). A group writes only the lines that end above the next group's title; the last group, above
 * the foot of the block `h`. A line is in the priority order of its group: the counts say how many of its first lines are written.
 */
export function legendPlan(m: ThreadModel, h: number): { prod: number; bands: number[]; read: number } {
  const maxi = m.mode === 'maxi';
  const a0 = m.axisY - m.half * 0.55;
  const foot = h - 4;
  const bandLines = (b: ThreadBand) => {
    const y = maxi ? b.axisY : m.axisY;
    const base = [y - 2, y + 14, y + 30];
    if (b.stopped) base.push(y + 46);
    if (b.stopped && b.rising) base.push(y + 60);
    return base;
  };
  if (!maxi) {
    const b = m.bands[0];
    const readY = m.axisY + m.half * 0.55;
    const prodLimit = (b ? m.axisY - 2 : m.axisY + 18) - LEGEND_GAP;
    const read = b ? legendKeep([readY, readY + 16], foot) : 0;
    return { prod: legendKeep([a0, a0 + 16], prodLimit), bands: b ? [legendKeep(bandLines(b), readY - LEGEND_GAP)] : [], read };
  }
  const prodBase = [a0, a0 + 16];
  if (m.producedPeak !== null && !m.producedNa) prodBase.push(a0 + 32);
  const nextTitle = m.bands[0] ? m.bands[0].axisY - 2 : m.axisY + 18;
  return {
    prod: legendKeep(prodBase, nextTitle - LEGEND_GAP),
    bands: m.bands.map((b, i) => {
      const next = m.bands[i + 1] ? m.bands[i + 1].axisY - 2 - LEGEND_GAP : m.more > 0 ? h - 22 - LEGEND_GAP : foot;
      return legendKeep(bandLines(b), next);
    }),
    read: 0,
  };
}
