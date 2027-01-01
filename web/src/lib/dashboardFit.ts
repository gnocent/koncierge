// The size of an indicator in a dashboard block (0.46), from the measured size of its cell alone: the figure fills the cell in both
// directions (up to ~45 % of the height, within the width), the curve takes the rest. Pure: no DOM, no clock.
import type { FleetTopology } from './api/home.ts';
import { MAX_RACKS } from './fleetMiniature.ts';

const CHAR = 0.6; // width of a character, in font sizes
const MIN_FONT = 18;
const FLOOR_FONT = 6; // the smallest size ever written: never zero or negative
const FRACTION = 0.45;
const FRACTION_ALONE = 0.75; // no curve to share the cell with: the figure fills it (with its line height, about 86 %)
const GAP = 8;
const MIN_CURVE_W = 36;
const MIN_CURVE_H = 16;
const READ_CURVE_W = 72; // the narrowest curve that two texts on one line may leave
const TREND_H = 18; // the line height of `.lines` (Indicators.svelte), the pill included
const TREND_MIN_ROOM = 50;
const LABEL_H = 16;
const LINE_H = 18; // a line of 12 or 13 px of text (the tokens --t1, --t2) and its gap
const LINE_FONT = 13;
/** The width of one character of a line, as `fitIndicator` counts it, px: a measured text is handed to it in these. */
export const LINE_CHAR = CHAR * LINE_FONT;
const TALL_H = 90; // the body of a two-row cell (a one-row cell has about 60 px)
const TALL_W = 200;
const TALL_CURVE = 0.42;

export type IndicatorFit = {
  font: number;
  /** The figure written: the full text, or its short form when even the smallest font does not fit. */
  text: string;
  abbreviated: boolean;
  curve: 'right' | 'below' | 'none';
  curveW: number;
  curveH: number;
  /** The trend pill shows under the figure; otherwise it goes in the bubble. */
  trend: boolean;
  label: boolean;
  /** The exact value (with its unit) shows under an abbreviated figure; otherwise it goes in the bubble. */
  exact: boolean;
  /** The name of the object that holds the maximum shows; otherwise it goes in the bubble. */
  owner: boolean;
  /** One line only under the figure: the pill and the name of the owner share it. */
  beside: boolean;
  /** The label of the reference mark (the first point of the curve) shows; otherwise it goes in the bubble. */
  ref: boolean;
};

/** The extra lines a tile may ask for, by their length in characters (0 or absent: none). The pill is on by default (the arrow of old). */
export type IndicatorLines = { trend?: number | false; exact?: number; owner?: number; ref?: number };

/** A count in the compact notation of the language: « 1,8 M », « 1.8M ». */
export function compactNumber(v: number, lang: string): string {
  return new Intl.NumberFormat(lang, { notation: 'compact', maximumFractionDigits: 1 }).format(v);
}

/** The number of columns that gives the biggest figure when `n` equal cells share `w` × `h`. */
export function gridColumns(n: number, w: number, h: number): number {
  let best = 1;
  let bestScore = -1;
  for (let c = 1; c <= Math.max(1, n); c++) {
    const r = Math.ceil(n / c);
    const score = Math.min(((h - GAP * (r - 1)) / r) * FRACTION, (w - GAP * (c - 1)) / c / (CHAR * 6));
    if (score > bestScore) {
      bestScore = score;
      best = c;
    }
  }
  return best;
}

export function fitIndicator(w: number, h: number, text: string, opts: { short?: string; series: boolean; label: boolean; lines?: IndicatorLines; max?: number }): IndicatorFit {
  const labelH = opts.label ? LABEL_H : 0;
  const hh = Math.max(0, h - labelH);
  const share = opts.series ? FRACTION : FRACTION_ALONE;
  const sizeFor = (s: string, widthLeft: number) => Math.min(opts.max ?? Infinity, hh * share, widthLeft / (CHAR * Math.max(1, s.length)));
  const base = { label: opts.label, trend: false, curveW: 0, curveH: 0, exact: false, owner: false, ref: false, beside: false };
  const settle = (widthLeft: number) => {
    let s = text;
    let f = sizeFor(s, widthLeft);
    if (f < MIN_FONT && opts.short && opts.short.length < s.length) {
      s = opts.short;
      f = sizeFor(s, widthLeft);
    }
    // The floor lifts a small figure to MIN_FONT, but never above the cell (hh) nor below FLOOR_FONT.
    const lift = Math.min(MIN_FONT, widthLeft / (CHAR * s.length), hh);
    return { s, f: Math.max(f, lift, FLOOR_FONT), abbreviated: s !== text };
  };
  // The lines under the figure, in the order they are given up when the room is short: the reference label first, then the name of the
  // owner, then the exact value; the pill stays while it fits. A line is kept if a line of height LINE_H is left (and the curve, when
  // there is one, keeps MIN_CURVE_H) and if it stands in `widthLeft`; the widest kept line is returned.
  const ask = opts.lines ?? {};
  const place = (r: { abbreviated: boolean }, room: number, widthLeft: number, keep: number, order: readonly ('exact' | 'owner' | 'ref')[] = ['exact', 'owner', 'ref']) => {
    const fits = (len: number | undefined) => !!len && len * CHAR * LINE_FONT <= widthLeft;
    const want = {
      exact: r.abbreviated && fits(ask.exact),
      owner: fits(ask.owner),
      ref: fits(ask.ref),
    };
    const out = { exact: false, owner: false, ref: false, width: 0 };
    let left = room - keep;
    for (const k of order) {
      if (!want[k] || left < LINE_H) continue;
      out[k] = true;
      left -= LINE_H;
      out.width = Math.max(out.width, (ask[k] as number) * CHAR * LINE_FONT);
    }
    return { ...out, left };
  };
  const pillW = ask.trend === false ? 0 : (ask.trend ?? 0) * CHAR * LINE_FONT;
  const used = (p: { exact: boolean; owner: boolean; ref: boolean }) => (p.exact ? 1 : 0) + (p.owner ? 1 : 0) + (p.ref ? 1 : 0);
  // Two rows (the body is tall enough and the cell wide enough for a column of curve): the curve takes the right column over the whole
  // height of the body (40 % of the width at least), the figure and its lines stand on the left. The lines are given up reference first,
  // then the exact value, the owner last.
  if (opts.series && hh >= TALL_H && w >= TALL_W) {
    const curveW = Math.floor(w * TALL_CURVE);
    const side = w - GAP - curveW;
    const r = settle(side);
    const room = hh - r.f * 1.15;
    const pill = ask.trend !== false && room >= LINE_H && pillW <= side;
    const p = place(r, room, side, pill ? LINE_H : 0, ['owner', 'exact', 'ref']);
    return { ...base, font: r.f, text: r.s, abbreviated: r.abbreviated, curve: 'right', curveW, curveH: Math.floor(hh), trend: pill, exact: p.exact, owner: p.owner, ref: p.ref };
  }
  if (opts.series && w > 2 * h) {
    const side = w - GAP - MIN_CURVE_W;
    const r = settle(side);
    const room = hh - r.f * 1.15;
    let pill = ask.trend !== false && room >= LINE_H && pillW <= side;
    let p = place(r, room, side, pill ? LINE_H : 0);
    // « The broker with the fullest disk » must say which one. On a single line, the name stands beside the pill where a curve can still be
    // read, and takes its place where it cannot (the curve shows the trend, the bubble says it).
    const ownerW = (ask.owner ?? 0) * CHAR * LINE_FONT;
    const single = pill && ownerW > 0 && !p.owner && !p.exact;
    const beside = single && pillW + 2 * GAP + ownerW + GAP + READ_CURVE_W <= w;
    if (single && !beside && ownerW <= side) {
      pill = false;
      p = place(r, room, side, 0, ['owner', 'exact', 'ref']);
    }
    const lineW = beside ? pillW + 2 * GAP + ownerW : Math.max(p.width, pill ? pillW : 0);
    const curveW = Math.floor(w - GAP - Math.max(r.f * CHAR * r.s.length, lineW));
    if (curveW >= MIN_CURVE_W) return { ...base, font: r.f, text: r.s, abbreviated: r.abbreviated, curve: 'right', curveW, curveH: Math.floor(hh), trend: pill, exact: p.exact, owner: p.owner || beside, ref: p.ref, beside };
  }
  const r = settle(w);
  const room = hh - r.f * 1.15;
  const none = () => {
    const pill = ask.trend !== false && room >= LINE_H && pillW <= w;
    const p = place(r, room, w, pill ? LINE_H : 0);
    return { ...base, font: r.f, text: r.s, abbreviated: r.abbreviated, curve: 'none' as const, trend: pill, exact: p.exact, owner: p.owner, ref: p.ref };
  };
  if (!opts.series) return none();
  // The pill keeps the old rule (the curve under it keeps 34 px); the other lines leave the curve MIN_CURVE_H at least.
  const trend = room >= TREND_MIN_ROOM && ask.trend !== false && pillW <= w;
  const p = place(r, room, w, MIN_CURVE_H + (trend ? TREND_H : 0));
  const curveH = Math.floor(room - (trend ? TREND_H : 0) - used(p) * LINE_H);
  if (curveH < MIN_CURVE_H) return none();
  return { ...base, font: r.f, text: r.s, abbreviated: r.abbreviated, curve: 'below', curveW: Math.floor(w), curveH, trend, exact: p.exact, owner: p.owner, ref: p.ref };
}

export type RowsFit = { shown: number; more: number; pitch: number };

/** `n` rows share `height`: pitch = height / rows, `min` at least, no maximum. What does not fit at `min` is cut from the end, one row
 * less, and a last row says « + N autres » (N: those cut and the `aside` the server set apart). Same rule as the bare bars of AnswerChart. */
export function fitRows(height: number, n: number, min: number, aside: number): RowsFit {
  if (!(height > 0) || n === 0) return { shown: n, more: aside, pitch: min };
  const need = n + (aside > 0 ? 1 : 0);
  if (height / need >= min) return { shown: n, more: aside, pitch: height / need };
  const shown = Math.min(n, Math.max(Math.floor(height / min) - 1, 1));
  return { shown, more: aside + n - shown, pitch: Math.max(min, height / (shown + 1)) };
}

/** The narrowest drawing of the miniature where every rack name stands whole before its dot: the names are written at 12 px in a
 * monospace font (0.6 em a character), 8 px from the side of the rack, and the dot takes the last 14 px. */
export function minMiniWidth(topology: FleetTopology): number {
  const racks = topology.racks.slice(0, MAX_RACKS);
  const R = Math.max(1, racks.length);
  const len = Math.max(0, ...racks.map((r) => r.name.length));
  return Math.max(120, Math.ceil(R * (len * 7.2 + 22) + 12 + (R - 1) * 8));
}

/** The spread of the disks of the brokers that are online and have a measure (a disk at 0 is one); null without any. */
export function diskSpread(topology: FleetTopology | undefined): { min: number; max: number; avg: number } | null {
  const d = (topology?.racks ?? []).flatMap((k) => k.hosts.flatMap((h) => h.brokers.filter((b) => b.online && b.disk !== undefined).map((b) => b.disk as number)));
  if (!d.length) return null;
  return { min: Math.round(Math.min(...d)), max: Math.round(Math.max(...d)), avg: Math.round(d.reduce((a, b) => a + b, 0) / d.length) };
}

/** A card of the cluster state takes this width and height at best; under `CARD_MIN` it is not drawn. */
const CARD_W = 300;
const CARD_H = 190;
export const CARD_MIN = 46;
const CARD_MIN_W = 220;
const CARD_GAP = 4;

/** The grid of the cards of a cluster state in a body of `w` x `h`: the columns that give the cards the most of their best size; when the
 * cards would be under `CARD_MIN` high, the last ones are counted instead. */
export function fitClusterGrid(w: number, h: number, n: number): { cols: number; shown: number; more: number; cardW: number; cardH: number } {
  if (!(w > 0) || !(h > 0) || n < 1) return { cols: 1, shown: n, more: 0, cardW: 0, cardH: 0 };
  const sized = (cols: number, rows: number) => ({ cardW: (w - CARD_GAP * (cols - 1)) / cols, cardH: (h - CARD_GAP * (rows - 1)) / rows });
  const most = Math.max(1, Math.floor((w + CARD_GAP) / (CARD_MIN_W + CARD_GAP)));
  let best = { cols: 1, score: -1 };
  for (let cols = 1; cols <= Math.min(most, n); cols++) {
    const c = sized(cols, Math.ceil(n / cols));
    const score = Math.min(c.cardW / CARD_W, c.cardH / CARD_H);
    if (c.cardH >= CARD_MIN && score > best.score) best = { cols, score };
  }
  if (best.score >= 0) return { cols: best.cols, shown: n, more: 0, ...sized(best.cols, Math.ceil(n / best.cols)) };
  // Too many: the last card says how many are left out.
  const rows = Math.max(1, Math.floor((h + CARD_GAP) / (CARD_MIN + CARD_GAP)));
  const shown = Math.max(1, rows * most - 1);
  return { cols: most, shown, more: n - shown, ...sized(most, rows) };
}

/** The layout of the head of a block at hover, from the width of the head alone (it does not change with the hover): nothing leaves the
 * block, the bar replaces the pastille then the title when the room is short, then shrinks. `goW`: the ↗; `pcW`: the pastille (0: none). */
export type HeadFit = {
  /** all: title, pastille and bar at hover; nopc: the pastille gives way; bar: the title gives way too. */
  mode: 'all' | 'nopc' | 'bar';
  /** 0: buttons of 20 px, gap 4; 1: gap 0; 2: buttons of 16 px too. */
  level: 0 | 1 | 2;
};

const BAR = [126, 110, 82]; // width of the bar of 5 gestures at each level (padding and border included)
const HEAD_GAP = 4;
const MIN_TITLE = 48;

/** The layout of the head of a block at hover, from the width of the head alone (it does not change with the hover): nothing leaves the
 * block, the bar replaces the pastille then the title when the room is short, then shrinks. `goW`: the ↗; `pcW`: the pastille (0: none). */
export function fitHead(hw: number, o: { goW: number; pcW: number; barW?: number }): HeadFit {
  if (!(hw > 0)) return { mode: 'all', level: 0 };
  // `barW`: the bar measured at its full size, when known; the smaller levels keep their gap to it.
  const bar = o.barW && o.barW > 0 ? [o.barW, o.barW - (BAR[0] - BAR[1]), o.barW - (BAR[0] - BAR[2])] : BAR;
  const avail = hw - (o.goW > 0 ? o.goW + HEAD_GAP : 0);
  const pc = o.pcW > 0 ? o.pcW + HEAD_GAP : 0;
  if (avail >= bar[0] + MIN_TITLE + HEAD_GAP + pc) return { mode: 'all', level: 0 };
  if (avail >= bar[0] + MIN_TITLE + HEAD_GAP) return { mode: 'nopc', level: 0 };
  const level = avail >= bar[0] ? 0 : avail >= bar[1] ? 1 : 2;
  return { mode: 'bar', level };
}

const ROOT_PX = 14; // the root size of the application (app.css)
const HEAT_CHAR_PX = 5.4; // a character of the 9 px monospace of the names of a heatmap
const HEAT_PAD_PX = 8; // the right padding of the name (border-box) and a little air

/** The width of the column of the names of a heatmap, in rem: the longest name shown, 2.6 rem at least, 40 % of the block at most. */
export function heatLabelRem(blockW: number, longest: number): number {
  const cap = blockW > 0 ? (blockW * 0.4) / ROOT_PX : 9;
  return Math.max(2.6, Math.min(cap, (longest * HEAT_CHAR_PX + HEAT_PAD_PX) / ROOT_PX));
}

/** The width of the column of the values of a heatmap, in rem: 5.6 rem at least, wide enough for the longest value (10 px text, 6 px a character, 0.5 rem of padding). */
export function heatValueRem(longest: number): number {
  return Math.max(5.6, (longest * 6 + 0.5 * ROOT_PX + 2) / ROOT_PX);
}

/** Does the title say the name, as a whole word (a broker "1" is not named by "broker 10")? No regular expression on the name. */
export function titleNames(title: string, name: string): boolean {
  if (!name) return false;
  const word = (c: string | undefined) => c !== undefined && /[\p{L}\p{N}_]/u.test(c);
  for (let i = title.indexOf(name); i >= 0; i = title.indexOf(name, i + 1)) {
    if (!word(title[i - 1]) && !word(title[i + name.length])) return true;
  }
  return false;
}

/** The sense of a trend pill: a gap whose short form is « 0 » is steady, never « +0 ». */
export function trendSense(trend: number | undefined, brief: (v: number) => string): 'up' | 'down' | 'flat' | undefined {
  if (trend === undefined) return undefined;
  if (trend === 0 || brief(Math.abs(trend)) === '0') return 'flat';
  return trend > 0 ? 'up' : 'down';
}
