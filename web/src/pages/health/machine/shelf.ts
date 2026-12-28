// How the shelf of the disks of a host is laid out when there are many. Pure.
import type { Disk } from './facts.ts';

export interface Column {
  /** null: the disks no broker writes on. */
  broker: number | null;
  disks: Disk[];
}

export function shelfColumns(disks: Disk[]): Column[] {
  const by = new Map<number | null, Disk[]>();
  for (const d of disks) {
    const id = d.brokers[0] ?? null;
    by.set(id, [...(by.get(id) ?? []), d]);
  }
  return [...by].map(([broker, list]) => ({ broker, disks: list })).sort((a, b) => (a.broker ?? Infinity) - (b.broker ?? Infinity));
}

/** Under this width the cards of the shelf go two to a row. 0: not measured yet. */
export const NARROW = 560;
export const perRow = (count: number, w: number): number => (w > 0 && w < NARROW ? Math.min(2, count) : Math.max(1, count));

/** A column per broker needs the whole width of a phone: its name would be cut on half of it. */
export const columnsPerRow = (count: number, w: number): number => (w > 0 && w < 420 ? 1 : perRow(count, w));

const columnHeight = (c: Column) => 32 + c.disks.length * 23;

export function shelfHeight(disks: Disk[], w = 0): number {
  if (disks.length <= 6) {
    const rows = Math.ceil(disks.length / perRow(disks.length, w));
    return Math.max(1, rows) * 100 - 12;
  }
  const columns = shelfColumns(disks);
  const n = columnsPerRow(columns.length, w);
  let h = 0;
  for (let i = 0; i < columns.length; i += n) h += Math.max(...columns.slice(i, i + n).map(columnHeight)) + 10;
  return h - 10;
}
