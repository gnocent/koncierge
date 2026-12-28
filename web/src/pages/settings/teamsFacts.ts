// What `GET /teams/reach` says of a team, cluster by cluster. Pure.
interface Count {
  id: string;
  topics: number;
  groups: number;
}

export interface Reach {
  teams: { name: string; clusters: Count[] }[];
  none: { clusters: Count[]; spread: { name: string; kind: 'topic' | 'group'; clusters: number }[]; spread_total: number };
  unread: string[];
  groups_incomplete: string[];
  /** Clusters counted on a reading of more than 5 minutes, with its date. */
  stale?: { id: string; at: number }[];
}

export interface Cell {
  id: string;
  /** Absent for a cluster never read. */
  n?: number;
  topics?: number;
  groups?: number;
  /** Why the figure is not whole. */
  why?: 'unread' | 'groups' | 'stale';
  /** The date of an old reading. */
  at?: number;
}

/** `name` null is what nobody owns. Undefined: the server has not counted this team (not read yet, or not in force). */
export function owned(reach: Reach | undefined, name: string | null, ids: string[]): { topics?: number; groups?: number; cells: Cell[] } | undefined {
  const counts = name === null ? reach?.none.clusters : reach?.teams.find((t) => t.name === name)?.clusters;
  if (!reach || !counts) return undefined;
  const cells = ids.map((id): Cell => {
    if (reach.unread.includes(id)) return { id, why: 'unread' };
    const c = counts.find((x) => x.id === id);
    const topics = c?.topics ?? 0;
    const groups = c?.groups ?? 0;
    const old = reach.stale?.find((x) => x.id === id);
    if (old) return { id, n: topics + groups, topics, groups, why: 'stale', at: old.at };
    return { id, n: topics + groups, topics, groups, why: reach.groups_incomplete.includes(id) ? 'groups' : undefined };
  });
  const read = cells.filter((c) => c.n !== undefined);
  const sum = (k: 'topics' | 'groups') => (ids.length && !read.length ? undefined : read.reduce((a, c) => a + (c[k] ?? 0), 0));
  return { topics: sum('topics'), groups: sum('groups'), cells };
}

export const radius = (n: number) => (n >= 100 ? 11 : n >= 10 ? 8 : 5);
