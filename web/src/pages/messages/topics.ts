// The choice of the topic of the Messages screen, pure: which cards are drawn when none is chosen yet, and, past what fits as cards,
// the surfaces of the families.
import type { Family, TopicRow } from '../../lib/api';
import { squarify, type Tile } from '../../lib/treemap';

/** Up to this many topics, all of them are cards; past it, the families and the busiest. */
export const FEW = 24;
/** The topics read lately that are shown (the memory of the browser). */
export const LATELY = 4;
const ROWS = 3;

export const byFamilies = (total: number): boolean => total > FEW;

export const columns = (width: number): number => (width < 500 ? 1 : width < 800 ? 2 : width < 1100 ? 3 : 4);

export const byRate = <T extends { name: string; rate?: number }>(rows: T[]): T[] => [...rows].sort((a, b) => (b.rate ?? -1) - (a.rate ?? -1) || a.name.localeCompare(b.name));

export interface Ready<T> {
  /** Read lately, then the critical ones that complete the row, each said as what it is. */
  lately: T[];
  critical: T[];
  busiest: T[];
}

/**
 * The cards offered while no topic is chosen. `recent`: the names kept by the browser, the last read first; `found`: the rows obtained
 * for them (a topic that is gone has none, it is not offered); no topic is drawn twice.
 */
export function ready<T extends { name: string; rate?: number }>(recent: string[], found: ReadonlyMap<string, T>, critical: T[], active: T[], cols: number): Ready<T> {
  const lately = recent.flatMap((n) => found.get(n) ?? []).slice(0, LATELY);
  const taken = new Set(lately.map((t) => t.name));
  const more = byRate(critical.filter((t) => !taken.has(t.name))).slice(0, LATELY - lately.length);
  for (const t of more) taken.add(t.name);
  const busiest = byRate(active.filter((t) => !taken.has(t.name))).slice(0, cols * (ROWS - 1));
  return { lately, critical: more, busiest };
}

export interface Surface extends Tile<Family> {
  /** How blue: its rate against that of the busiest family, 0,1 to 0,9. */
  shade: number;
}

/** The families as surfaces: as big as they hold topics (a small one keeps room for its name), as blue as they are busy. */
export function surfaces(families: Family[], width: number, height: number): Surface[] {
  const total = families.reduce((n, f) => n + f.topics, 0);
  const top = Math.max(0, ...families.map((f) => f.rate ?? 0));
  return squarify(families, (f) => Math.max(f.topics, total * 0.04), width, height).map((t) => ({ ...t, shade: 0.1 + (top ? 0.8 * Math.sqrt((t.item.rate ?? 0) / top) : 0) }));
}

/** The bubble of a topic read lately: what the page already knows of it, else its name alone. */
export function recentTitle(name: string, row: { partitions: number; rate?: number } | undefined, { t, tn, rate }: { t: typeof import('../../lib/i18n').t; tn: typeof import('../../lib/i18n').tn; rate: (n: number) => string }, read?: string): string {
  // A topic outside the listed ones has its name and the date of its last reading.
  const last = read === undefined ? '' : `\n${t('mread.side.readAt', { date: read })}`;
  if (!row) return name + last;
  return `${name}\n${tn('mread.topics.parts', row.partitions)}, ${row.rate === undefined ? '—' : t('mread.topics.rate', { r: rate(row.rate) })}${last}`;
}

const readKey = (cluster: string) => `koncierge.messages.readAt.${cluster}`;
function readDates(cluster: string): Record<string, number> {
  try {
    return JSON.parse(localStorage.getItem(readKey(cluster)) ?? '{}') ?? {};
  } catch {
    return {};
  }
}
export const readAt = (cluster: string, name: string): number | undefined => readDates(cluster)[name];
/** Kept for the last twenty topics read. */
export function markRead(cluster: string, name: string, at: number) {
  const list = Object.entries({ ...readDates(cluster), [name]: at }).sort((a, b) => b[1] - a[1]).slice(0, 20);
  try {
    localStorage.setItem(readKey(cluster), JSON.stringify(Object.fromEntries(list)));
  } catch {
    // Without it the bubble has no date.
  }
}

/** The topics the arrows walk: the next or the previous one, around. */
export const step = (at: number, by: number, length: number): number => (length ? (at + by + length) % length : 0);

export type Row = Pick<TopicRow, 'name' | 'rate' | 'mean_size' | 'partitions' | 'readers' | 'family'>;
