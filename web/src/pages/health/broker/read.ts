// The series of the Health tab of a broker over one window. A reading that fails keeps the last value.
import { api } from '../../../lib/api';
import { healthApi } from '../../../lib/api/health';
import { readingFailed } from '../served';
import type { Raw } from './lanes';

export interface Asked {
  cluster: string;
  id: number;
  machine: string;
  at: number | undefined;
  from: number;
  to: number;
  cols: number;
}

export async function readSeries({ cluster: c, id, machine, at, from, to, cols }: Asked, last: Raw | null, signal: AbortSignal): Promise<Raw> {
  const grid = (kind: Parameters<typeof api.grid>[1], keys: string[]) => api.grid(c, kind, { keys }, from, to, cols, at, signal);
  const read = await Promise.allSettled([
    healthApi.neighbours(c, id, { at, from, to, cols }, signal),
    grid('broker_est', [`${id}|bytes_replicated`, `${id}|bytes_served`]),
    grid('broker_replicas', [String(id)]),
    grid('broker_leaders', [String(id)]),
    grid('broker_metric', [`${id}|process_cpu`]),
    grid('host_metric', [`${machine}|memory_used_ratio|`, `${machine}|cpu_busy|`]),
    grid('broker_disk_ratio', [String(id)]),
    grid('broker_out_of_isr', [String(id)]),
    healthApi.changes(c, id, { at, from, to }, signal).then((r) => r.changes),
  ] as const);
  const kept = <T>(r: PromiseSettledResult<T>, was: T): T => (r.status === 'fulfilled' ? r.value : was);
  const [neighbours, est, replicas, leaders, own, host, ratio, isr, changes] = read;
  return {
    failed: !!last && read.some(readingFailed),
    // The first reading has nothing to keep: what failed is missing, and is said.
    unread: !last && read.some(readingFailed),
    from,
    to,
    cols,
    neighbours: kept(neighbours, last?.neighbours ?? null),
    est: kept(est, last?.est ?? null),
    replicas: kept(replicas, last?.replicas ?? null),
    leaders: kept(leaders, last?.leaders ?? null),
    own: kept(own, last?.own ?? null),
    host: kept(host, last?.host ?? null),
    ratio: kept(ratio, last?.ratio ?? null),
    isr: kept(isr, last?.isr ?? null),
    changes: kept(changes, last?.changes ?? null),
  };
}
