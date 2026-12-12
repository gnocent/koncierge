// The band of the replays (v34, E3a.5): the figures of the replays the page has read, nothing read here (no clock, no language, no request).
// A gauge is a share from 0 to 100, or null when there is nothing to share (no replay, no message to replay): never a zero in its place.
import type { ReplayJob } from './api';

export interface ReplayFigures {
  /** Replays running now, and the share done of the messages of the first one (the one the page leads with). */
  running: number;
  firstShare: number | null;
  paused: number;
  /** Messages replayed so far, all replays. */
  messages: number;
  /** The rate cap (`spec.rate`, messages per second) of the first replay still active; null when none is active or it has no cap. */
  rate: number | null;
  /** Offsets the retention took before they were read, all replays. */
  lost: number;
  partitions: number;
  partitionsDone: number;
  partitionsShare: number | null;
}

const share = (done: number, total: number): number | null => (total > 0 ? Math.min(100, Math.round((100 * done) / total)) : null);

export function replayFigures(jobs: ReplayJob[]): ReplayFigures {
  const running = jobs.filter((j) => j.state === 'running');
  const first = running[0];
  const active = running[0] ?? jobs.find((j) => j.state === 'paused');
  const partitions = jobs.reduce((n, j) => n + j.partitions, 0);
  const partitionsDone = jobs.reduce((n, j) => n + j.partitions_done, 0);
  return {
    running: running.length,
    firstShare: first ? share(first.done_messages, first.messages) : null,
    paused: jobs.filter((j) => j.state === 'paused').length,
    messages: jobs.reduce((n, j) => n + j.done_messages, 0),
    rate: active?.spec.rate && active.spec.rate > 0 ? active.spec.rate : null,
    lost: jobs.reduce((n, j) => n + j.lost, 0),
    partitions,
    partitionsDone,
    partitionsShare: share(partitionsDone, partitions),
  };
}
