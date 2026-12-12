// The two readings that a latency curve (the 99th percentile of a broker) can add: the band of each column (lowest to highest of its measures,
// `curve?spread=1`) and the mean of the requests of each interval of measure (the agent's `*_mean_ms`, a series of its own).
import type { CurvePoint, SpreadCol } from './api/flow';

const MEANS: Record<string, string> = {
  produce_p99_ms: 'produce_mean_ms',
  fetch_consumer_p99_ms: 'fetch_consumer_mean_ms',
  fetch_follower_p99_ms: 'fetch_follower_mean_ms',
};

/** The key of the mean series that goes with the 99th percentile of a broker (`4|produce_p99_ms`), or null for any other curve. */
export function meanKey(kind: string, key: string): string | null {
  if (kind !== 'broker_metric') return null;
  const [id, metric] = key.split('|');
  const m = MEANS[metric ?? ''];
  return m ? `${id}|${m}` : null;
}

/** The band needs at least three measures a column: from 6 hours the 96 columns hold them. */
export const SPREAD_MIN_WINDOW = 6 * 3600_000;

/** The columns cut in runs of neighbours: a column with no band breaks the drawing instead of being crossed by it. */
export function bandRuns(cols: SpreadCol[], step: number): SpreadCol[][] {
  const runs: SpreadCol[][] = [];
  for (const c of cols) {
    const run = runs[runs.length - 1];
    if (run && c.t - run[run.length - 1].t <= step * 1.5) run.push(c);
    else runs.push([c]);
  }
  return runs;
}

/** Why a band asked for shows nothing: the reading failed, or it came back with no column (a window of 6 h dated beyond the fine measures has none). Null while it is read or drawn. */
export function spreadNothing(on: boolean, status: string, read: boolean, drawn: number): 'failed' | 'empty' | null {
  if (!on) return null;
  if (!read) return status === 'failed' ? 'failed' : null;
  return drawn === 0 ? 'empty' : null;
}

/** The outline of a run of columns: the highest going, the lowest coming back. A lone column has no width of its own: it takes half a step on each side. */
export function bandOutline(run: SpreadCol[], half: number): { t: number; v: number }[] {
  const cols = run.length === 1 ? [{ ...run[0], t: run[0].t - half }, { ...run[0], t: run[0].t + half }] : run;
  return [...cols.map((c) => ({ t: c.t, v: c.hi })), ...[...cols].reverse().map((c) => ({ t: c.t, v: c.lo }))];
}

/** The line of the middle of a run, a lone column drawn over the same width as its outline. */
export function bandMid(run: SpreadCol[], half: number): { t: number; v: number }[] {
  return run.length === 1 ? [{ t: run[0].t - half, v: run[0].mid }, { t: run[0].t + half, v: run[0].mid }] : run.map((c) => ({ t: c.t, v: c.mid }));
}

/** The point of a series nearest to the time t, within a tolerance of `within` seconds. */
export function nearestPoint(points: CurvePoint[], t: number, within: number): CurvePoint | undefined {
  let best: CurvePoint | undefined;
  for (const p of points) if (!best || Math.abs(p.t - t) < Math.abs(best.t - t)) best = p;
  return best && Math.abs(best.t - t) <= within ? best : undefined;
}
