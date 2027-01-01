// The drawing of a block of the form saturation ("full in how long"), from the disks the server lists (already sorted, the nearest full date first),
// the size of the body of the block and a clock given by the caller. Pure: no DOM, no clock of its own, no catalogue (the tone comes in as a function).
import type { DashboardObject, DashboardSaturation } from './api/dashboard';

const ROW_H = 44; // a row of a list, at least
const ROW_MAX = 64; // and at most: the rows spread over the height, up to this
const FOOTER_H = 24; // the foot: the count of the calm disks, "+ N"
const LABEL_W = 118; // the pictogram and the name, before the tank (brokers; machines and racks widen with the column)
const LABEL_MAX = 172;
const SIDE_W = 138; // the days and the date, after the tank
const SIDE_GAP = 12; // between the tank and its two neighbours
const COL_GAP = 24; // between the two columns of the maxi of machines and racks
const MIN_COL_W = 320; // two columns need this much each
const MAXI_LIST = 0.42; // the share of the width of the list, when the chart sits beside it
const AXIS_W = 44; // the labels of the scale 0 to 100 %, left of the chart
const LABEL_STEP = 13; // the names of the curves sit above the wall, alternating over this many heights, LABEL_STEP apart
const LABEL_LEVELS = 2;
const LABEL_ASCENT = 13; // the height of a name above its baseline, and the gap between the baseline and the wall
const CHART_FOOT = 22; // the labels of the days, under the chart
const TRACK_MIN = 40; // a tank narrower than this is not drawn
/** A maxi narrower than this is drawn as the default: its list (a tank at least TRACK_MIN wide) and its chart would not both fit. */
export const MAXI_MIN_W = Math.ceil((LABEL_W + SIDE_GAP + SIDE_W + TRACK_MIN) / MAXI_LIST);
const DAY_MS = 86_400_000;
/** The trajectory spans the 7 measured days then as many days of projection. */
const HALF_DAYS = 7;

export type SaturationObject = 'broker' | 'host' | 'rack';
/** `mini` (3×2): the first row and the count of the others; `default`: the rows that fit, then "+ N"; `maxi` (12×4): brokers = rows and trajectories, machines and racks = two columns. */
export type SaturationMode = 'mini' | 'default' | 'maxi';
/** `ok`: rows to draw; `off`: projection off; `empty`: followed disks, none fills; `none`: no disk followed. */
export type SaturationState = 'ok' | 'off' | 'empty' | 'none';
export type SaturationTone = 'severe' | 'warn' | null;

/** `fillTone` of lib/saturation.ts, passed in so that this file stays free of the catalogues. */
export type ToneFn = (daysLeft: number, limitDays: number) => SaturationTone;

export type SaturationSize = { w: number; h: number; cols: number; rows: number };

/** The mode of a block by its size in cells of the grid; with the measured width `w`, a maxi too narrow (a single column page, the wall) is a default. */
export function saturationMode(cols: number, rows: number, w?: number): SaturationMode {
  if (cols >= 12 && rows >= 4) return w === undefined || w >= MAXI_MIN_W ? 'maxi' : 'default';
  if (cols <= 3 && rows <= 2) return 'mini';
  return 'default';
}

/** The delay of a disk: under a day in hours (1 at least), else in days, to a tenth under 10 days and whole after. */
export function fullDelayParts(daysLeft: number): { unit: 'hours' | 'days'; amount: number } {
  if (!(daysLeft >= 1)) return { unit: 'hours', amount: Math.max(1, Math.round((Number.isFinite(daysLeft) ? Math.max(0, daysLeft) : 0) * 24)) };
  return { unit: 'days', amount: daysLeft < 10 ? Math.round(daysLeft * 10) / 10 : Math.round(daysLeft) };
}

/** A row of the list: what a disk says. */
export type SaturationRow = {
  key: string;
  /** The name the server gives the object (broker id, rack, machine): what the link to its page is made of. */
  name: string;
  /** The title: the broker, the rack, or the mount point of a machine. */
  title: string;
  /** Under the title: the machine of a mount point, or the broker that carries the disk of a rack (one of the two at most). */
  host?: string;
  broker?: string;
  /** The level of the disk, 0 to 1; null when the server does not give it (a stopped broker): no tank filled, no percentage. */
  share: number | null;
  /** The growth of the disk in a day (0 to 1 scale), from the measured points; null without two points a day apart or when it does not grow. */
  rate: number | null;
  /** Not enough history to project: no delay, no date. */
  insufficient: boolean;
  /** Days left before the wall, null without projection. */
  daysLeft: number | null;
  unit: 'hours' | 'days' | null;
  amount: number | null;
  /** The unix ms the disk is full, null without projection. */
  fullAt: number | null;
  tone: SaturationTone;
};

/** The measures of the tank of a row: the track runs from `trackX` over `trackW`, the level fills `fillW` of it; `tankH` and `fs` grow with the row. */
export type SaturationPlace = { x: number; y: number; w: number; h: number; trackX: number; trackW: number; fillW: number; sideX: number; tankH: number; fs: number };

/** The mini (3×2): one disk in big, a vertical tank on the left and the text at `textX`; `showDate` and `showRate` drop when the height lacks. */
export type SaturationMini = {
  tank: { x: number; y: number; w: number; h: number };
  fillH: number;
  textX: number;
  pctY: number;
  footY: number;
  y: { label: number; value: number; name: number; date: number; rate: number };
  showDate: boolean;
  showRate: boolean;
};

/** The common chart of the maxi of brokers: the scale, the days, and a curve per disk. */
export type SaturationChart = {
  box: { x: number; y: number; w: number; h: number };
  /** The levels 0, 25, 50, 75 and 100 % with their y. */
  ticks: { v: number; y: number }[];
  /** The days: 7 days ago, now (the middle), in 7 days. */
  days: { x: number; at: 'start' | 'middle' | 'end'; kind: 'past' | 'now' | 'future' }[];
  nowX: number;
  /** Per row (same index as `rows`): its curve, and where its name sits (above the wall, alternating two heights). */
  curves: { tr: SaturationTrajectory; labelX: number; labelY: number }[];
};

/** The trajectory of a disk in its box, in the scale 0 to 100 %: the measured days, the line of the trend, the wall. */
export type SaturationTrajectory = {
  box: { x: number; y: number; w: number; h: number };
  /** The SVG path of the measured points; a gap in the measures starts a new `M`. Empty without points. */
  measured: string;
  /** The line of the trend from now (the level) to the wall; absent without projection. */
  projection?: { x1: number; y1: number; x2: number; y2: number; /** the date is beyond the right edge: the line goes out by an arrow. */ exits: boolean };
  /** The y of the 100 % wall, the x of now. */
  wallY: number;
  nowX: number;
};

export type SaturationLayout = {
  mode: SaturationMode;
  state: SaturationState;
  /** The rows drawn, with their place (same index). */
  rows: SaturationRow[];
  places: SaturationPlace[];
  /** Brokers of the maxi: a trajectory per row (same index), else empty. */
  trajectories: SaturationTrajectory[];
  /** Brokers of the maxi: the one chart holding those trajectories. */
  chart: SaturationChart | null;
  /** The mini: the geometry of the single disk. */
  mini: SaturationMini | null;
  /** The listed disks that are not drawn ("+ N"; in the mini, the others than the first). */
  hidden: number;
  /** The calm disks (not listed) and the disks followed. */
  calm: number;
  followed: number;
  /** The foot (count of the calm disks, "+ N") has its line, at `footerY`. */
  footer: boolean;
  footerY: number;
  columns: 1 | 2;
};

const clamp01 = (v: number) => (Number.isFinite(v) ? Math.min(1, Math.max(0, v)) : 0);
const pos = (v: number) => (Number.isFinite(v) ? Math.max(0, v) : 0);

/** The growth in a day of the measured points (unix s, 0 to 1): first to last, when they are a day apart at least and the disk grows; else null. */
export function growthPerDay(points: { t: number; v: number }[] | undefined): number | null {
  const pts = (points ?? []).filter((p) => Number.isFinite(p.t) && Number.isFinite(p.v)).sort((a, c) => a.t - c.t);
  if (pts.length < 2) return null;
  const days = (pts[pts.length - 1].t - pts[0].t) / 86_400;
  const rate = (pts[pts.length - 1].v - pts[0].v) / days;
  return days >= 1 && rate > 0 ? rate : null;
}

/** The row of a disk. */
export function saturationRow(o: DashboardObject, i: number, object: SaturationObject, limitDays: number, tone: ToneFn): SaturationRow {
  const insufficient = o.status === 'insufficient_history' || o.days_left === undefined;
  const parts = insufficient ? null : fullDelayParts(o.days_left as number);
  const row: SaturationRow = {
    name: o.name,
    key: `${o.name}|${o.item ?? ''}|${o.of ?? ''}|${i}`,
    title: object === 'host' ? (o.item ?? o.name) : o.name,
    share: o.share === undefined || o.share === null || !Number.isFinite(o.share) ? null : clamp01(o.share),
    rate: growthPerDay(o.points),
    insufficient,
    daysLeft: insufficient ? null : (o.days_left as number),
    unit: parts?.unit ?? null,
    amount: parts?.amount ?? null,
    fullAt: insufficient || o.full_at === undefined ? null : o.full_at,
    tone: insufficient ? null : tone(o.days_left as number, limitDays),
  };
  if (object === 'host' && o.item) row.host = o.name;
  if (object === 'rack' && o.of) row.broker = o.of;
  return row;
}

function stateOf(s: DashboardSaturation | undefined, n: number): SaturationState {
  if (!s) return 'none';
  if (s.state === 'off') return 'off';
  if (s.followed <= 0) return 'none';
  return n === 0 ? 'empty' : 'ok';
}

/** The width of the pictogram and the name before the tank: a broker's is short, a machine's and a rack's grow with the column. */
export function labelWidth(object: SaturationObject, colW: number): number {
  if (object === 'broker') return LABEL_W;
  return Math.min(LABEL_MAX, Math.max(LABEL_W, Math.round(pos(colW) * 0.25)));
}

function place(x: number, y: number, w: number, h: number, share: number | null, labelW: number): SaturationPlace {
  const trackX = x + labelW;
  const trackW = pos(w - labelW - SIDE_W - SIDE_GAP);
  const drawn = trackW >= TRACK_MIN;
  const extra = Math.max(0, h - ROW_H);
  return {
    x,
    y,
    w: pos(w),
    h,
    trackX,
    trackW: drawn ? trackW : 0,
    fillW: drawn ? (share ?? 0) * trackW : 0,
    sideX: x + pos(w - SIDE_W),
    tankH: 26 + Math.min(10, Math.round(extra / 2)),
    fs: h >= 56 ? 13 : 12,
  };
}

/** The trajectory of a disk in `box`: the 7 days measured on the left half, the trend to the wall on the right half; `now` in ms, `points` in unix s. */
export function trajectory(
  points: { t: number; v: number }[] | undefined,
  share: number | null,
  fullAt: number | null,
  now: number,
  box: { x: number; y: number; w: number; h: number },
): SaturationTrajectory {
  const b = { x: box.x, y: box.y, w: pos(box.w), h: pos(box.h) };
  const t0 = now - HALF_DAYS * DAY_MS;
  const span = 2 * HALF_DAYS * DAY_MS;
  const xOf = (ms: number) => b.x + Math.min(1, Math.max(0, (ms - t0) / span)) * b.w;
  const yOf = (v: number) => b.y + (1 - clamp01(v)) * b.h;
  const pts = (points ?? []).filter((p) => p.t * 1000 >= t0 && p.t * 1000 <= now + DAY_MS / 24).sort((a, c) => a.t - c.t);
  // A gap in the measures is longer than three times the usual step.
  const steps = pts.slice(1).map((p, i) => p.t - pts[i].t).sort((a, c) => a - c);
  const gap = steps.length ? 3 * steps[Math.floor(steps.length / 2)] : Infinity;
  let measured = '';
  pts.forEach((p, i) => {
    const cmd = i === 0 || p.t - pts[i - 1].t > gap ? 'M' : 'L';
    measured += `${cmd}${xOf(p.t * 1000).toFixed(1)},${yOf(p.v).toFixed(1)}`;
  });
  const out: SaturationTrajectory = { box: b, measured, wallY: yOf(1), nowX: xOf(now) };
  // Without a share (a stopped broker) the line starts from the last measured level, if there is one.
  const level = share ?? (pts.length ? pts[pts.length - 1].v : null);
  if (fullAt !== null && level !== null) {
    const x1 = xOf(now);
    const y1 = yOf(level);
    const end = t0 + span;
    const end0 = Math.max(fullAt, now);
    if (end0 > end) {
      // Out by the right edge, at the level the line has reached there.
      const f = (end - now) / (end0 - now);
      out.projection = { x1, y1, x2: b.x + b.w, y2: yOf(level + (1 - level) * f), exits: true };
    } else {
      out.projection = { x1, y1, x2: xOf(end0), y2: yOf(1), exits: false };
    }
  }
  return out;
}

/** The common chart: scale, days, and the curve of each row with the place of its name (two heights, so that close names do not overlap). */
export function saturationChart(rows: SaturationRow[], objects: DashboardObject[], now: number, area: { x: number; w: number; h: number }): SaturationChart {
  // The top margin holds the levels of names in use, so that every name stays in the body.
  const levels = Math.max(1, Math.min(LABEL_LEVELS, rows.length));
  const top = 8 + (levels - 1) * LABEL_STEP + LABEL_ASCENT + 1;
  const box = { x: area.x + AXIS_W, y: top, w: pos(area.w - AXIS_W - 8), h: pos(area.h - top - CHART_FOOT) };
  const yOf = (v: number) => box.y + (1 - v) * box.h;
  const curves = rows.map((r, i) => {
    const tr = trajectory(objects[i]?.points, r.share, r.fullAt, now, box);
    const end = tr.projection ? { x: tr.projection.x2, y: tr.projection.y2 } : { x: tr.nowX, y: tr.wallY };
    return { tr, labelX: Math.min(box.x + box.w - 10, Math.max(box.x + 10, end.x)), labelY: tr.wallY - 8 - (i % levels) * LABEL_STEP };
  });
  return {
    box,
    ticks: [0, 0.25, 0.5, 0.75, 1].map((v) => ({ v, y: yOf(v) })),
    days: [
      { x: box.x, at: 'start', kind: 'past' },
      { x: box.x + box.w / 2, at: 'middle', kind: 'now' },
      { x: box.x + box.w, at: 'end', kind: 'future' },
    ],
    nowX: box.x + box.w / 2,
    curves,
  };
}

/** The mini: the nearest disk in big on a vertical tank, the others counted at the foot. */
function miniOf(w: number, h: number, share: number | null): SaturationMini {
  const tankH = pos(h - 40);
  const tank = { x: 4, y: 8, w: 46, h: tankH };
  const inner = pos(tankH - 4);
  const textX = 64;
  const footY = h - 12;
  const y = { label: 30, value: 62, name: 84, date: 102, rate: 120 };
  return {
    tank,
    fillH: tankH >= 30 ? (share ?? 0) * inner : 0,
    textX,
    pctY: h - 12,
    footY,
    y,
    showDate: y.date <= footY - 16,
    showRate: y.rate <= footY - 16,
  };
}

/**
 * The layout of the block: the rows that fit the size, with their place, and the state.
 * `limitDays` is the alert threshold; rows keep the order of the server.
 */
export function layoutSaturation(input: {
  objects: DashboardObject[];
  saturation?: DashboardSaturation;
  object: SaturationObject;
  size: SaturationSize;
  now: number;
  tone: ToneFn;
}): SaturationLayout {
  const { objects, saturation, object, size, now, tone } = input;
  const w = pos(size.w);
  const h = pos(size.h);
  const mode = saturationMode(size.cols, size.rows, w);
  const state = stateOf(saturation, objects.length);
  const calm = pos(saturation?.calm ?? 0);
  const followed = pos(saturation?.followed ?? 0);
  const base = { mode, state, calm, followed };
  const none = { rows: [], places: [], trajectories: [], chart: null, mini: null, hidden: 0, footer: false, footerY: 0, columns: 1 as const };
  if (state !== 'ok') return { ...base, ...none };

  const limit = saturation?.days ?? 0;
  const all = objects.map((o, i) => saturationRow(o, i, object, limit, tone));

  if (mode === 'mini') {
    const rows = all.slice(0, 1);
    const hidden = all.length - rows.length;
    const mini = miniOf(w, h, rows[0].share);
    const places = [place(0, 0, w, h, rows[0].share, labelWidth(object, w))];
    // The foot of the mini says the rows left out only: the calm ones are not counted there.
    return { ...base, ...none, rows, places, mini, hidden, footer: hidden > 0, footerY: mini.footY - 12, columns: 1 };
  }

  // How many rows are drawn: all when they fit and nothing needs the foot, else those that fit above it.
  const shownIn = (cols: number) => {
    const perCol = (room: number) => Math.floor(room / ROW_H);
    if (all.length <= perCol(h) * cols && calm === 0) return { shown: all.length, footer: false };
    const footer = h >= FOOTER_H + ROW_H;
    return { shown: Math.min(all.length, perCol(pos(h - (footer ? FOOTER_H : 0))) * cols), footer };
  };
  // The chart of curves sits beside the list of brokers only when a disk of that list has something to draw: else the list takes the width, in two columns.
  const curves = mode === 'maxi' && object === 'broker' && objects.slice(0, shownIn(1).shown).some((o) => (o.points?.length ?? 0) > 0 || o.full_at !== undefined);
  const twoCols = mode === 'maxi' && !curves && w >= 2 * MIN_COL_W + COL_GAP;
  const listW = curves ? w * MAXI_LIST : w;
  const colW = twoCols ? (w - COL_GAP) / 2 : listW;

  const cols = twoCols ? 2 : 1;
  const { shown, footer } = shownIn(cols);
  const rows = all.slice(0, shown);
  const perColRows = twoCols ? Math.ceil(rows.length / 2) : rows.length;
  // The rows spread over the height above the foot, each at most ROW_MAX high.
  const rowH = Math.min(ROW_MAX, Math.max(ROW_H, Math.floor(pos(h - (footer ? FOOTER_H : 0)) / Math.max(1, perColRows))));
  const labelW = labelWidth(object, colW);
  const places = rows.map((r, i) => {
    const col = twoCols ? Math.floor(i / Math.max(1, perColRows)) : 0;
    const k = twoCols ? i % Math.max(1, perColRows) : i;
    return place(col * (colW + COL_GAP), k * rowH, colW, rowH, r.share, labelW);
  });
  // The brokers of the maxi: one chart to the right of the list, a curve per row.
  const chart = curves ? saturationChart(rows, objects, now, { x: listW + COL_GAP, w: w - listW - COL_GAP, h }) : null;
  const trajectories = chart ? chart.curves.map((c) => c.tr) : [];
  return { ...base, rows, places, trajectories, chart, mini: null, hidden: all.length - rows.length, footer, footerY: h - FOOTER_H, columns: cols };
}

/** The calm objects the foot may count. For the descriptors and the memory the server counts the stable ones it also lists:
 * drawn or said far from the limit, they would be said twice. `drawn` is how many of the calm ones the server names are drawn as rows. */
export function unlistedCalm(saturation: DashboardSaturation | undefined, objects: DashboardObject[], drawn = 0): number {
  const twice = saturation?.limit === 'fd' || saturation?.limit === 'memory' ? objects.filter((o) => o.status === 'stable').length : 0;
  return Math.max(0, (saturation?.calm ?? 0) - twice - drawn);
}

/**
 * The calm objects are drawn as rows while there is room: `ranked`, then as many of `steady` (the calm ones the server names, the fullest first) as the
 * layout hides none of, the others counted at the foot. Returns those objects, or null when not one fits or the block is the smallest: the caller then
 * draws as ever (what stays far is said in a sentence, the calm ones counted at the foot). `layoutOf` lays out the objects it is given, with the calm ones that remain.
 */
export function foldSteady(ranked: DashboardObject[], steady: DashboardObject[], layoutOf: (objects: DashboardObject[]) => SaturationLayout): DashboardObject[] | null {
  for (let n = steady.length; n >= (ranked.length ? 0 : 1); n--) {
    const all = [...ranked, ...steady.slice(0, n)];
    const l = layoutOf(all);
    if (l.state !== 'ok' || l.mode === 'mini') return null;
    if (l.hidden === 0) return all;
  }
  return null;
}
