// The lag of a group in words and on a scale: how serious it is, from the
// diagnostics, and round bounds for the bars, in messages or in time, so that
// a full bar says how much it is and not only that it is the worst.
import type { GroupTopic, ManualJudgement } from './api';
import { behindWords } from './flow';
import { duration } from './format';
import { t } from './i18n';

/** The thresholds of the estimated delay in the diagnostics (diag/flow.go), in seconds. */
export const DELAY_WARN = 60;
export const DELAY_BAD = 300;

/** What is wrong first: bad, then to watch, then fine, then not judged. */
export const rank = (h?: string): number => (h === 'bad' ? 0 : h === 'warn' ? 1 : h === 'ok' ? 2 : 3);

/**
 * Whether a group is stopped, the way the server judges it: a group that assigns its partitions itself by its
 * commits (`active`), the others by their members. A manual group not judged (a view at a date, or too few advances
 * of its position to say) is not stopped: nothing says it is, and neither does one whose members were not read (absent).
 */
export function isStopped(g: { members?: number } & ManualJudgement): boolean {
  return g.coordination === 'manual' ? g.active === 'inactive' : g.members === 0;
}

/**
 * What a group does, to say it in a list: running, stopped, unknown (a manual group with too few advances), or not judged (a manual
 * group in a view at a date, or live before the first reading, or members that were not read). The server counts the last two together, as "unknown".
 */
export function activityOf(g: { members?: number } & ManualJudgement): 'active' | 'stopped' | 'unknown' | 'notJudged' {
  if (g.coordination !== 'manual') return g.members === undefined ? 'notJudged' : g.members > 0 ? 'active' : 'stopped';
  return g.active === 'active' ? 'active' : g.active === 'inactive' ? 'stopped' : g.active === 'unknown' ? 'unknown' : 'notJudged';
}

/** How serious the reading of a topic is, in the words of the diagnostics. */
export function gravity(r: GroupTopic | undefined, stopped: boolean): string {
  if (!r) return t('gravity.none');
  if (r.lost) return t('gravity.lost');
  if ((r.health === 'bad' || r.health === 'warn') && stopped && r.lag > 0) return t('gravity.stopped');
  if (r.growing && r.lag > 0) return t('gravity.growing');
  if (r.health === 'bad' && r.delay === undefined) return t('gravity.idle');
  if (r.health === 'bad') return t('gravity.far');
  if (r.health === 'warn') return t('gravity.watch');
  return t('gravity.ok');
}

/** A round bound at or above v: 1, 2 or 5 times a power of ten. */
export function roundUp(v: number): number {
  if (v <= 1) return 1;
  const p = 10 ** Math.floor(Math.log10(v));
  return ([1, 2, 5, 10].find((m) => m * p >= v) ?? 10) * p;
}

// Round delays, in seconds: a minute up to a week.
const SPANS = [60, 120, 300, 600, 900, 1800, 3600, 7200, 3 * 3600, 6 * 3600, 12 * 3600, 86_400, 2 * 86_400, 7 * 86_400];

/** The bound of a scale of delays, in seconds: five minutes at least, so that both thresholds show. */
export const roundDelay = (s: number): number => SPANS.find((v) => v >= Math.max(s, DELAY_BAD)) ?? roundUp(s);

/** Where a delay stands, in seconds: the bounds when known, the estimate otherwise; null when nothing is known. */
export function delayRange(r: GroupTopic | undefined): { lo: number; hi: number; open: boolean; bounded: boolean } | null {
  if (r?.behind) return { lo: r.behind.lo / 1000, hi: (r.behind.open ? r.behind.lo : (r.behind.hi ?? r.behind.lo)) / 1000, open: !!r.behind.open, bounded: true };
  if (r?.delay !== undefined) return { lo: r.delay, hi: r.delay, open: false, bounded: false };
  return null;
}

/** The estimated delay of a topic in words (the lag over the rate it is read at, what the state of health rests on: no catch-up); a dash when nothing is consumed. */
export function estimateText(r: GroupTopic | undefined): string {
  if (r?.delay === undefined) return '—';
  return r.delay === 0 ? t('flow.upToDate') : duration(Math.max(1, r.delay) * 1000);
}

/** The delay of a topic in words: the age of the oldest unread, bounded, when known, else the estimated delay. */
export function delayText(r: GroupTopic | undefined): string {
  return r?.behind ? behindWords(r.behind) : estimateText(r);
}
