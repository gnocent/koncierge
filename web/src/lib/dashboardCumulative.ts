// The drawing of a block of the form cumulative (what a group wrote and read, and the gap between them), from what the server
// answers and the size of the body of the block. Pure: no DOM, no clock, no zone of the machine (the zone is an option).
import type { DashboardCumulative } from './api/dashboard';
import { zoneOffset } from './dashboardEvents.ts';

const TOP = 16; // the room of a figure above the highest point
const FOOT = 20; // the times
const LEFT = 52; // the figures of the scale, « retard »
const RIGHT = 58; // the names of the curves, the worst lag of the strip
const STRIP_H = 46;
const STRIP_SHORT_H = 34;
const SHORT_H = 220; // under this height the strip is the short one
const STRIP_GAP = 12;
const NAME_GAP = 14;
const TEXT_H = 14;
const FIG_W = 112; // « 241,9 k messages » at 12 px, bold
const TIME_W = 150; // « 22 min, jusqu’à 1 h 40 »
const MARK_W = { stopped: 100, back: 120, recreated: 100 };
const ARROW_SHARE = 0.08; // a gap under this share of the plot has no arrows
const ACROSS_MIN = 14; // a shorter horizontal arrow is its two heads only: not drawn
const UPTO = 60; // seconds by which the worst partition must pass the arrow to be written « up to »
const HOLE = 6; // how far the pointer looks for a point when its column has none
const TICK_GAP = 60;
const HOUR = 3600;
const TICK_STEPS = [1, 2, 3, 6, 12, 24, 48, 72, 120].map((h) => h * HOUR);

/** The body in pixels, and the cells of the block: they, not the pixels, say which of the three drawings it is. */
export type CumulativeSize = { w: number; h: number; cols: number; rows: number };
export type CumulativeMode = 'mini' | 'default' | 'maxi';
export type CumulativeOptions = {
  /** The zone of the times at the bottom (see zoneOffset): an IANA name, or minutes east of UTC. Default: UTC. */
  zone?: number | string;
  /** The real widths of the texts, in the font written; without them the room of each is a fixed estimate. */
  widths?: {
    figure: (lag: number) => number;
    across: (a: Pick<CumulativeAcross, 'own' | 'behind' | 'upTo'>) => number;
    mark: (kind: CumulativeMarkShape['kind']) => number;
  };
};

/** A text to write: `y` is its baseline. */
export type CumulativeText = { x: number; y: number; anchor: 'start' | 'end' };

/** One column of the answer. `t` in Unix seconds (that of the worst sample in its column); null values: no point. */
export type CumulativeColumn = { x: number; t: number; written: number | null; read: number | null; yWritten: number | null; yRead: number | null };

export type CumulativeAcross = {
  /** From the arrow head (where the writes had already reached what is read at the worst) to the vertical arrow. */
  x1: number;
  x2: number;
  y: number;
  /** Too short to be drawn: the text alone. */
  line: boolean;
  /** The start is before the window: the line has no head, and no duration of its own. */
  cut: boolean;
  /** The length of the arrow in seconds; null when cut. */
  own: number | null;
  /** The delay of the worst partition in seconds; null when not measured. */
  behind: number | null;
  /** Write « up to » and `behind` after `own`. */
  upTo: boolean;
  text: CumulativeText;
};

export type CumulativeMarkShape = {
  kind: DashboardCumulative['marks'][number]['kind'];
  topic: string;
  t: number;
  to: number;
  /** A zone from x1 to x2 for a stopped reader; x1 = x2 for the two others. */
  x1: number;
  x2: number;
  /** Where its text goes, centred; null when there is no room: the sign alone. */
  text: { x: number; y: number } | null;
};

export type CumulativeLayout = {
  empty: boolean;
  mode: CumulativeMode;
  /** The box of the curves. */
  plot: { x: number; y: number; w: number; h: number };
  yTicks: { v: number; y: number }[];
  xTicks: { t: number; x: number; kind: 'hour' | 'day' }[];
  columns: CumulativeColumn[];
  /** The paths, cut at the holes. `area` lies under the reads. */
  written: string;
  read: string;
  gap: string;
  area: string;
  /** The points with a hole (or the end) on both sides: a path does not show them. */
  dots: { x: number; y: number; curve: 'written' | 'read' }[];
  /** The names at the end of the curves. */
  names: { x: number; written: number; read: number } | null;
  /** Caught up: no lag at the worst, or one under 0.1 % of what was written that is at most 5 minutes old, with no stop. */
  flat: boolean;
  /** The figure of the worst lag beside the curves; null when it is not written there. */
  figure: (CumulativeText & { lag: number }) | null;
  down: { x: number; y1: number; y2: number } | null;
  across: CumulativeAcross | null;
  /** The lag unfolded on its own scale, under the curves; absent in mini. `worst` is null when flat or unknown. */
  strip: { y0: number; h: number; line: string; area: string; worst: { x: number; y: number; lag: number } | null } | null;
  marks: CumulativeMarkShape[];
};

export const modeOfCumulative = (cols: number, rows: number): CumulativeMode => (cols < 6 ? 'mini' : cols >= 12 && rows >= 4 ? 'maxi' : 'default');

const n1 = (v: number) => Math.round(v * 10) / 10;
const pt = (p: [number, number]) => `${n1(p[0])},${n1(p[1])}`;
const line = (p: [number, number][]) => `M${p.map(pt).join(' L')}`;
const closed = (top: [number, number][], y: number) => `${line(top)} L${pt([top[top.length - 1][0], y])} L${pt([top[0][0], y])} Z`;

/** The round step that cuts `span` in four at most. Messages are counted whole: no step under 1 or with a half. */
function niceStep(span: number): number {
  const e = Math.max(1, 10 ** Math.floor(Math.log10(span / 4)));
  return [1, 2, 2.5, 5, 10].map((m) => m * e).find((s) => Number.isInteger(s) && span / s <= 4) ?? 10 * e;
}

/** Round local times (seconds), far enough apart to be written. */
function timeTicks(from: number, to: number, w: number, zone: number | string): { t: number; kind: 'hour' | 'day' }[] {
  if (!(to > from)) return [];
  const step = TICK_STEPS.find((s) => (w * s) / (to - from) >= TICK_GAP) ?? TICK_STEPS[TICK_STEPS.length - 1];
  const offset = (t: number) => zoneOffset(t * 1000, zone) * 60;
  const out: { t: number; kind: 'hour' | 'day' }[] = [];
  for (let k = Math.ceil((from + offset(from)) / step); out.length < 50; k++) {
    // A local time to an instant: one more turn settles the offset near a change of hour.
    const t = k * step - offset(k * step - offset(k * step));
    if (t > to) break;
    // A local hour that does not exist gives the instant of the next one.
    if (t >= from && t !== out[out.length - 1]?.t) out.push({ t, kind: step < 24 * HOUR ? 'hour' : 'day' });
  }
  return out;
}

export function layoutCumulative(data: DashboardCumulative | undefined, size: CumulativeSize, opts: CumulativeOptions = {}): CumulativeLayout {
  const mode = modeOfCumulative(size.cols, size.rows);
  const n = data?.written.length ?? 0;
  const present = (i: number) => data?.written[i] != null && data.read[i] != null;
  const at = Array.from({ length: n }, (_, i) => i).filter(present);
  const pw = Math.max(1, size.w - LEFT - RIGHT);
  const stripH = mode === 'mini' ? 0 : size.h < SHORT_H ? STRIP_SHORT_H : STRIP_H;
  const bottom = Math.max(TOP + 1, size.h - FOOT - (stripH ? stripH + STRIP_GAP : 0));
  const ph = bottom - TOP;
  const none: CumulativeLayout = {
    empty: true, mode, plot: { x: LEFT, y: TOP, w: pw, h: ph }, yTicks: [], xTicks: [], columns: [], written: '', read: '', gap: '', area: '',
    dots: [], names: null, flat: false, figure: null, down: null, across: null, strip: null, marks: [],
  };
  if (!data || data.state !== 'ok' || at.length === 0) return none;

  const written = data.written as number[];
  const read = data.read as number[];
  const worst = data.worst;
  const wi = worst ? Math.min(n - 1, Math.max(0, Math.floor((worst.t - data.from) / data.step))) : -1;
  const lo = Math.min(0, ...at.map((i) => read[i]));
  const most = Math.max(...at.map((i) => written[i]));
  const hi = most > lo ? most + (most - lo) * 0.05 : lo + 10;
  // A single column stands at the right: it is now.
  const xc = (col: number) => LEFT + (n > 1 ? (col / (n - 1)) * pw : pw);
  const xt = (t: number) => xc(Math.min(n - 1, Math.max(0, (t - data.from) / data.step)));
  const y = (v: number) => bottom - ((v - lo) / (hi - lo)) * ph;

  const columns: CumulativeColumn[] = Array.from({ length: n }, (_, i) => {
    const p = present(i);
    return {
      x: xc(i), t: i === wi ? worst!.t : data.from + i * data.step,
      written: p ? written[i] : null, read: p ? read[i] : null, yWritten: p ? y(written[i]) : null, yRead: p ? y(read[i]) : null,
    };
  });
  const runs: number[][] = [];
  for (const i of at) {
    const last = runs[runs.length - 1];
    if (last && last[last.length - 1] === i - 1) last.push(i);
    else runs.push([i]);
  }
  const dots: CumulativeLayout['dots'] = [];
  let wp = '', rp = '', gap = '', area = '';
  for (const run of runs) {
    const w: [number, number][] = run.map((i) => [xc(i), y(written[i])]);
    const r: [number, number][] = run.map((i) => [xc(i), y(read[i])]);
    if (run.length === 1) {
      dots.push({ x: w[0][0], y: w[0][1], curve: 'written' }, { x: r[0][0], y: r[0][1], curve: 'read' });
      continue;
    }
    wp += line(w);
    rp += line(r);
    gap += `${line(w)} L${[...r].reverse().map(pt).join(' L')} Z`;
    area += closed(r, bottom);
  }

  // The two names at the end of the curves, kept apart and above the bottom.
  const last = at[at.length - 1];
  let nw = y(written[last]);
  let nr = Math.max(y(read[last]), nw + NAME_GAP);
  if (nr > bottom) {
    nr = bottom;
    nw = Math.min(nw, bottom - NAME_GAP);
  }

  // A share alone hides a long delay on a long window: its age and the stops say it too.
  const small = !!worst && worst.lag < 0.001 * most && (worst.behind ?? 0) <= 300 && !data.marks.some((m) => m.kind === 'stopped');
  const flat = !!worst && (worst.lag <= 0 || small);

  // The worst moment: its figure, and in the two larger sizes the arrows when the gap is tall enough to hold them.
  let figure: CumulativeLayout['figure'] = null;
  let down: CumulativeLayout['down'] = null;
  let across: CumulativeAcross | null = null;
  let figureW = FIG_W;
  let acrossW = TIME_W;
  if (worst && !flat && present(wi)) {
    figureW = opts.widths?.figure(worst.lag) ?? FIG_W;
    const x = xc(wi);
    const top = y(written[wi]);
    const low = y(read[wi]);
    const arrows = mode !== 'mini' && low - top >= ARROW_SHARE * ph;
    // Above and before the highest point, the curves (which rise) leave the room free.
    const before = x - 6 - figureW >= LEFT;
    const slim = low - top < 44;
    if (arrows || mode === 'mini') {
      figure = before
        ? { lag: worst.lag, x: x - 6, y: Math.max(TEXT_H, top - 8), anchor: 'end' }
        : { lag: worst.lag, x: x + 8, y: Math.min(bottom - 3, slim ? low + 17 : (top + low) / 2 + 4), anchor: 'start' };
    }
    if (arrows) {
      down = { x, y1: low, y2: top };
      const v = read[wi];
      let k = wi; // the first present column after j
      let col: number | null = null;
      for (let j = wi; j >= 0 && col === null; j--) {
        if (!present(j)) continue;
        if (written[j] <= v) col = written[k] > written[j] ? j + ((v - written[j]) / (written[k] - written[j])) * (k - j) : j;
        k = j;
      }
      // The columns place the head; the duration is the server's, which knows the samples.
      const x1 = col === null ? LEFT : xc(col);
      const own = worst.own;
      const cut = own === null;
      // Under the reads, after the arrow; before it when the frame ends, above the line when the bottom is too near.
      const room = low + 17 <= bottom;
      const what = { own, behind: worst.behind, upTo: own !== null && worst.behind !== null && worst.behind - own > UPTO };
      acrossW = opts.widths?.across(what) ?? TIME_W;
      const after = x + 4 + acrossW <= size.w;
      let ty = room ? low + 16 : low - 7;
      if (room && after && figure && !before && Math.abs(figure.y - ty) < TEXT_H) ty = figure.y + TEXT_H;
      const text: CumulativeText = room && after ? { x: x + 4, y: ty, anchor: 'start' } : { x: Math.max(LEFT + acrossW, x - 10), y: ty, anchor: 'end' };
      across = {
        x1, x2: x, y: low, line: x - x1 >= ACROSS_MIN, cut, ...what, text,
      };
    }
  }

  let strip: CumulativeLayout['strip'] = null;
  if (stripH) {
    const y0 = bottom + STRIP_GAP + stripH;
    const lag = (i: number) => written[i] - read[i];
    const max = Math.max(1, ...at.map(lag)) * 1.08;
    const sy = (v: number) => y0 - (flat ? 0 : (Math.max(0, v) / max) * (stripH - 4));
    let sl = '', sa = '';
    for (const run of runs) {
      const p: [number, number][] = run.map((i) => [xc(i), sy(lag(i))]);
      // A lone point is a short dash: it must show here too.
      if (p.length === 1) p.push([p[0][0] + 1, p[0][1]]);
      sl += line(p);
      sa += closed(p, y0);
    }
    strip = { y0, h: stripH, line: sl, area: sa, worst: worst && !flat && present(wi) ? { x: xc(wi), y: sy(worst.lag), lag: worst.lag } : null };
  }

  // The texts of the marks, the most recent first; one that would cover another text is left out. A stop is written where it starts, or
  // at the bottom of its zone when the figure of the worst takes the top.
  const taken: { a: number; b: number; y: number }[] = [];
  const take = (q: CumulativeText, width: number) => taken.push(q.anchor === 'end' ? { a: q.x - width, b: q.x, y: q.y } : { a: q.x, b: q.x + width, y: q.y });
  if (figure) take(figure, figureW);
  if (across) take(across.text, acrossW);
  const marks: CumulativeMarkShape[] = data.marks.map((m) => {
    const x2 = xt(m.to);
    return { kind: m.kind, topic: m.topic, t: m.t, to: m.to, x1: m.kind === 'stopped' ? xt(m.t) : x2, x2, text: null };
  });
  if (mode !== 'mini') {
    for (const m of [...marks].sort((a, b) => b.to - a.to)) {
      const half = (opts.widths?.mark(m.kind) ?? MARK_W[m.kind]) / 2;
      if (2 * half > pw) continue;
      const mid = Math.min(LEFT + pw - half, Math.max(LEFT + half, (m.x1 + m.x2) / 2));
      const wide = m.kind === 'stopped' && m.x2 - m.x1 >= 2 * half + 8;
      const spots = wide ? [{ x: m.x1 + half + 4, y: TOP + 12 }, { x: mid, y: bottom - 8 }] : [{ x: mid, y: TOP + 12 }];
      const spot = spots.find((q) => !taken.some((r) => Math.abs(r.y - q.y) < TEXT_H && q.x - half < r.b + 4 && q.x + half > r.a - 4));
      if (!spot) continue;
      taken.push({ a: spot.x - half, b: spot.x + half, y: spot.y });
      m.text = spot;
    }
  }

  const step = niceStep(hi - lo);
  const yTicks: CumulativeLayout['yTicks'] = [];
  for (let k = Math.ceil(lo / step); k * step <= hi; k++) {
    const v = k * step || 0; // never « -0 »
    yTicks.push({ v, y: y(v) });
  }
  const xTicks = timeTicks(data.from, data.from + (n - 1) * data.step, pw, opts.zone ?? 0)
    .map((q) => ({ ...q, x: xt(q.t) }))
    .filter((q) => q.x >= LEFT + 16 && q.x <= LEFT + pw - 16);

  return {
    ...none, empty: false, yTicks, xTicks, columns, written: wp, read: rp, gap, area, dots,
    names: { x: LEFT + pw + 6, written: nw, read: nr }, flat, figure, down, across, strip, marks,
  };
}

/** The column under the pointer (its index in `columns`), from the x of the pointer in the body; null outside the plot. */
export function hitCumulative(l: CumulativeLayout, x: number): number | null {
  const n = l.columns.length;
  if (n === 0 || x < l.plot.x - 4 || x > l.plot.x + l.plot.w + 4) return null;
  if (n === 1) return 0;
  const i = Math.min(n - 1, Math.max(0, Math.round(((x - l.plot.x) / l.plot.w) * (n - 1))));
  // A collection missed leaves a hole of a pixel or two: the reading stays on the nearest point, instead of going out and in.
  for (let d = 0; d < n; d++) {
    const near = [i - d, i + d].filter((k) => l.columns[k] && (d === 0 || Math.abs(l.columns[k].x - x) <= HOLE));
    if (!near.length) return null;
    const hit = near.filter((k) => l.columns[k].written !== null).sort((p, q) => Math.abs(l.columns[p].x - x) - Math.abs(l.columns[q].x - x))[0];
    if (hit !== undefined) return hit;
  }
  return null;
}
