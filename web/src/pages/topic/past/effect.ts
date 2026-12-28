// What a lower retention did to the size of a topic, from the last point before the change to the lowest of the two hours after.
// Pure. Null when it cannot be told: not a decrease, nothing measured, under 2 %, or another change in between.
import type { CurvePoint } from '../../../lib/api/flow.ts';
import type { Change } from './facts.ts';

const AFTER_S = 2 * 3600;
const LEAST = 0.02;

export interface Effect {
  /** Bytes freed. */
  bytes: number;
  /** From the change to the lowest point, in seconds. */
  after: number;
}

/** -1 is no limit: more than any. */
const limit = (v: string) => (v === '-1' ? Infinity : v === '' ? NaN : Number(v));

export function effectOf(change: Change, size: CurvePoint[], changes: Change[]): Effect | null {
  if (change.kind !== 'config' || !change.setting.startsWith('retention.') || !(limit(change.to) < limit(change.from))) return null;
  const before = size.filter((p) => p.t <= change.since).at(-1);
  const after = size.filter((p) => p.t > change.at && p.t <= change.at + AFTER_S);
  if (!before || !after.length) return null;
  const low = after.reduce((a, p) => (p.v < a.v ? p : a));
  if (before.v - low.v < before.v * LEAST) return null;
  if (changes.some((c) => c !== change && c.at >= before.t && c.since <= low.t)) return null;
  return { bytes: before.v - low.v, after: low.t - change.at };
}
