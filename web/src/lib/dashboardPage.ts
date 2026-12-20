// Pure parts of the page of the personal dashboard: the count of the header and the place of a block on the grid.
import type { DashboardBlock, DashboardForm, DashboardPos, DashboardSize, DashboardView } from './api/dashboard';
import type { Tr } from './dashboardDescribe';

/** The most blocks a dashboard holds (the server's MaxBlocks). */
export const MAX_BLOCKS = 12;

/** « 5 blocs sur 12 · 3 lignes » (the singular keys when there is one block). */
export function countText(n: number, rows: number, tr: Tr): string {
  const blocks = tr.t(n === 1 ? 'dashboard.count.one' : 'dashboard.count', { n, max: MAX_BLOCKS });
  return `${blocks} · ${tr.t(rows === 1 ? 'dashboard.rows.one' : 'dashboard.rows', { rows })}`;
}

/** The CSS grid area of block `i`, read from `layout` (0-based col and row) and its size, never recomputed. */
export function placeStyle(view: DashboardView, i: number): string {
  const p: DashboardPos | undefined = view.layout[i];
  const b = view.blocks[i];
  if (!p || !b) return '';
  return `grid-column:${p.col + 1} / span ${b.w};grid-row:${p.row + 1} / span ${b.h}`;
}

/** From which age (ms) a cluster's last reading is told late: the freshness pastille turns red. */
export const STALE_MS = 5 * 60_000;

/** The sizes a form goes through with − and +: minimum, default, maximum (duplicates removed, smallest first). */
export function sizeSteps(f: DashboardForm | undefined): DashboardSize[] {
  if (!f) return [];
  const out: DashboardSize[] = [];
  for (const s of [f.min, f.default, f.max]) if (!out.some((o) => o.w === s.w && o.h === s.h)) out.push(s);
  return out.sort((a, b) => a.w * a.h - b.w * b.h);
}

/** The size after − (dir -1) or + (dir 1): the nearest step below or above the current area, `undefined` at the bound. */
export function stepSize(f: DashboardForm | undefined, w: number, h: number, dir: -1 | 1): DashboardSize | undefined {
  const steps = sizeSteps(f);
  const area = w * h;
  return dir < 0 ? steps.filter((s) => s.w * s.h < area).pop() : steps.find((s) => s.w * s.h > area);
}

/** The screen of the object of a block: its own page when it names one object, else the cluster's (the global board has a cluster per block). */
export function objectHref(b: DashboardBlock, cluster: string): string {
  if (b.form === 'cluster_state') return b.clusters.length === 1 ? `/c/${encodeURIComponent(b.clusters[0])}` : '/'; // the cluster, or the fleet home
  const c = `/c/${encodeURIComponent(cluster)}`;
  if (b.form === 'flow') return `${c}/flow`; // a flow block opens the flow of the cluster
  const names = b.selection.mode === 'names' ? (b.selection.names ?? []) : [];
  if (names.length !== 1) return c;
  const n = encodeURIComponent(names[0]);
  const page: Partial<Record<DashboardBlock['object'], string>> = { topic: `${c}/t/${n}`, group: `${c}/g/${n}`, broker: `${c}/b/${n}`, rack: `${c}/rack/${n}` };
  return page[b.object] ?? c;
}

/** The path of the dashboard of a scope: a cluster id, "" for the global one. */
export const boardPath = (scope: string): string => (scope ? `/c/${encodeURIComponent(scope)}/dashboard` : '/dashboard');

/** Whether the page shown is not yet the dashboard of this scope (a trailing slash is tolerated). */
export function shouldOpen(pathname: string, scope: string): boolean {
  return pathname.replace(/\/$/, '') !== boardPath(scope);
}

/** Whether the answer to reading number `mine` is outdated: a later reading was asked since. */
export const isStale = (mine: number, latest: number): boolean => mine < latest;
