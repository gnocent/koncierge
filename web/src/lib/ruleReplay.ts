// What a rule would have done over the history kept (the `replay` of GET .../rules): the words and
// the drawing of the section Rules of the screen Alerts, and the reminder in the key of the curves.
// Nothing here but types and pure functions, so that the tests of Playwright can read it as it is.
import type { ClusterEventRule, ClusterRule, RuleReplay, RuleTop } from './api';

const DAY = 86_400_000;

/** The days that the section draws, and what the column says. */
export const FRIEZE_DAYS = 15;

/** Past this many times over the window, a rule is said to be very sensitive. */
export const SENSITIVE_OVER = 100;

/** The history that a replay read, in whole days (at least 1); undefined when it says none. */
export function windowDays(rep: RuleReplay | undefined): number | undefined {
  if (!rep?.from || !rep.to || rep.to <= rep.from) return undefined;
  return Math.max(1, Math.round((rep.to - rep.from) / DAY));
}

/** A rule on events (kind `event`) or a threshold. */
export const isEventRule = (r: ClusterRule | ClusterEventRule): r is ClusterEventRule => r.kind === 'event';

/** What a curve says of the replay of a rule: how many times, over how many days; undefined while it is not known. */
export function replayOf(rep: RuleReplay | undefined): { count: number; days: number } | undefined {
  if (rep?.state !== 'ok') return undefined;
  const days = windowDays(rep);
  return days === undefined ? undefined : { count: rep.count ?? 0, days };
}

/** One day of the drawing: how much it holds, 0 to 100 (the busiest day is 100), and whether the history does not cover it. */
export interface DayBar {
  /** The first instant of the day, ms. */
  at: number;
  /** Time rung over the day (ms), or the notifications of the day for a rule on events. */
  amount: number;
  /** 0 when nothing; otherwise 8 to 100, relative to the busiest day. */
  h: number;
  /** Nothing is known of this day: before the history, or before the oldest episode listed when the list is cut. */
  none: boolean;
}

/**
 * The last `days` days of a replay, one bar each, the window ending at `to`. A threshold counts the
 * time it rung in the day; a rule on events counts its notifications. The route lists the latest 50
 * episodes: past that, the days before the oldest one listed are unknown, not empty.
 */
export function dayBars(rep: RuleReplay, events: boolean, days = FRIEZE_DAYS): DayBar[] {
  const to = rep.to ?? 0;
  const from = rep.from ?? to;
  const eps = rep.episodes ?? [];
  const cut = (rep.count ?? 0) > eps.length;
  const oldest = eps.length ? Math.min(...eps.map((e) => e.start)) : to;
  const bars: DayBar[] = [];
  for (let k = 0; k < days; k++) {
    const at = to - (days - k) * DAY;
    const end = at + DAY;
    let amount = 0;
    for (const e of eps) {
      if (events) {
        if (e.start >= at && e.start < end) amount++;
      } else {
        const over = Math.min(e.end ?? to, end) - Math.max(e.start, at);
        if (over > 0) amount += over;
      }
    }
    bars.push({ at, amount, h: 0, none: end <= from || (cut && end <= oldest) });
  }
  const top = Math.max(0, ...bars.map((b) => b.amount));
  for (const b of bars) b.h = b.amount > 0 ? Math.max(8, Math.round((100 * b.amount) / top)) : 0;
  return bars;
}

/** The curve of the most touched object of a replay, ready to draw: the line, the stretches in the problem, the threshold, the ends of the scale. */
export interface TopChart {
  /** The path of the line, in the units of a drawing `width` by `height`. */
  line: string;
  /** The stretches in the problem: where each begins and how wide it is. */
  zones: { x: number; w: number }[];
  /** Where the threshold is, when it is in the scale. */
  y?: number;
  /** The ends of the scale, in the unit of the points. */
  lo: number;
  hi: number;
  /** The first and the last date (ms) of the points. */
  from: number;
  to: number;
}

/** Draws `top` (points of 5 minutes, at most 4,320) into `width` by `height`, with the threshold of the rule when there is one. */
export function topChart(top: RuleTop, threshold: number | undefined, width: number, height: number): TopChart | null {
  const pts = top.points;
  if (pts.length < 2) return null;
  const from = pts[0][0];
  const to = pts[pts.length - 1][0];
  const values = pts.map((p) => p[1]);
  let lo = Math.min(...values, ...(threshold === undefined ? [] : [threshold]));
  let hi = Math.max(...values, ...(threshold === undefined ? [] : [threshold]));
  // The foot of the scale is zero when everything is above it; a flat curve still has a height.
  if (lo > 0) lo = 0;
  if (hi <= lo) hi = lo + 1;
  const x = (t: number) => ((t - from) / (to - from)) * width;
  const y = (v: number) => height - ((v - lo) / (hi - lo)) * (height - 4) - 2;
  const line = pts.map((p, i) => `${i ? 'L' : 'M'}${x(p[0]).toFixed(1)} ${y(p[1]).toFixed(1)}`).join(' ');
  const zones = top.episodes.map((e) => ({ x: Math.max(0, x(e.start)), w: Math.max(1.5, x(Math.min(e.end, to)) - Math.max(0, x(e.start))) }));
  return { line, zones, y: threshold === undefined ? undefined : y(threshold), lo, hi, from, to };
}
