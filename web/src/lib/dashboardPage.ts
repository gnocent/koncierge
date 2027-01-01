// Pure parts of the page of the personal dashboard: the count of the header and the place of a block on the grid.
import type { DashboardBlock, DashboardPos, DashboardView } from './api/dashboard';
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

/** Under this width (px) the dashboard is read in one column, without composing. */
export const NARROW_PX = 900;

/** The side of the largest square cell such that 12 columns and `rows` rows, gaps included, fit in width x height (floored, never negative; 0 rows: fills the width). */
export function wallCell(width: number, height: number, rows: number, gap: number): number {
  const byWidth = (width - 11 * gap) / 12;
  const cell = rows > 0 ? Math.min(byWidth, (height - (rows - 1) * gap) / rows) : byWidth;
  return Math.max(0, Math.floor(cell));
}

/** From which age (ms) a cluster's last reading is told late: the freshness pastille turns red. */
export const STALE_MS = 5 * 60_000;

/** The screen of the object of a block: its own page when it names one object, else the cluster's (the global board has a cluster per block). */
export function objectHref(b: DashboardBlock, cluster: string): string {
  if (b.form === 'cluster_state') return b.clusters.length === 1 ? `/c/${encodeURIComponent(b.clusters[0])}` : '/'; // the cluster, or the fleet home
  const c = `/c/${encodeURIComponent(cluster)}`;
  if (b.form === 'flow') return `${c}/flow`; // a flow block opens the flow of the cluster
  // The forms that show many objects open their list: the topics (treemap, multiples of topics), the groups, else the cluster home, which is the map of its brokers.
  if (b.form === 'treemap' || b.form === 'marimekko') return `${c}/org?tab=topics`;
  if (b.form === 'topology') return c;
  if (b.form === 'matrix') return `${c}/org?tab=groups`; // the list of the consumer groups
  if (b.form === 'partitions' && b.selection.mode !== 'names') return `${c}/org?tab=topics`; // one topic: its own page, below
  if (b.form === 'events') return `${c}/events`; // the chronicle of the cluster
  if (b.form === 'saturation' && b.selection.mode !== 'names') return c; // several disks: the home of the cluster, the map of its brokers
  if (b.form === 'multiples' && (b.object === 'topic' || b.object === 'group') && b.selection.mode !== 'names') return `${c}/org?tab=${b.object === 'topic' ? 'topics' : 'groups'}`;
  const names = b.selection.mode === 'names' ? (b.selection.names ?? []) : [];
  if (names.length !== 1) return c;
  const n = encodeURIComponent(names[0]);
  const page: Partial<Record<DashboardBlock['object'], string>> = { topic: `${c}/t/${n}`, group: `${c}/g/${n}`, broker: `${c}/b/${n}`, rack: `${c}/rack/${n}`, host: `${c}/m/${n}` };
  return page[b.object] ?? c;
}

/** The group of a pair "group|topic" (a topic never holds "|", so the cut is at the last one), or null for a plain name. */
const pairGroup = (name: string): string | null => {
  const i = name.lastIndexOf('|');
  return i > 0 ? name.slice(0, i) : null;
};

/** The forms that unfold a group into its pairs when the measure is the delay in time: the list of `pairForm` (internal/clusters/dashresolve.go), to keep the same. */
const PAIR_FORMS = ['line', 'heat', 'peaks', 'multiples', 'ranking', 'beforeafter', 'deviation', 'horizon'];

/** The names of this block are pairs "group|topic" (else a name with a "|" is a consumer group's, and is left whole): the rule of `pairForm` and `pairValues` of the server. */
export const isPairs = (b: Pick<DashboardBlock, 'object' | 'measure' | 'form'>): boolean => b.object === 'group' && b.measure === 'group_topic_delay' && PAIR_FORMS.includes(b.form);

/** What a block shows for the name of one of its objects: "topic · group" for a pair "group|topic" (`pair`), else the name itself. */
export function objectLabel(name: string, pair = false): string {
  const g = pair ? pairGroup(name) : null;
  return g === null ? name : `${name.slice(g.length + 1)} · ${g}`;
}

/** The page of one object of a block (a tile, a small curve, a broker of the topology): the cluster's own page when the object has none; a pair "group|topic" (`pair`) opens its group. */
export function objectPath(cluster: string, object: DashboardBlock['object'], name: string, pair = false): string {
  const c = `/c/${encodeURIComponent(cluster)}`;
  const n = encodeURIComponent(object === 'group' && pair ? (pairGroup(name) ?? name) : name);
  const page: Partial<Record<DashboardBlock['object'], string>> = { topic: `${c}/t/${n}`, group: `${c}/g/${n}`, broker: `${c}/b/${n}`, rack: `${c}/rack/${n}`, host: `${c}/m/${n}` };
  return page[object] ?? c;
}

/** The path of the dashboard of a scope: a cluster id, "" for the global one. */
export const boardPath = (scope: string): string => (scope ? `/c/${encodeURIComponent(scope)}/dashboard` : '/dashboard');

/** Whether the page shown is not yet the dashboard of this scope (a trailing slash is tolerated). */
export function shouldOpen(pathname: string, scope: string): boolean {
  return pathname.replace(/\/$/, '') !== boardPath(scope);
}

/** Whether the answer to reading number `mine` is outdated: a later reading was asked since. */
export const isStale = (mine: number, latest: number): boolean => mine < latest;
