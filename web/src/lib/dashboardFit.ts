// The size of an indicator in a dashboard block (0.46), from the measured size of its cell alone: the figure fills the cell in both
// directions (up to ~45 % of the height, within the width), the curve takes the rest. Pure: no DOM, no clock.
import type { FleetTopology } from './api/home.ts';
import { MAX_RACKS, layoutMiniature } from './fleetMiniature.ts';

const CHAR = 0.6; // width of a character, in font sizes
const MIN_FONT = 18;
const FLOOR_FONT = 6; // the smallest size ever written: never zero or negative
const FRACTION = 0.45;
const FRACTION_ALONE = 0.75; // no curve to share the cell with: the figure fills it (with its line height, about 86 %)
const GAP = 8;
const MIN_CURVE_W = 36;
const MIN_CURVE_H = 16;
const TREND_H = 16;
const TREND_MIN_ROOM = 50;
const LABEL_H = 16;

export type IndicatorFit = {
  font: number;
  /** The figure written: the full text, or its short form when even the smallest font does not fit. */
  text: string;
  abbreviated: boolean;
  curve: 'right' | 'below' | 'none';
  curveW: number;
  curveH: number;
  /** The trend shows under the figure; otherwise it goes in the bubble. */
  trend: boolean;
  label: boolean;
};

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

export function fitIndicator(w: number, h: number, text: string, opts: { short?: string; series: boolean; label: boolean }): IndicatorFit {
  const labelH = opts.label ? LABEL_H : 0;
  const hh = Math.max(0, h - labelH);
  const share = opts.series ? FRACTION : FRACTION_ALONE;
  const sizeFor = (s: string, widthLeft: number) => Math.min(hh * share, widthLeft / (CHAR * Math.max(1, s.length)));
  const base = { label: opts.label, trend: false, curveW: 0, curveH: 0 };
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
  if (opts.series && w > 2 * h) {
    const r = settle(w - GAP - MIN_CURVE_W);
    const curveW = Math.floor(w - GAP - r.f * CHAR * r.s.length);
    if (curveW >= MIN_CURVE_W) return { ...base, font: r.f, text: r.s, abbreviated: r.abbreviated, curve: 'right', curveW, curveH: Math.floor(hh) };
  }
  const r = settle(w);
  if (!opts.series) return { ...base, font: r.f, text: r.s, abbreviated: r.abbreviated, curve: 'none' };
  const room = hh - r.f * 1.15;
  const trend = room >= TREND_MIN_ROOM;
  const curveH = Math.floor(room - (trend ? TREND_H : 0));
  if (curveH < MIN_CURVE_H) return { ...base, font: r.f, text: r.s, abbreviated: r.abbreviated, curve: 'none' };
  return { ...base, font: r.f, text: r.s, abbreviated: r.abbreviated, curve: 'below', curveW: Math.floor(w), curveH, trend };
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

const ROW_FONT = [12, 15, 18, 24, 24];
const SEC_FONT = [12, 13, 15, 18, 24];
const MINI_RATIO = 3.3;

/** The box of a miniature: its size on screen and the width of its own drawing (the layout of the racks depends on it). */
export type MiniBox = { w: number; h: number; width: number };
export type MiniFit = (availW: number, availH: number) => MiniBox;

/** The miniature of a cluster at the biggest scale that stays in the room it is given, proportions kept: the drawing is laid out at the
 * width that suits that room best (a narrow one gives taller racks) then scaled, by 2.5 at most. */
/** The narrowest drawing of the miniature where every rack name stands whole before its dot: the names are written at 12 px in a
 * monospace font (0.6 em a character), 8 px from the side of the rack, and the dot takes the last 14 px. */
export function minMiniWidth(topology: FleetTopology): number {
  const racks = topology.racks.slice(0, MAX_RACKS);
  const R = Math.max(1, racks.length);
  const len = Math.max(0, ...racks.map((r) => r.name.length));
  return Math.max(120, Math.ceil(R * (len * 7.2 + 22) + 12 + (R - 1) * 8));
}

export function fitMiniature(topology: FleetTopology, aw: number, ah: number): MiniBox {
  const min = minMiniWidth(topology);
  if (!(aw > 0) || !(ah > 0)) return { w: 0, h: 0, width: min };
  let best = { k: 0, W: min, H: layoutMiniature(topology, min).height };
  for (let W = min; W <= Math.max(min, Math.ceil(aw)); W += 10) {
    const H = layoutMiniature(topology, W).height;
    const k = Math.min(aw / W, ah / H, 2.5);
    if (k >= best.k - 1e-9) best = { k, W, H };
  }
  return { w: Math.floor(best.W * best.k), h: Math.floor(best.H * best.k), width: best.W };
}

const defaultMini: MiniFit = (aw, ah) => {
  const w = Math.max(0, Math.min(aw, ah * MINI_RATIO));
  return { w, h: w / MINI_RATIO, width: Math.max(1, Math.round(w)) };
};

export type ClusterRowIn = {
  nameLen: number;
  pillLen: number;
  causeLen: number;
  /** Length of the freshness when it is written out (late or unknown); 0: a green dot, the text only in its bubble. */
  freshLen: number;
  hasMini: boolean;
  size: number;
};
export type ClusterRowFit = {
  /** one: name, miniature, level + phrase, freshness side by side; two: name, level, freshness above, miniature and phrase side by side below;
   * stack: the same above, the miniature as wide as the row, the phrase under it. */
  layout: 'one' | 'two' | 'stack';
  /** The width the name has: it is cut in the middle only when it is wider. */
  nameAvail: number;
  miniW: number;
  miniH: number;
  /** Width of the drawing of the miniature (see fitMiniature). */
  miniWidth: number;
  /** Lines the phrase may take before it is shortened with « … » (1 or 2): the box of the phrase has the height of these lines. */
  causeLines: 1 | 2;
};

/** The layout of one cluster row of the dashboard from the measured size of the row (border box): the name comes first and is cut only
 * when no layout leaves it whole; among the layouts that keep it whole, the one that gives the miniature the most room wins, so that a tall
 * row is filled and not left half empty. Pure, estimated widths; `mini` gives the real box of the miniature for a room. */
export function fitClusterRow(w: number, h: number, i: ClusterRowIn, mini: MiniFit = defaultMini): ClusterRowFit {
  const size = Math.min(4, Math.max(0, i.size));
  const fr = ROW_FONT[size];
  const fs = SEC_FONT[size];
  const G = 8;
  const innerW = Math.max(0, w - 18);
  const innerH = Math.max(0, h - 10);
  const nameW = Math.ceil(i.nameLen * fr * 0.62);
  // The width given to the name has a margin over the estimate: it is cut only when it really is wider.
  const nameWide = Math.ceil(nameW * 1.3);
  const pillW = Math.ceil(i.pillLen * fs * 0.58 + 18);
  const freshW = i.freshLen > 0 ? Math.ceil(i.freshLen * fs * 0.58 + 16) : 12;
  const phraseMin = Math.ceil(Math.min(i.causeLen, 10) * fs * 0.58);
  const lineH = fs * 1.25;
  const pillH = lineH + 2;
  const lines = (room: number): 1 | 2 => (room >= lineH * 2 + 1 ? 2 : 1);
  const none = { w: 0, h: 0, width: 1 };
  const area = (b: MiniBox) => b.w * b.h;
  // One line: the miniature is as high as the row and at most 40 % of its width; the level over the phrase, the freshness on the right.
  const m1 = i.hasMini ? mini(innerW * 0.4, innerH) : none;
  const rest1 = m1.w + Math.max(pillW, phraseMin) + freshW + G * (i.hasMini ? 3 : 2);
  const one: ClusterRowFit = {
    layout: 'one',
    nameAvail: Math.max(40, Math.min(nameWide, innerW - rest1)),
    miniW: m1.w,
    miniH: m1.h,
    miniWidth: m1.width,
    causeLines: lines(innerH - pillH),
  };
  const oneFits = innerW >= nameW + rest1;
  // Two or three rows: name, level and freshness above (the name takes what they leave).
  const topH = Math.ceil(Math.max(fr * 1.3, pillH));
  const nameAvail2 = Math.max(40, Math.min(nameWide, innerW - pillW - freshW - G * 2));
  const botH = innerH - topH - 4;
  const m2 = i.hasMini ? mini(innerW * 0.5, botH) : none;
  const two: ClusterRowFit = { layout: 'two', nameAvail: nameAvail2, miniW: m2.w, miniH: m2.h, miniWidth: m2.width, causeLines: lines(botH) };
  const twoFits = botH >= (i.hasMini ? 20 : lineH);
  // The miniature as wide as the row, the phrase under it, one or two lines as the height allows.
  const phraseLines = i.causeLen > 0 ? lines(botH - 40 - 4) : 1;
  const phraseH = i.causeLen > 0 ? phraseLines * lineH + 4 : 0;
  const m3 = i.hasMini ? mini(innerW, botH - phraseH) : none;
  const stack: ClusterRowFit = { layout: 'stack', nameAvail: nameAvail2, miniW: m3.w, miniH: m3.h, miniWidth: m3.width, causeLines: phraseLines };
  const stackFits = i.hasMini && botH - phraseH >= 20;
  if (!i.hasMini) return oneFits ? one : twoFits ? two : one;
  const cands: { f: ClusterRowFit; score: number }[] = [];
  if (oneFits) cands.push({ f: one, score: area(m1) * 1.25 });
  if (twoFits) cands.push({ f: two, score: area(m2) * 1.1 });
  if (stackFits) cands.push({ f: stack, score: area(m3) });
  if (!cands.length) return one;
  return cands.reduce((a, b) => (b.score > a.score ? b : a)).f;
}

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
