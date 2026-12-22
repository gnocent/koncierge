// The lag of a group in time (v28): the one conversion of the frame, called by every screen that writes a lag in seconds so
// that none of them computes its own. Pure, and it imports types only, so that a spec can test it outside the browser
// (as usual.spec.ts does for usual.ts).
import type { GroupUsual } from './api';

/** What a lag is divided by: a rate in msg/s, and where it comes from (the usual of the group, or the mean of the period). */
export interface ReadRef {
  rate: number;
  source: 'usual' | 'mean';
}

/** The lag in seconds: the messages behind over the messages read per second. Null when there is no rate to divide by
 * (zero, negative, or not a number): the screen writes « — » and says why. */
export function lagSeconds(lag: number, rate: number | null | undefined): number | null {
  if (rate === null || rate === undefined || !(rate > 0) || !Number.isFinite(lag)) return null;
  return lag / rate;
}

/** The rate a lag is converted at: the usual read rate of the group (median of the same hour over 7 days, served live only)
 * when it is known, otherwise `period`, the mean read rate of the period shown. `share` (0 to 1, 1 by default) is the part of
 * the group's usual that goes to the topic shown, in proportion to what the group reads of it. Null when neither gives a rate.
 *
 * `period` has one source: the mean read rate of the object over the period of the strip, that is the mean of the non-null cells of the
 * read-rate series that `grid` (or the curve) returns over that period. Never the instantaneous rate. */
export function readRef(a: { usual?: Pick<GroupUsual, 'read'>; share?: number; period?: number | null }): ReadRef | null {
  const usual = a.usual?.read?.value;
  if (usual !== undefined && usual > 0) {
    const rate = usual * (a.share ?? 1);
    if (rate > 0) return { rate, source: 'usual' };
  }
  if (a.period !== undefined && a.period !== null && a.period > 0) return { rate: a.period, source: 'mean' };
  return null;
}

/** The retention taken when a topic's is not known: Kafka's default, 7 days. */
export const DEFAULT_RETENTION_MS = 7 * 24 * 3600 * 1000;

/** What a lag is told in: a time, or, when that time exceeds the retention (the messages would be purged before), its messages.
 * `retentionMs` is the retention of the topic read closest to loss (`retention_left`); unknown (or not positive), 7 days. */
export function lagShown(lag: number, seconds: number, retentionMs?: number | null): { kind: 'time'; seconds: number } | { kind: 'messages'; lag: number } {
  const limit = retentionMs !== undefined && retentionMs !== null && retentionMs > 0 ? retentionMs : DEFAULT_RETENTION_MS;
  return seconds * 1000 > limit ? { kind: 'messages', lag } : { kind: 'time', seconds };
}
