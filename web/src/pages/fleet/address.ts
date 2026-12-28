// The address of the fleet: the environment, the view, the sort of the table, the search, the period, the cluster chosen, and the
// translation of the addresses of the screen it replaces. Pure: no DOM, no router, no clock.
import type { FleetSpan } from '../../lib/api/home';

export type View = 'draw' | 'table';
/** The columns of the table; no sort is the sickest first. */
export const SORTS = ['name', 'env', 'state', 'produced', 'read', 'disks', 'racks', 'brokers', 'topics', 'groups', 'version', 'read_at'] as const;
export type Sort = (typeof SORTS)[number];
export type Dir = 'asc' | 'desc';

export interface Address {
  /** Null: every environment; else one, or `none`. */
  env: string | null;
  view: View;
  sort: Sort | null;
  dir: Dir | null;
  q: string;
  span: FleetSpan;
  cluster: string | null;
}

export function readAddress(p: URLSearchParams): Address {
  const sort = SORTS.find((s) => s === p.get('sort')) ?? null;
  const dir = p.get('dir');
  return {
    env: p.get('env')?.split(',').filter(Boolean)[0] ?? null,
    view: sort || p.get('as') === 'table' ? 'table' : 'draw',
    sort,
    dir: sort && (dir === 'asc' || dir === 'desc') ? dir : null,
    q: p.get('q') ?? '',
    span: p.get('span') === '7d' ? '7d' : '24h',
    cluster: p.get('cluster') || null,
  };
}

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(p: URLSearchParams): Record<string, string | null> | null {
  const set: Record<string, string | null> = {};
  const env = p.get('env');
  if (env !== null && env.includes(',')) set.env = env.split(',').filter(Boolean)[0] ?? null;
  if (p.has('as') && p.get('as') !== 'table') set.as = null;
  if (p.has('dense')) set.dense = null;
  if (p.get('sort') === 'activity') Object.assign(set, { sort: 'produced', dir: 'desc' });
  else if (p.get('sort') === 'sick') Object.assign(set, { sort: null, dir: null });
  return Object.keys(set).length ? set : null;
}

/** The cluster of the address among those of the list, else the first of the list. */
export const choose = (cluster: string | null, ids: string[]): string | null => (cluster && ids.includes(cluster) ? cluster : (ids[0] ?? null));

/** What a key does on a row: the cluster to choose, null to go back to the first of the list, undefined for a key that is not ours. */
export function rowKey(ids: string[], id: string, key: string): string | null | undefined {
  if (key === 'Enter' || key === ' ') return id;
  if (key === 'Escape') return null;
  const step = key === 'ArrowDown' || key === 'ArrowRight' ? 1 : key === 'ArrowUp' || key === 'ArrowLeft' ? -1 : 0;
  return step ? ids[Math.min(ids.length - 1, Math.max(0, ids.indexOf(id) + step))] : undefined;
}
