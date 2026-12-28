// The geometry of the drawing by worker: one row a worker of each Connect cluster, one block a task it holds, against the equal share of its
// cluster. The workers and their counts come from the health of Connect, the blocks from the list: what the list does not show (filtered,
// or past its page) makes one faded block, so the shares do not move with it. Pure: no Svelte, no DOM, no clock, no sentence, no colour.
import type { ConnectCluster, ConnectHealthCluster, ConnectorItem, ConnectItemTask } from '../../lib/api/ecosystem';
import { silentClusters } from '../../lib/connectSummary.ts';
import { kindOf } from './frame.ts';

export interface WorkerBlock { item: ConnectorItem; task: ConnectItemTask; x: number; w: number }

export interface WorkerRow {
  connect: string;
  /** null: the tasks that no worker holds, last. */
  id: string | null;
  reachable: boolean;
  suspect: boolean;
  /** What its address said of it; absent when nothing did. */
  health?: string;
  total: number;
  failed: number;
  /** Its tasks fewer than the busiest of its cluster. */
  less: number;
  blocks: WorkerBlock[];
  /** The tasks the list does not show, one faded block. */
  other: { n: number; x: number; w: number } | null;
  y: number;
  h: number;
}

export interface WorkersFrame {
  x: { n0: number; b0: number; b1: number; e: number };
  rows: WorkerRow[];
  /** The equal share of each cluster: where it stands, from and to which y. */
  fair: { connect: string; x: number; y0: number; y1: number }[];
  h: number;
}

/** The Connect clusters of which the axis has nothing fresh to draw, each with why; a first reading under way is not one. */
export const silentLines = (clusters: ConnectCluster[]) => silentClusters(clusters).map((c) => ({ name: c.name, reason: c.reason ?? ('error' as const) }));

const TOP = 38, LEGEND = 52, LOW = 56;
const r = (n: number) => Math.round(n * 10) / 10;
const RANK = { bad: 0, off: 1, run: 2 };

export function workersFrame({ health, items, w, h, narrow }: { health: ConnectHealthCluster[]; items: ConnectorItem[]; w: number; h: number; narrow: boolean }): WorkersFrame {
  const x = { n0: 14, b0: narrow ? 214 : 250, b1: w - (narrow ? 120 : 150), e: w - 14 };
  const sorted = [...items].sort((a, b) => RANK[kindOf(a)] - RANK[kindOf(b)] || a.name.localeCompare(b.name, 'fr'));
  const lines = health.flatMap((c) => {
    const held = sorted.filter((i) => i.connect === c.name).flatMap((item) => item.tasks.map((task) => ({ item, task })));
    const workers = [...c.workers].sort((a, b) => a.id.localeCompare(b.id, 'fr', { numeric: true }));
    const fair = workers.length ? workers.reduce((s, k) => s + sum(k.tasks), 0) / workers.length : 0;
    const known = new Set(workers.map((k) => k.id));
    const out = workers.map((k) => ({
      c, id: k.id as string | null, suspect: !!k.suspect, health: k.health, total: sum(k.tasks), failed: k.tasks.FAILED ?? 0, fair, own: held.filter((t) => t.task.worker === k.id),
    }));
    if (c.unassigned_tasks > 0) out.push({ c, id: null, suspect: false, health: undefined, total: c.unassigned_tasks, failed: 0, fair: 0, own: held.filter((t) => !t.task.worker || (t.task.state === 'UNASSIGNED' && !known.has(t.task.worker))) });
    return out;
  });
  const most = Math.max(1, ...lines.map((l) => Math.max(l.total, Math.ceil(l.fair))));
  const k = (x.b1 - x.b0) / most, gap = Math.min(6, k / 4);
  const rowH = Math.max(LOW, Math.min(132 * Math.min(1.5, h / 568), (h - TOP - LEGEND) / Math.max(1, lines.length)));

  const rows: WorkerRow[] = lines.map((l, i) => {
    const own = l.own.slice(0, l.total);
    const rest = l.total - own.length;
    const busiest = Math.max(...lines.filter((o) => o.c === l.c && o.id !== null).map((o) => o.total), 0);
    return {
      connect: l.c.name, id: l.id, reachable: l.c.reachable, suspect: l.suspect, health: l.health, total: l.total, failed: l.failed,
      less: l.id === null ? 0 : busiest - l.total,
      blocks: own.map((t, j) => ({ ...t, x: r(x.b0 + j * k), w: r(k - gap) })),
      other: rest > 0 ? { n: rest, x: r(x.b0 + own.length * k), w: r(rest * k - gap) } : null,
      y: r(TOP + i * rowH), h: r(rowH),
    };
  });
  const fair = health.flatMap((c) => {
    const mine = rows.filter((row) => row.connect === c.name && row.id !== null);
    const share = mine.reduce((s, row) => s + row.total, 0) / (mine.length || 1);
    return mine.length && share > 0 ? [{ connect: c.name, x: r(x.b0 + share * k - gap / 2), y0: mine[0].y, y1: r(mine[mine.length - 1].y + rowH) }] : [];
  });
  return { x, rows, fair, h: r(TOP + rows.length * rowH + LEGEND) };
}

/** The height the workers need in the least room. */
export const workersHeight = (health: ConnectHealthCluster[]) => workersFrame({ health, items: [], w: 900, h: 420, narrow: false }).h;

const sum = (states: Record<string, number>) => Object.values(states).reduce((a, b) => a + b, 0);
