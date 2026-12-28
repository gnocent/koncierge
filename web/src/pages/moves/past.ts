// The jobs over, of the Reassignments screen: how long each took against what was estimated when it started, and what it moved.
// Pure: no Svelte, no DOM, no clock.
import type { MoveItemState, MoveJob } from '../../lib/api/actions';

export interface PastJob {
  job: MoveJob;
  /** Milliseconds from its start to its end, the pauses included. */
  took: number;
  /** The duration its preview gave, in ms; null for a job that kept none. */
  estimate: { low: number; high: number } | null;
  done: number;
  all: number;
  failed: number;
  bytes: number;
  cancelled: boolean;
}

const STATES: MoveItemState[] = ['pending', 'moving', 'done', 'failed', 'cancelled'];
// The same rule as `jobActive` (lib/actions.ts), written here so that the file imports no store.
const over = (j: MoveJob) => j.state === 'done' || j.state === 'cancelled';

function pastJob(job: MoveJob): PastJob {
  // `counts` holds the failed elections but not the done ones.
  const elected = job.elections?.done ?? 0;
  const low = job.estimate_low_s;
  const high = job.estimate_high_s;
  return {
    job,
    took: Math.max(0, (job.ended ?? job.updated) - job.created),
    estimate: low !== undefined && high !== undefined && high > 0 ? { low: low * 1000, high: high * 1000 } : null,
    done: (job.counts.done ?? 0) + elected,
    all: STATES.reduce((n, s) => n + (job.counts[s] ?? 0), elected),
    failed: job.counts.failed ?? 0,
    bytes: job.bytes.done ?? 0,
    cancelled: job.state === 'cancelled',
  };
}

/** The jobs over, the last started first. With a period, those that touch it; the ones that ended before it are only counted. */
export function pastJobs(jobs: MoveJob[], period?: [number, number]): { rows: PastJob[]; before: number } {
  let before = 0;
  const rows: PastJob[] = [];
  for (const job of jobs.filter(over)) {
    if (period) {
      if ((job.ended ?? job.updated) < period[0]) {
        before++;
        continue;
      }
      if (job.created > period[1]) continue;
    }
    rows.push(pastJob(job));
  }
  rows.sort((a, b) => b.job.created - a.job.created || b.job.id - a.job.id);
  return { rows, before };
}

const MIN = 60_000;
const HOUR = 60 * MIN;
const STEPS = [MIN, 5 * MIN, 15 * MIN, 30 * MIN, HOUR, 2 * HOUR, 6 * HOUR, 12 * HOUR, 24 * HOUR, 48 * HOUR, 168 * HOUR];

/** The axis of the durations: its length, long enough for the longest job and estimate, and its marks (eight steps at most). */
export function durationAxis(rows: PastJob[]): { most: number; ticks: number[] } {
  const most = Math.max(MIN, ...rows.map((r) => Math.max(r.took, r.estimate?.high ?? 0))) * 1.04;
  const step = STEPS.find((s) => most / s <= 8) ?? Math.ceil(most / 8);
  return { most, ticks: Array.from({ length: Math.floor(most / step) + 1 }, (_, i) => i * step) };
}
