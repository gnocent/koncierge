// What is shown when nobody reads: the labels in front of the empty seat, the partition that waits the most. Pure: no Svelte, no DOM,
// no sentence.
import type { Row } from '../../../lib/groupModel.ts';

const SEATS = 10;

/** What is left to read: what the retention deleted is not. */
export const readable = (r: Row): number | null => (r.lag === null ? null : r.lag - (r.lost ?? 0));

/** Ten labels at most; beyond, the nine with the most left to read, in their order, and how many the tenth stands for. */
export function seats(rows: Row[]): { shown: Row[]; more: number } {
  if (rows.length <= SEATS) return { shown: rows, more: 0 };
  const kept = new Set([...rows].sort((a, b) => (readable(b) ?? 0) - (readable(a) ?? 0)).slice(0, SEATS - 1));
  return { shown: rows.filter((r) => kept.has(r)), more: rows.length - kept.size };
}

export const worst = (rows: Row[]): Row | null => [...rows].sort((a, b) => (readable(b) ?? 0) - (readable(a) ?? 0))[0] ?? null;
