// The columns of the view « Par worker »: one per worker of a Connect cluster, worked out from the workers of the last readings alone.
import type { ConnectWorkerOut } from './api/ecosystem';

export const HELD_MAX = 20;

export interface WorkerHeld {
  name: string;
  /** Its tasks on this worker by state, the trouble first. */
  segments: { state: string; count: number }[];
}

export interface WorkerColumn {
  id: string;
  leader: boolean;
  /** Its tasks by state, the trouble first; a state without task is left out. */
  segments: { state: string; count: number }[];
  tasks: number;
  /** Its tasks over those of the cluster, 0 to 1; 0 when the cluster has no task. */
  share: number;
  /** Its tasks fewer than the busiest worker's (0 for the busiest, and for all when the loads are equal). */
  gap: number;
  /** The first 20 connectors it holds, by name. */
  held: WorkerHeld[];
  /** The connectors it holds beyond those shown. */
  more: number;
}

const ORDER = ['FAILED', 'UNASSIGNED', 'PAUSED', 'RESTARTING', 'RUNNING'];
const rank = (s: string) => {
  const i = ORDER.indexOf(s.toUpperCase());
  return i < 0 ? ORDER.length : i;
};
const segmentsOf = (tasks: Record<string, number> | undefined) =>
  Object.entries(tasks ?? {})
    .filter(([, n]) => n > 0)
    .map(([state, count]) => ({ state, count }))
    .sort((a, b) => rank(a.state) - rank(b.state) || a.state.localeCompare(b.state));
const sum = (segs: { count: number }[]) => segs.reduce((s, x) => s + x.count, 0);
const byName = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);

export function connectWorkers(workers: ConnectWorkerOut[]): WorkerColumn[] {
  const cols = workers.map((w) => {
    const segments = segmentsOf(w.tasks);
    const sorted = [...(w.held ?? [])].sort((a, b) => byName(a.name, b.name));
    const shown = sorted.slice(0, HELD_MAX);
    return {
      id: w.id,
      leader: !!w.leader,
      segments,
      tasks: sum(segments),
      held: shown.map((h) => ({ name: h.name, segments: segmentsOf(h.tasks) })),
      more: Math.max(w.connectors - shown.length, (w.held_more ?? 0) + sorted.length - shown.length, 0)
    };
  });
  const total = cols.reduce((s, c) => s + c.tasks, 0);
  const busiest = cols.reduce((m, c) => Math.max(m, c.tasks), 0);
  return cols
    .map((c) => ({ ...c, share: total > 0 ? c.tasks / total : 0, gap: busiest - c.tasks }))
    .sort((a, b) => byName(a.id, b.id));
}
