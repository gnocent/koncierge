// The comparison of a curve with itself: the same series read an hour, a day or a week earlier and drawn
// on the window of the curve, in dashes. It is the curve's own choice (`cmp` in the address, like `win`) and not
// the vocabulary of the rules: a rule compares with an hour or a day earlier (ClusterRule['vs']), never a
// week, so the week is kept here. Times are in seconds, as the points of a curve are, but the limits of
// availability are in milliseconds, as the windows are.
import type { CurveKind, CurvePoint } from './api';
import { shiftOf } from './ruleLines';

export type Compare = '1h' | '1d' | '1w';

export const COMPARES: Compare[] = ['1h', '1d', '1w'];

/** What the address says, or nothing when it is not one of the three. */
export const asCompare = (s: string | null | undefined): Compare | undefined => COMPARES.find((c) => c === s);

/** How far the comparison is, in seconds. */
export const compareShift = (c: Compare): number => (c === '1w' ? 7 * 86400 : shiftOf(c));

const HOUR = 3_600_000;
// What the server keeps at the step of the 5 minutes (retention.aggregates, 360 h by default) and at the step of
// the finest series (retention.coarse, 72 h by default): the page does not read them, it assumes the defaults.
const AGGREGATES_MS = 360 * HOUR;
const COARSE_MS = 72 * HOUR;
// The series that are kept at their step for 72 h only: the end of a partition (a point a minute) and the commits of a
// group (30 s). Beyond, the server answers with another step, which is no comparison point by point.
const SHORT: CurveKind[] = ['end', 'group_commits'];

/** Why a comparison cannot be drawn: it covers itself, the series is not kept at this step, it is out of the history kept, or the cluster is too young for it. */
export type Off = 'overlap' | 'kept' | 'history' | 'young';

/**
 * Whether the series of a curve can be read at this shift, over its window (ms) ending at `to` (ms), `now` being
 * the date of the reading. `historyFrom` is the date (ms) of the first capture the cluster keeps (`history_from`
 * of its summary): a window moved back that starts before it is out of the history, and everything is when
 * it is 0, a cluster with no capture. Left out (the summary is not there yet), the cluster is taken as old enough.
 */
export function unavailable(c: Compare, kind: CurveKind, window: number, to: number, now: number, historyFrom?: number): Off | undefined {
  // A shift that is a small part of the window gives nearly the same curve: nothing to read.
  if (c !== '1w' && window >= 7 * 24 * HOUR) return 'overlap';
  const from = to - window - compareShift(c) * 1000;
  if (SHORT.includes(kind) && from < now - COARSE_MS) return 'kept';
  if (from < now - AGGREGATES_MS) return 'history';
  if (historyFrom !== undefined && from < historyFrom) return 'young';
  return undefined;
}

/** The comparison on the dates of the window. */
export interface Shifted {
  /** The series moved forward by the shift, one run per stretch without a hole: a hole is never joined by a line. */
  runs: CurvePoint[][];
  /** The holes: from the first slice that was not read to the last. */
  holes: [number, number][];
  /** The slice of the series, in seconds. */
  slice: number;
}

/** The series read on the window moved back by `c`, put on the dates of the window and cut at its holes. */
export function shifted(points: CurvePoint[], c: Compare): Shifted {
  const shift = compareShift(c);
  const dated = points.map((p) => ({ t: p.t + shift, v: p.v }));
  const gaps = dated.slice(1).map((p, i) => p.t - dated[i].t);
  const slice = gaps.length ? Math.min(...gaps) : 300;
  const out: Shifted = { runs: [], holes: [], slice };
  let run: CurvePoint[] = [];
  dated.forEach((p, i) => {
    const before = dated[i - 1];
    if (before && p.t - before.t > slice * 1.5) {
      out.runs.push(run);
      run = [];
      out.holes.push([before.t + slice, p.t - slice]);
    }
    run.push(p);
  });
  if (run.length) out.runs.push(run);
  return out;
}

/** The point of the comparison nearest to a time, within half a slice: what the series said then. */
export function at(s: Shifted, t: number): CurvePoint | undefined {
  let best: CurvePoint | undefined;
  for (const p of s.runs.flat()) if (Math.abs(p.t - t) <= s.slice / 2 && (!best || Math.abs(p.t - t) < Math.abs(best.t - t))) best = p;
  return best;
}
