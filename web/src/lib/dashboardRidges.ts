// The drawing of a block of the form ridges (one crest per day, the local hour across; each crest covers a part of the rows above,
// today in front at the bottom), from the answer of the calendar and the size of the body of the block. Pure: no DOM, no clock, no
// zone of the machine. The days are drawn in order: the component paints them as listed, so that the later one stays in front.
import type { DashboardCalendar } from './api/dashboard';
import { weekdayOf } from './dashboardCalendar.ts';

const LABEL_W = 76; // the days column (« aujourd’hui » at 12 px)
const FIG_W = 56; // the column of the maximum of each day
const HEAD = 16; // the head of that column; no crest goes above it
const FOOT = 18; // the hours row
const GAP = 8; // between the plot and the two columns
const OVERLAP = 3; // the highest crest covers this many rows above, no more: further up the days could no longer be told apart
const DAY_MIN_PITCH = 14; // two day labels need this much height between them
const HOUR_MIN_PITCH = 28; // two hour labels need this much width between them
const HOUR_SETS = [[0, 6, 12, 18, 23], [0, 12, 23], [0, 23]];
const LONE = 1.5; // half the width of the stroke of a measure with no neighbour

export type RidgesSize = { w: number; h: number };

export type RidgesOptions = {
  /** The text of a day label, from its date ("2026-10-25") and its weekday (0 = Sunday). Default: the day of the month. */
  dayLabel?: (date: string, weekday: number) => string;
  /** The width of the days column and of the maximums column, when the caller has measured its texts. */
  labelW?: number;
  figureW?: number;
};

export type RidgePoint = { hour: number; value: number; x: number; y: number };

/** A run of consecutive measured hours. A run of one point is drawn as a short flat stroke, so that it stays visible. */
export type RidgePiece = {
  points: RidgePoint[];
  /** The path of the smoothed stroke. */
  line: string;
  /** The same, closed on the base line of the day. */
  area: string;
};

export type RidgeDay = {
  date: string;
  /** 0 = Sunday. */
  weekday: number;
  weekend: boolean;
  /** The last day. */
  today: boolean;
  label: string;
  /** Whether the label is written (one row in a few when the rows are tight; today always). */
  show: boolean;
  /** The base line. */
  y: number;
  /** The greatest measure of the day; null without one. */
  max: number | null;
  /** The measured hours. */
  points: RidgePoint[];
  /** The crest, cut where a measure is missing (the hour skipped by a clock change is one). */
  pieces: RidgePiece[];
};

export type RidgesLayout = {
  days: RidgeDay[];
  /** The hours written under the plot, and their x. */
  hours: { hour: number; x: number }[];
  /** The greatest measure of all the days: the scale of every crest, from zero. */
  max: number;
  /** The height of a crest at that maximum. */
  amp: number;
  /** From the top of the highest possible crest to the base line of today. */
  plot: { x: number; y: number; w: number; h: number };
  /** Where the day labels end (right aligned). */
  labelX: number;
  /** Where the maximum of each day starts. */
  figureX: number;
  /** No row, or no measure at all: the empty phrase. */
  empty: boolean;
};

export type RidgeHit = RidgePoint & {
  /** The index of the day in `days`. */
  day: number;
};

const f = (n: number) => n.toFixed(1);

// Each segment leaves and reaches its two points flat: the curve stays between their values, with no invented dip or bump.
function smooth(p: { x: number; y: number }[]): string {
  let s = `M${f(p[0].x)},${f(p[0].y)}`;
  for (let i = 1; i < p.length; i++) {
    const a = p[i - 1];
    const b = p[i];
    const m = f((a.x + b.x) / 2);
    s += ` C${m},${f(a.y)} ${m},${f(b.y)} ${f(b.x)},${f(b.y)}`;
  }
  return s;
}

function pieceOf(points: RidgePoint[], base: number): RidgePiece {
  const [first] = points;
  const drawn = points.length > 1 ? points : [{ x: first.x - LONE, y: first.y }, { x: first.x + LONE, y: first.y }];
  const line = smooth(drawn);
  return { points, line, area: `${line} L${f(drawn[drawn.length - 1].x)},${f(base)} L${f(drawn[0].x)},${f(base)} Z` };
}

export function layoutRidges(data: DashboardCalendar | undefined, size: RidgesSize, opts: RidgesOptions = {}): RidgesLayout {
  const rows = data?.days.length ?? 0;
  let max = 0;
  let measured = 0;
  for (const r of data?.hours ?? []) {
    for (const v of r) {
      if (v === null || v === undefined) continue;
      measured++;
      max = Math.max(max, v);
    }
  }
  if (!data || rows === 0 || measured === 0) {
    return { days: [], hours: [], max: 0, amp: 0, plot: { x: 0, y: 0, w: 0, h: 0 }, labelX: 0, figureX: 0, empty: true };
  }
  const gx = opts.labelW ?? LABEL_W;
  const gw = Math.max(24, size.w - gx - (opts.figureW ?? FIG_W));
  const gh = Math.max(rows, size.h - HEAD - FOOT);
  // The first base line leaves above it the room of the highest crest, no more: a week that starts on a quiet day has no void at its head.
  // The last base line is the bottom of the plot.
  const above = Math.max(1, ...data.days.map((_, i) => (max > 0 ? (OVERLAP * Math.max(0, ...(data.hours[i] ?? []).map((v) => v ?? 0))) / max : 0) - i));
  const pitch = gh / (rows - 1 + above);
  const amp = OVERLAP * pitch;
  const xOf = (hour: number) => gx + (hour / 23) * gw;
  const label = opts.dayLabel ?? ((date: string) => String(Number(date.slice(8, 10))));
  const step = Math.ceil(DAY_MIN_PITCH / pitch);
  const days = data.days.map((date, i): RidgeDay => {
    const weekday = weekdayOf(date);
    const y = HEAD + (above + i) * pitch;
    const points: RidgePoint[] = [];
    const runs: RidgePoint[][] = [];
    let open = false;
    (data.hours[i] ?? []).forEach((value, hour) => {
      if (value === null || value === undefined) {
        open = false;
        return;
      }
      // A negative measure stays on the base line; with every measure at zero the crests are flat.
      const point = { hour, value, x: xOf(hour), y: max > 0 ? y - (Math.max(0, value) / max) * amp : y };
      points.push(point);
      if (open) runs[runs.length - 1].push(point);
      else runs.push([point]);
      open = true;
    });
    return {
      date,
      weekday,
      weekend: weekday === 0 || weekday === 6,
      today: i === rows - 1,
      label: label(date, weekday),
      show: (rows - 1 - i) % step === 0,
      y,
      max: points.length ? Math.max(...points.map((p) => p.value)) : null,
      points,
      pieces: runs.map((r) => pieceOf(r, y)),
    };
  });
  const set = HOUR_SETS.find((s) => s.every((h, i) => i === 0 || ((h - s[i - 1]) / 23) * gw >= HOUR_MIN_PITCH)) ?? HOUR_SETS[HOUR_SETS.length - 1];
  return {
    days,
    hours: set.map((hour) => ({ hour, x: xOf(hour) })),
    max,
    amp,
    plot: { x: gx, y: HEAD, w: gw, h: gh },
    labelX: gx - GAP,
    figureX: gx + gw + GAP,
    empty: false,
  };
}

// The height of the crest of a day at x, null where it has none. Read on the straight line between two points: near enough to the
// smoothed curve for a pointer.
function crestAt(day: RidgeDay, x: number): number | null {
  for (const { points } of day.pieces) {
    if (points.length === 1) {
      if (Math.abs(x - points[0].x) <= LONE) return points[0].y;
      continue;
    }
    for (let i = 1; i < points.length; i++) {
      const a = points[i - 1];
      const b = points[i];
      if (x >= a.x && x <= b.x) return a.y + ((x - a.x) / (b.x - a.x)) * (b.y - a.y);
    }
  }
  return null;
}

/**
 * The measure the pointer is on: the nearest hour, of the front-most day whose crest holds the point, else of the day whose
 * measure at that hour is nearest in height. Null outside the plot, or where no day has a measure at that hour.
 */
export function hitRidges(layout: RidgesLayout, x: number, y: number): RidgeHit | null {
  const { plot, days } = layout;
  if (layout.empty) return null;
  const half = plot.w / 46; // half an hour: the first and the last hours are reached from both sides
  if (x < plot.x - half || x > plot.x + plot.w + half || y < plot.y || y > plot.y + plot.h) return null;
  const hour = Math.min(23, Math.max(0, Math.round(((x - plot.x) / plot.w) * 23)));
  const at = (day: number): RidgeHit | null => {
    const p = days[day].points.find((q) => q.hour === hour);
    return p ? { day, ...p } : null;
  };
  for (let i = days.length - 1; i >= 0; i--) {
    const top = crestAt(days[i], Math.min(plot.x + plot.w, Math.max(plot.x, x)));
    if (top !== null && y >= top && y <= days[i].y) {
      const hit = at(i);
      if (hit) return hit;
    }
  }
  let best: RidgeHit | null = null;
  for (let i = 0; i < days.length; i++) {
    const hit = at(i);
    if (hit && (!best || Math.abs(hit.y - y) <= Math.abs(best.y - y))) best = hit;
  }
  return best;
}
