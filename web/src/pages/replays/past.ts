// The past replays: one line by way, from the topic read to the topic written, each replay on its date. Pure.
import type { ReplayJob } from '../../lib/api/actions';

export const isPast = (j: Pick<ReplayJob, 'state'>): boolean => j.state !== 'running' && j.state !== 'paused';

export interface Way {
  key: string;
  source: string;
  target: string;
  cluster?: string;
  /** The biggest first, so that a small one is drawn over it. */
  jobs: ReplayJob[];
  /** Messages copied by all of them. */
  done: number;
}

/** The ways, the most replayed first, then the latest. */
export function ways(jobs: readonly ReplayJob[]): Way[] {
  const all = new Map<string, Way>();
  for (const j of jobs) {
    const key = [j.source, j.target_cluster ?? '', j.target].join('|');
    const way = all.get(key) ?? { key, source: j.source, target: j.target, cluster: j.target_cluster, jobs: [], done: 0 };
    way.jobs.push(j);
    way.done += j.done_messages;
    all.set(key, way);
  }
  const last = (w: Way) => Math.max(...w.jobs.map((j) => j.created));
  return [...all.values()].map((w) => ({ ...w, jobs: w.jobs.sort((a, b) => b.messages - a.messages) })).sort((a, b) => b.jobs.length - a.jobs.length || last(b) - last(a));
}

const DAY = 86_400_000;

/** The dates of the axis, from the oldest replay to now: a tick every round number of days, no closer than `apart` pixels. */
export function axis(first: number, now: number, x0: number, x1: number, apart = 74): { x: (t: number) => number; ticks: number[] } {
  const days = Math.max(1, Math.ceil((now - first) / DAY) + 1);
  const x = (t: number) => x0 + ((t - now + days * DAY) / (days * DAY)) * (x1 - x0);
  const room = (x1 - x0) / days;
  const step = [1, 2, 5, 7, 14, 30, 90, 180].find((s) => room * s > apart) ?? 365;
  const ticks: number[] = [];
  for (let t = now - step * DAY; x(t) > x0 + 20; t -= step * DAY) ticks.push(t);
  return { x, ticks };
}
