// The points of attention of the fleet grouped by cluster (v35, right column of the Summary view): one group per cluster that has
// points, in the order of the clusters given, the points of a group by level. Pure: it groups and filters, it words nothing.
import type { FleetAction, FleetItem } from './api/home';
import { isUnseenAction } from './fleetHorizon.ts';

export type ActionLevel = FleetAction['level'];
/** The levels of the filter, in the order of the toggles. */
export const CLUSTER_LEVELS: readonly ActionLevel[] = ['severe', 'upcoming', 'warn', 'info'];

const RANK: Record<ActionLevel, number> = { severe: 0, upcoming: 1, warn: 2, info: 3 };

export interface ClusterGroup {
  item: FleetItem;
  /** The points that pass the filter, an unreachable cluster first, then by level (the order given kept on a tie). */
  lines: FleetAction[];
  /** Points of the cluster by level, whatever the filter. */
  counts: Record<ActionLevel, number>;
  unseen: boolean;
  /** Unfolded when nobody chose: a high point, or a cluster that cannot be seen. */
  openByDefault: boolean;
}

/** A line of a cluster that cannot be seen passes every filter: it is the reason why the cluster says nothing else. */
const passes = (a: FleetAction, levels: ReadonlySet<ActionLevel>): boolean => isUnseenAction(a) || levels.has(a.level);

export function groupByCluster(actions: FleetAction[], items: FleetItem[], levels: ReadonlySet<ActionLevel> = new Set(CLUSTER_LEVELS)): ClusterGroup[] {
  const by = new Map<string, FleetAction[]>();
  for (const a of actions) by.set(a.cluster, [...(by.get(a.cluster) ?? []), a]);
  const out: ClusterGroup[] = [];
  for (const item of items) {
    const all = by.get(item.id) ?? [];
    const lines = all
      .filter((a) => passes(a, levels))
      .map((a, i) => ({ a, i }))
      .sort((x, y) => Number(isUnseenAction(y.a)) - Number(isUnseenAction(x.a)) || RANK[x.a.level] - RANK[y.a.level] || x.i - y.i)
      .map((e) => e.a);
    if (!lines.length) continue;
    const counts: Record<ActionLevel, number> = { severe: 0, upcoming: 0, warn: 0, info: 0 };
    for (const a of all) counts[a.level]++;
    const unseen = all.some(isUnseenAction);
    out.push({ item, lines, counts, unseen, openByDefault: unseen || counts.severe > 0 });
  }
  return out;
}

/** The points by level over the whole fleet, for the toggles. */
export function levelTotals(actions: FleetAction[]): Record<ActionLevel, number> {
  const n: Record<ActionLevel, number> = { severe: 0, upcoming: 0, warn: 0, info: 0 };
  for (const a of actions) n[a.level]++;
  return n;
}
