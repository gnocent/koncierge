// The gap to the usual (v25): what a figure says of itself against the median of the same hour over the last 7 days. The
// server gives the two figures (`value`, the usual; `now`, the mean of the last hour: UsualFigure) and the screen judges them,
// the same way everywhere (a list, a head, a node of the flow): a gap of 25 % or more, over a floor, in neutral words.
// Nothing here writes a sentence: the words are the component's (components/Deviation.svelte).
import type { GroupUsual, TopicUsual, UsualFigure } from './api';

/** The gap, in percent, from which a figure says it (rounded to the percent: 24.6 % is shown). Inside it, it is noise. */
export const THRESHOLD = 25;
/** The floor, in msg/s (a lag: in messages): a gap between two figures that are both under it is not read. */
export const FLOOR = 1;
/** The days of history it takes to have a usual. */
export const DAYS_NEEDED = 7;
/** The days of the 7 that must have measures in the hour (the server's rule). */
export const DAYS_MIN = 5;

/**
 * What a figure has to say of itself:
 * - `pct`: the change against the usual, rounded to the percent, at least ±25 %, and one of the two figures reaches the floor;
 * - `zero`: the usual is nothing and the figure reaches the floor, so there is no percentage;
 * - `unknown`: there is no usual; `reason` says why, as the server does: the series is too young (`ageDays` is its age) or too few of the 7
 *   days have measures in the hour (`days` is how many do);
 * - `quiet`: a usual is known and there is nothing to say (inside the threshold, under the floor, or no last hour to compare).
 */
export type Deviation = { state: 'pct'; pct: number; value: number; now: number } | { state: 'zero'; now: number } | { state: 'unknown'; days: number; reason?: 'short_history' | 'few_days'; ageDays?: number } | { state: 'quiet' };

/** The gap of a figure to its usual; nothing when the server gave no figure (not read yet, no series). */
export function deviation(f: UsualFigure | undefined): Deviation | undefined {
  if (!f) return undefined;
  if (f.value === undefined) return { state: 'unknown', days: f.days, reason: f.reason, ageDays: f.age_days };
  const { value, now } = f;
  if (now === undefined || (now < FLOOR && value < FLOOR)) return { state: 'quiet' };
  if (value === 0) return { state: 'zero', now };
  const d = ((now - value) / value) * 100;
  const pct = Math.sign(d) * Math.round(Math.abs(d));
  return Math.abs(pct) >= THRESHOLD ? { state: 'pct', pct, value, now } : { state: 'quiet' };
}

/** The sign written before a percentage: « + », the true minus sign, nothing for zero. */
export const pctSign = (pct: number): string => (pct > 0 ? '+' : pct < 0 ? '−' : '');

/** The figure a node of the flow compares: what a topic node produces, what a group node reads; nothing for a node that stands for several. */
export function nodeFigure(usual: Record<string, TopicUsual | GroupUsual> | undefined, id: string, side: 'topic' | 'group'): UsualFigure | undefined {
  if (!id.startsWith(side === 'topic' ? 't:' : 'g:')) return undefined;
  const u = usual?.[id];
  return side === 'topic' ? (u as TopicUsual | undefined)?.rate : (u as GroupUsual | undefined)?.read;
}
