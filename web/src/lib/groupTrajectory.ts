// The data of the Trajectory of a group (tab Retard): what is loaded and what is worked out to draw the rates, the lag, the age of the oldest
// message not read and the two projections. Pure but for `loadTrajectory`, which takes the api as an argument (nothing global), so that
// `node --test` loads it.
import type { ChronicleAnswer, ChronicleQuery } from './api/chronicle.ts';
import type { CurvePoint, Flow, FlowCurve } from './api/flow.ts';
import type { CatchUp } from './api/groups.ts';
import { periodColumns } from './period.ts';

/** The calls the loading needs: `api` of the façade fits. */
export interface TrajectoryApi {
  flow: (c: string, zoom: { group: string; members: string; series: string; cols: string; from: string; to: string }, at?: number, s?: AbortSignal) => Promise<Flow>;
  curve: (c: string, kind: 'group_behind', key: string, from: number, to: number, at?: number, s?: AbortSignal) => Promise<CurvePoint[]>;
  chronicle: (c: string, q: ChronicleQuery, s?: AbortSignal) => Promise<ChronicleAnswer>;
}

/** What is asked of the server for one group: the flow with its series (one call, as the page), the age curve and the chronicle, in parallel. A call that fails gives its part empty, except the flow, which is the base. */
export interface TrajectoryLoad {
  flow: Flow;
  behind: CurvePoint[];
  chronicle: ChronicleAnswer | null;
}

/** `at`: the date of a past view (ms), absent for now. `now` is `at` or the clock of the caller; the window follows `periodColumns`. */
export async function loadTrajectory(api: TrajectoryApi, cluster: string, group: string, at: number | undefined, win: string, now: number, signal?: AbortSignal): Promise<TrajectoryLoad> {
  const { cols, step } = periodColumns(win);
  const to = at ?? now;
  const from = to - cols * step * 1000;
  const [flow, behind, chronicle] = await Promise.all([
    api.flow(cluster, { group, members: '1', series: '1', cols: String(cols), from: String(from), to: String(to) }, at, signal),
    api.curve(cluster, 'group_behind', group, from, to, at, signal).catch(() => [] as CurvePoint[]),
    api.chronicle(cluster, { kind: 'group', name: group, from, to, near: 'self' }, signal).catch(() => null),
  ]);
  return { flow, behind, chronicle };
}

/** Series on the same columns: column `i` begins at `from + i × step` (Unix seconds); null where nothing was measured. */
export interface TrajectorySeries {
  from: number;
  step: number;
  produced: (number | null)[];
  read: (number | null)[];
  lag: (number | null)[];
}

const cellsOf = (c: FlowCurve | undefined): (number | null)[] => c?.cells ?? [];

/** Adds the curves cell by cell; a column with no measure in any of them stays null. */
function sumCells(curves: (number | null)[][], n: number): (number | null)[] {
  const out: (number | null)[] = [];
  for (let i = 0; i < n; i++) {
    let s: number | null = null;
    for (const c of curves) if (c[i] != null) s = (s ?? 0) + (c[i] as number);
    out.push(s);
  }
  return out;
}

/** Produced (the `t:` keys summed: what the topics of the group take in), read and lag (the `g:` key of the group); null without series. */
export function trajectorySeries(flow: Flow, group: string): TrajectorySeries | null {
  if (flow.series_from === undefined || flow.series_step === undefined) return null;
  const prod = Object.entries(flow.produced_series ?? {}).filter(([k]) => k.startsWith('t:')).map(([, v]) => cellsOf(v));
  const read = cellsOf(flow.read_series?.[`g:${group}`]);
  const lag = cellsOf(flow.lag_series?.[`g:${group}`]);
  const n = Math.max(read.length, lag.length, ...prod.map((p) => p.length));
  if (n === 0) return null;
  const pad = (c: (number | null)[]) => Array.from({ length: n }, (_, i) => c[i] ?? null);
  return { from: flow.series_from, step: flow.series_step, produced: sumCells(prod, n), read: pad(read), lag: pad(lag) };
}

/** The age of the oldest message not read now, in seconds: the last point of the curve; null without a point. */
export const oldestAge = (behind: CurvePoint[]): number | null => (behind.length ? behind[behind.length - 1].v : null);

/** The ceiling of the reading: the greatest measure of the read series over the window; null when nothing was read. */
export function readCeiling(read: (number | null)[]): number | null {
  let m: number | null = null;
  for (const v of read) if (v != null && (m === null || v > m)) m = v;
  return m;
}

/** The seconds a projection looks ahead. */
export const PROJECTION_SECONDS = 6 * 3600;
/** The projection is cut where the lag reaches this many times the greatest lag drawn. */
export const PROJECTION_SCALE = 1.6;

/** A line from the lag now (`from`) to its value after `sec` seconds (`to`). */
export interface Projection {
  sec: number;
  from: number;
  to: number;
  /** The line was cut at the top of the scale: `fullTo` is where it would have gone in the 6 h. */
  truncated?: boolean;
  fullTo?: number;
}

/** The top of the scale of the lag: the greatest of the curve and of the lag now, with room for the projection. */
export const lagScaleMax = (lag: (number | null)[], lagNow: number): number => Math.max(readCeiling(lag) ?? 0, lagNow, 1) * PROJECTION_SCALE;

/** At the present rhythm: the lag grows by `net` (produced minus read, msg/s) for 6 h, cut at 1.6 × the greatest lag drawn. Null when the group catches up (net not above 0) or has no lag. */
export function projectionNow(lagNow: number, net: number, scaleMax: number): Projection | null {
  if (!(net > 0) || !(lagNow > 0)) return null;
  const full = lagNow + net * PROJECTION_SECONDS;
  if (full <= scaleMax) return { sec: PROJECTION_SECONDS, from: lagNow, to: full };
  const sec = Math.max(0, ((scaleMax - lagNow) / net));
  return { sec: Math.min(sec, PROJECTION_SECONDS), from: lagNow, to: Math.min(scaleMax, full), truncated: true, fullTo: full };
}

/** The net rate to project: the one the server worked out for the group, else the last produced minus the last read. */
export function netRate(catchup: CatchUp | undefined, s: TrajectorySeries | null): number | null {
  if (catchup?.net_rate !== undefined) return catchup.net_rate;
  if (!s) return null;
  const last = (c: (number | null)[]) => {
    for (let i = c.length - 1; i >= 0; i--) if (c[i] != null) return c[i] as number;
    return null;
  };
  const p = last(s.produced);
  const r = last(s.read);
  return p === null || r === null ? null : p - r;
}

/** If the group read at its usual p95: it catches up at `endsAt` (ms) after `sec` seconds, or never (`never`, even at that speed). */
export interface P95Projection {
  readP95: number;
  never: boolean;
  /** Seconds to the end of the line (the catch-up, or the 6 h when it comes later). */
  sec?: number;
  /** Lag at the end of the line. */
  to?: number;
  /** When it catches up, ms; absent when never, or when the group is not caught up within the window drawn. */
  endsAt?: number;
}

export function projectionP95(catchup: CatchUp | undefined, lagNow: number, now: number): P95Projection | null {
  const h = catchup?.hypothesis;
  if (!h) return null;
  if (!h.eta_ms || h.eta_ms <= 0) return { readP95: h.read_p95, never: true };
  const sec = Math.min(h.eta_ms / 1000, PROJECTION_SECONDS);
  const to = Math.max(0, lagNow * (1 - (sec * 1000) / h.eta_ms));
  return { readP95: h.read_p95, never: false, sec, to, ...(h.eta_ms / 1000 <= PROJECTION_SECONDS ? { endsAt: now + h.eta_ms } : {}) };
}

/** An episode of the group: when it began (ms), when it ended (absent: it goes on), and what it is. */
export interface TrajectoryEpisode {
  type: 'growing_lag' | 'retention_risk';
  start: number;
  end?: number;
}

export function trajectoryEpisodes(chronicle: ChronicleAnswer | null | undefined): TrajectoryEpisode[] {
  const out: TrajectoryEpisode[] = [];
  for (const it of chronicle?.items ?? []) {
    if (it.source !== 'episode' || (it.type !== 'growing_lag' && it.type !== 'retention_risk')) continue;
    const start = it.ts_lo || it.ts;
    out.push({ type: it.type, start, ...(it.ongoing ? {} : { end: it.ts }) });
  }
  return out.sort((a, b) => a.start - b.start);
}

/** What the opening sentence of the Trajectory says, as facts (the words come from `headlineText`). */
export interface Headline {
  /** The reading never went above `read` over the window, whereas it already read at `p95`. */
  ceiling: { read: number; p95: number } | null;
  /** The lag per hour at the present rhythm, signed. */
  slopeHour: number | null;
  /** At its p95 the group catches up in `ms`, or never (what is produced then, when known). */
  catchUp: { kind: 'in'; ms: number } | { kind: 'never'; p95: number; produced: number | null } | null;
  /** The earliest the first messages not read are purged, ms from now. */
  lossInMs: number | null;
  /** The age of the oldest message not read went over the retention at `at` (ms); `before`: already over at the start of the window. */
  crossed: { at: number; before: boolean } | null;
}

export interface HeadlineIn {
  ceiling: number | null;
  p95: number | null;
  net: number | null;
  producedNow: number | null;
  catchup?: CatchUp;
  lossInMs?: number | null;
  /** The retention is over (messages not read are purged). */
  lost?: boolean;
  /** The curve of the age of the oldest message not read (seconds) and the retention (ms). */
  behind: CurvePoint[];
  retentionMs: number | null;
  /** The start of the window, ms. */
  windowStart: number;
}

/** When the age of the oldest message not read first went over the retention: null when it did not (or without a retention or a curve). */
export function retentionCrossing(behind: CurvePoint[], retentionMs: number | null, windowStart: number): { at: number; before: boolean } | null {
  if (retentionMs == null || !behind.length) return null;
  const limit = retentionMs / 1000;
  const i = behind.findIndex((p) => p.v >= limit);
  if (i < 0) return null;
  return i === 0 ? { at: Math.min(windowStart, behind[0].t * 1000), before: true } : { at: behind[i].t * 1000, before: false };
}

/** The ceiling counts when the group reads under 90 % of what it has read at its p95 and its lag is rising. */
export function trajectoryHeadline(i: HeadlineIn): Headline {
  const ceiling = i.ceiling != null && i.p95 != null && i.p95 > 0 && i.ceiling < i.p95 * 0.9 && (i.net ?? 0) > 0 ? { read: i.ceiling, p95: i.p95 } : null;
  const slopeHour = i.net != null && Math.abs(i.net) * 3600 >= 1 ? i.net * 3600 : null;
  const h = i.catchup?.hypothesis;
  let catchUp: Headline['catchUp'] = null;
  if (h) catchUp = h.eta_ms && h.eta_ms > 0 ? { kind: 'in', ms: h.eta_ms } : { kind: 'never', p95: h.read_p95, produced: i.producedNow };
  const crossed = i.lost ? retentionCrossing(i.behind, i.retentionMs, i.windowStart) : null;
  return { ceiling, slopeHour, catchUp, lossInMs: i.lost ? null : i.lossInMs ?? null, crossed };
}

/** The words: `tr` translates a key, the others write a figure (injected, so that the module is tested outside the browser). */
export interface HeadlineWords {
  tr: (key: string, params?: Record<string, string | number>) => string;
  rate: (n: number) => string;
  duration: (ms: number) => string;
  time: (ms: number) => string;
}

export function headlineText(h: Headline, w: HeadlineWords): string {
  const out: string[] = [];
  if (h.crossed) out.push(w.tr(h.crossed.before ? 'group.trajectory.headline.crossedBefore' : 'group.trajectory.headline.crossed', { time: w.time(h.crossed.at) }));
  if (h.ceiling) out.push(w.tr('group.trajectory.headline.ceiling', { c: w.rate(h.ceiling.read), p: w.rate(h.ceiling.p95) }));
  if (h.slopeHour != null && !h.crossed) out.push(w.tr(h.slopeHour > 0 ? 'group.trajectory.headline.slopeUp' : 'group.trajectory.headline.slopeDown', { v: w.rate(Math.abs(h.slopeHour)) }));
  if (h.catchUp?.kind === 'in') out.push(w.tr('group.trajectory.headline.catchIn', { d: w.duration(h.catchUp.ms) }));
  if (h.catchUp?.kind === 'never') {
    const key = h.catchUp.produced != null ? 'group.trajectory.headline.neverProd' : 'group.trajectory.headline.never';
    out.push(w.tr(key, { p: w.rate(h.catchUp.p95), prod: h.catchUp.produced != null ? w.rate(h.catchUp.produced) : '' }));
  }
  if (h.lossInMs != null) out.push(w.tr('group.trajectory.headline.loss', { d: w.duration(h.lossInMs) }));
  return out.join(' ');
}

/** A rebalance of the group read in its chronicle, to mark on the time axis: when (ms) and the event (`ref`) the address names. */
export interface TrajectoryRebalance {
  at: number;
  ref?: number;
}

export function trajectoryRebalances(chronicle: ChronicleAnswer | null | undefined): TrajectoryRebalance[] {
  const out: TrajectoryRebalance[] = [];
  for (const it of chronicle?.items ?? []) {
    if (it.source !== 'event' || it.type !== 'group_rebalanced' || it.details?.baseline) continue;
    out.push({ at: it.ts, ...(it.ref ? { ref: it.ref } : {}) });
  }
  return out.sort((a, b) => a.at - b.at);
}

/** Since when the history of the group is known: the earliest measured cell or point of the age curve (ms); null without any. */
export function historySince(s: TrajectorySeries | null, behind: CurvePoint[]): number | null {
  const ts: number[] = [];
  if (s) {
    const i = [s.produced, s.read, s.lag].map((c) => c.findIndex((v) => v != null)).filter((k) => k >= 0);
    if (i.length) ts.push((s.from + Math.min(...i) * s.step) * 1000);
  }
  if (behind.length) ts.push(behind[0].t * 1000);
  return ts.length ? Math.min(...ts) : null;
}
