// What the tools above the list do with the page read: the order of the lines and the fields kept as columns. Pure.
import type { Column } from './rows';

export type Order = 'written' | 'size';

/** The lines come newest first; by size, the biggest first, ties keep that order. */
export const ordered = <T extends { size?: number }>(items: T[], by: Order): T[] => (by === 'size' ? [...items].sort((a, b) => (b.size ?? 0) - (a.size ?? 0)) : items);

/** The columns the person kept, in the order of the reading; with no choice, or none of it found here, the standard ones. */
export function keptColumns(all: Column[], kept: string[] | null, standard: Column[] = all): Column[] {
  const out = kept ? all.filter((c) => kept.includes(c.name)) : [];
  return out.length ? out : standard;
}

/** A field ticked or unticked, starting from what is shown; the last one stays. */
export function toggled(shown: string[], name: string): string[] {
  const out = shown.includes(name) ? shown.filter((n) => n !== name) : [...shown, name];
  return out.length ? out : shown;
}

type Placed = { partition: number; offset: number; shape?: number };
/** Two messages of the page to set side by side, the older first. */
export type Two<T> = { low: T; blocking: T };

function below<T extends Placed>(items: T[], blocking: T | undefined, fits: (m: T) => boolean): Two<T> | null {
  if (!blocking) return null;
  let low: T | undefined;
  for (const m of items) if (m.partition === blocking.partition && m.offset < blocking.offset && fits(m) && (!low || m.offset > low.offset)) low = m;
  return low ? { low, blocking } : null;
}

/** Around a consumer group: the message it reads next on the partition, and the last one below it. */
export const lastHandled = <T extends Placed>(items: T[], partition: number, next: number | undefined): Two<T> | null =>
  below(items, items.find((m) => m.partition === partition && m.offset === next), () => true);

/** A pair ticked by hand reads from the oldest to the newest (the offset decides two of the same date). */
export const oldestFirst = <T extends Placed & { timestamp: number }>(items: T[]): T[] =>
  [...items].sort((a, b) => a.timestamp - b.timestamp || a.partition - b.partition || a.offset - b.offset);

/** The first change of form and the message of a known form before it among those kept: with a filter it is not its neighbour. */
export const keptPrevious = <T extends Placed>(items: T[], change: { partition: number; offset: number } | undefined): Two<T> | null =>
  below(items, items.find((m) => m.partition === change?.partition && m.offset === change?.offset), (m) => m.shape !== undefined);
