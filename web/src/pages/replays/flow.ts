// The rows of partitions of the drawing of a replay, and how thick their ribbons are. Pure.
import type { ReplayDetail, ReplayItem } from '../../lib/api/actions';

export type RowState = 'done' | 'now' | 'wait';

export interface Row {
  kind: 'partition' | 'before' | 'current' | 'after';
  /** The partition of a row of one; absent when the page of items read does not hold it. */
  partition?: number;
  partitions: number;
  state: RowState;
  messages: number;
  done: number;
  /** Offsets erased before they were read; absent for a row that adds several partitions up. */
  lost?: number;
}

/** One row by partition; past 14 partitions the server gives three, and those with no partition are left out. */
export function rows({ items, progress }: Pick<ReplayDetail, 'items' | 'progress'>): Row[] {
  // By the position, as the server: a partition that lost offsets never reaches its count.
  const finished = (i: ReplayItem) => i.next >= i.until;
  const now = items.find((i) => !finished(i));
  if (!progress) {
    return items.map((i) => ({
      kind: 'partition', partition: i.partition, partitions: 1, state: finished(i) ? 'done' : i === now ? 'now' : 'wait',
      messages: i.messages, done: i.done_messages, lost: i.lost ?? 0,
    }));
  }
  const { before, current, after } = progress;
  const all: Row[] = [
    { kind: 'before', state: 'done', ...before },
    { kind: 'current', state: 'now', ...current, partition: now?.partition },
    { kind: 'after', state: 'wait', ...after },
  ];
  return all.filter((r) => r.partitions > 0);
}

/** The thickness of the ribbon of a row in a drawing where each row is `height` high. */
export const thickness = (count: number, height: number): number => (count < 5 ? 22 : Math.max(2, Math.min(9, height - 14)));

/** The bar of a row, in parts of the width: with few rows each one is whole, else they compare to the biggest. */
export function bar(row: Row, all: Row[]): { width: number; lost: number; done: number } {
  const of = (r: Row) => r.messages + (r.lost ?? 0);
  const full = all.length < 5 ? of(row) : Math.max(...all.map(of));
  if (!full) return { width: 0, lost: 0, done: 0 };
  return { width: of(row) / full, lost: (row.lost ?? 0) / full, done: row.done / full };
}
