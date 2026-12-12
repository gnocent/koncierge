// v34 C1.18: the figures of the band of the Streams screen, from the list the page already reads (no clock, no store, no format).
// A figure that cannot be told is `null` with its reason, never a zero.
import type { StreamItem, StreamList } from './api';
import { instanceCount } from './streams';

/** An application that lost instances and still runs: the one the state of the screen calls « en reprise ». */
export const isRecovering = (a: StreamItem): boolean => a.state !== 'Empty' && a.state !== 'Dead' && a.instances?.before.state === 'dropped';

export interface StreamsFigures {
  apps: number;
  /** Machines of the last pass, added up; `approx` when some application's machines are unknown; `null` when none is known. */
  instances: { n: number; approx: boolean } | null;
  /** Lag added up over the applications whose lag is known; `approx` when some is not; `null` when none is. */
  lag: { n: number; approx: boolean } | null;
  recovering: number;
  anomalies: number;
  /** Orphan internal topics when the list judged them; otherwise why it did not. */
  orphans: { n: number } | { why: 'short_history' | 'partial' | 'no_describe' | 'no_pass' };
}

export function streamsFigures(list: Pick<StreamList, 'items' | 'orphans'>): StreamsFigures {
  const items = list.items ?? [];
  const counts = items.map((a) => instanceCount(a));
  const known = counts.filter((n): n is number => n !== null);
  const lagged = items.filter((a) => a.lag_known);
  const o = list.orphans;
  return {
    apps: items.length,
    instances: known.length ? { n: known.reduce((s, n) => s + n, 0), approx: known.length < items.length } : null,
    lag: lagged.length ? { n: lagged.reduce((s, a) => s + a.lag, 0), approx: lagged.length < items.length } : null,
    recovering: items.filter(isRecovering).length,
    anomalies: items.filter((a) => a.anomalies.length > 0).length,
    orphans: o && o.judged ? { n: o.items.length } : { why: o ? (o.reason ?? 'partial') : 'no_pass' },
  };
}
