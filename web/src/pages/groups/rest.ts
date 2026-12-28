// The list behind the frame of the values where nothing waits (« 16 other hosts »): the machines or sub-networks the topology knows, less
// those the drawing already shows. Pure: no Svelte, no DOM, no clock. A delay that is not known is `undefined`, never 0.
import type { HostRow, NetRow } from '../../lib/api/groups';

export type RestSort = 'name' | 'members' | 'third';

export interface RestRow {
  value: string;
  members: number;
  /** Hosts: the longest delay of its groups, ms; 0 is up to date. Sub-networks: how many hosts it holds. */
  third?: number;
  /** It holds a late partition, as the server says; absent when it does not say. */
  late?: boolean;
}

/** Rows shown before « n more ». */
export const REST_ROWS = 20;

export function restRows(axis: 'host' | 'subnet', read: { hosts?: HostRow[]; nets?: NetRow[] }, taken: ReadonlySet<string>): RestRow[] {
  if (axis === 'subnet') return (read.nets ?? []).filter((n) => n.net && !taken.has(n.net)).map((n) => ({ value: n.net, members: n.members, third: n.hosts, ...(n.late === undefined ? {} : { late: n.late }) }));
  return (read.hosts ?? []).filter((h) => !taken.has(h.host)).map((h) => ({ value: h.host, members: h.members, third: h.delay_known === false || h.delay_hi_ms === undefined ? undefined : h.delay_hi_ms, ...(h.late === undefined ? {} : { late: h.late }) }));
}

/** The machines where nothing waits: the title of the list counts these, as the frame of the drawing does. */
export const quiet = (rows: RestRow[]) => rows.filter((r) => r.late === false).length;

/** The names go from A to Z, the figures from the largest; what is not known is last. */
export function sortRest(rows: RestRow[], by: RestSort, up = false): RestRow[] {
  const key = (r: RestRow) => (by === 'name' ? undefined : by === 'members' ? r.members : r.third);
  const way = by === 'name' ? 1 : -1;
  return [...rows].sort((a, b) => {
    const [x, y] = [key(a), key(b)];
    if (x === undefined && y === undefined) return a.value.localeCompare(b.value, undefined, { numeric: true });
    if (x === undefined) return 1;
    if (y === undefined) return -1;
    return (x === y ? a.value.localeCompare(b.value, undefined, { numeric: true }) : (x - y) * way) * (up ? -1 : 1) || 0;
  });
}
