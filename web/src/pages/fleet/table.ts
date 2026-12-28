// The rows of the fleet as a table: the order of the server is the sickest first; a column sorts in place, what is not measured last.
// Pure.
import type { FleetBlock, FleetItem, FleetTopology } from '../../lib/api/home';
import type { Dir, Sort } from './address';
import { topicsOf } from '../../lib/technical.ts';

export interface Row {
  c: FleetItem;
  /** Its place in the order of the server. */
  rank: number;
  produced?: number;
  read?: number;
  disks?: number;
  racks?: number;
  brokers?: number;
  down: number;
  topics?: number;
  groups?: number;
  version?: string;
  readAt?: number;
}

/** The racks a cluster declares: a rack with no name is not one, so a cluster without racks says 0. Undefined before a first reading. */
export const racksOf = (topology: FleetTopology | undefined): number | undefined => topology?.racks.filter((r) => r.name !== '').length;

export function rows(items: FleetItem[], blocks: Record<string, FleetBlock | undefined>): Row[] {
  return items.map((c, rank) => {
    const list = blocks[c.id]?.topology?.racks.flatMap((r) => r.hosts.flatMap((h) => h.brokers));
    const known = c.state !== 'never' && c.state !== 'reading';
    const s = c.summary.storage;
    return {
      c, rank,
      produced: known ? c.summary.produce : undefined,
      read: known ? c.summary.read : undefined,
      disks: known && s?.total ? s.used / s.total : undefined,
      racks: known ? racksOf(blocks[c.id]?.topology) : undefined,
      brokers: known ? list?.length : undefined,
      down: c.state === 'ok' ? (list?.filter((b) => !b.online).length ?? 0) : 0,
      topics: known ? (c.logical ? topicsOf(c.logical.topics, c.logical.technical).n : c.totals.topics) : undefined,
      groups: known ? c.totals.groups : undefined,
      version: known ? (blocks[c.id]?.summary ?? c.summary).kafka?.join(', ') : undefined,
      readAt: known ? (c.state === 'ok' ? (c.last_contact ?? c.memo_at) : (c.summary_at ?? c.last_contact)) : undefined,
    };
  });
}

const VALUES: Record<Sort, (r: Row) => string | number | undefined> = {
  name: (r) => r.c.name, env: (r) => r.c.environment || undefined, state: (r) => r.rank, produced: (r) => r.produced, read: (r) => r.read,
  disks: (r) => r.disks, racks: (r) => r.racks, brokers: (r) => r.brokers, topics: (r) => r.topics, groups: (r) => r.groups, version: (r) => r.version, read_at: (r) => r.readAt,
};

export function sorted(list: Row[], sort: Sort | null, dir: Dir | null): Row[] {
  if (!sort) return list;
  const by = VALUES[sort], k = dir === 'desc' ? -1 : 1;
  return [...list].sort((a, b) => {
    const x = by(a), y = by(b);
    if (x === undefined || y === undefined) return x === y ? a.rank - b.rank : x === undefined ? 1 : -1;
    return k * (typeof x === 'string' ? x.localeCompare(y as string, undefined, { numeric: true }) : x - (y as number)) || a.rank - b.rank;
  });
}
