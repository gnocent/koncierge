// The slope of a lag, as figures (no words: lagtrendText.ts says them, and this file can be played by a spec without the catalogues).
// The server says it in the catch-up (`trend`, `net_pct`, `net_rate`, `since`), read in the same formula as the time to empty.
// One sign everywhere: positive, the lag rises (« +28 % »); negative, it falls (« −30 % »).
import type { CatchUp, GroupRow, LagClass, LagContext, LagTrend, RetentionLeft } from './api';

/** The class of a group: to deal with, or draining; none for a healthy one. Mirrors `diag.LagClass`. */
export function lagClass(trend: LagTrend | undefined, health: string | undefined): LagClass | undefined {
  if (health !== 'warn' && health !== 'bad') return undefined;
  if (trend === 'rising' || trend === 'stable') return 'act';
  if (trend === 'falling') return 'easing';
  return undefined;
}

export const ARROWS: Record<LagTrend, string> = { rising: '↗', stable: '→', falling: '↘' };

export type TrendKind = 'rising' | 'stable' | 'falling' | 'up_to_date' | 'unmeasured';

/** The figures of the slope; which sentence says them depends on `case`. */
export interface TrendFigures {
  kind: TrendKind;
  arrow: string;
  case: 'rising' | 'stoppedRising' | 'stable' | 'stoppedQuiet' | 'falling' | 'fallingNothing' | 'upToDate' | 'unmeasured' | 'unmeasuredStopped';
  /** Net speed in % of the production (positive: the lag rises), absent when nothing is produced. */
  pct?: number;
  /** What the group reads of what is produced, in %: 100 less the net speed. */
  readPct?: number;
  /** The net speed in msg/s, absolute. */
  net?: number;
  produced?: number;
  read?: number;
  topic?: string;
  /** How long it has been rising, ms. */
  sinceMs?: number;
  /** When it began to rise, Unix ms. */
  since?: number;
}

/** What a catch-up says of the slope of the lag; `now` is the clock of the « depuis » (the date of the reading). */
export function trendFigures(c: CatchUp | undefined, now: number): TrendFigures | undefined {
  if (!c) return undefined;
  if (c.state === 'up_to_date') return { kind: 'up_to_date', arrow: '', case: 'upToDate' };
  if (!c.trend) return { kind: 'unmeasured', arrow: '', case: c.state === 'stopped' ? 'unmeasuredStopped' : 'unmeasured' };
  const stopped = c.state === 'stopped';
  const f: TrendFigures = {
    kind: c.trend, arrow: ARROWS[c.trend], case: c.trend, pct: c.net_pct, net: c.net_rate === undefined ? undefined : Math.abs(c.net_rate),
    produced: c.produced, read: c.read, topic: c.topic, since: c.since,
  };
  if (c.net_pct !== undefined) f.readPct = Math.round(100 - c.net_pct);
  if (c.trend === 'rising') {
    if (stopped) f.case = 'stoppedRising';
    else if (c.since) f.sinceMs = Math.max(0, now - c.since);
  } else if (c.trend === 'stable') {
    if (stopped) f.case = 'stoppedQuiet';
  } else if (c.net_pct === undefined) f.case = 'fallingNothing';
  return f;
}

export interface DrainFigures {
  etaMs: number;
  /** Under a minute: nothing is left to follow, no hour. */
  lessThanMinute: boolean;
  /** The hour it empties at: the date of the reading plus the time, nothing extrapolated. Unix ms. */
  endsAt?: number;
}

/** `at` is the date of the reading of the offsets (the server's `offsets_at`, at a date the date itself), never the clock of the screen. */
export function drainFigures(c: CatchUp | undefined, at: number | undefined): DrainFigures | undefined {
  if (!c || c.state !== 'eta' || !c.eta_ms) return undefined;
  const lessThanMinute = c.eta_ms < 60_000;
  return { etaMs: c.eta_ms, lessThanMinute, endsAt: lessThanMinute || at === undefined ? undefined : at + c.eta_ms };
}

export interface RetentionFigures {
  kind: 'ms' | 'open' | 'lost' | 'reason' | 'none';
  ms?: number;
  retentionMs?: number;
  topic?: string;
  reason?: string;
  bytesToo?: boolean;
  /** Less than an hour left. */
  urgent?: boolean;
}

export function retentionFigures(r: RetentionLeft | undefined): RetentionFigures {
  if (!r) return { kind: 'none' };
  if (r.lost) return { kind: 'lost', topic: r.topic };
  if (r.ms !== undefined) return { kind: r.open ? 'open' : 'ms', ms: r.ms, retentionMs: r.retention_ms, topic: r.topic, bytesToo: r.bytes_too, urgent: r.ms < 3_600_000 };
  return { kind: 'reason', reason: r.reason, topic: r.topic };
}

export interface CoincidesFigures {
  kind: 'burst' | 'silentBurst' | 'slow' | 'both' | 'nothing' | 'short_history' | 'few_days' | 'no_series' | 'no_now';
  /** Production over its habit, a ratio. */
  burst?: number;
  /** Reading in % of its habit. */
  slowPct?: number;
  ageDays?: number;
}

export function coincidesFigures(c: LagContext | undefined): CoincidesFigures | undefined {
  if (!c) return undefined;
  const slowPct = c.slow === undefined ? undefined : Math.round(c.slow * 100);
  if (c.burst !== undefined && c.slow !== undefined) return { kind: 'both', burst: c.burst, slowPct };
  if (c.burst !== undefined) return { kind: 'burst', burst: c.burst };
  // A topic that is usually silent and receives a batch: a burst, with no ratio to give (its habit is 0).
  if (c.burst_from_silence) return c.slow !== undefined ? { kind: 'silentBurst', slowPct } : { kind: 'silentBurst' };
  if (c.slow !== undefined) return { kind: 'slow', slowPct };
  if (c.usual_missing) return { kind: c.usual_missing, ageDays: c.age_days };
  return { kind: 'nothing' };
}

/** The slope of a row as the filter names it: up to date counts as a slope of its own. */
export const rowTrend = (r: Pick<GroupRow, 'catchup'>): LagTrend | 'up_to_date' | undefined => (r.catchup?.state === 'up_to_date' ? 'up_to_date' : r.catchup?.trend);
