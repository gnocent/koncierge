// The assignment of the partitions of one topic between the members of a group, one cell per partition (or per block of them past MAX_CELLS).
import type { GroupMember } from './api/groups';

/** Past this many partitions, a cell covers several of them. */
export const MAX_CELLS = 240;

export interface AssignCell {
  /** The first partition the cell covers, and the last. */
  from: number;
  to: number;
  /** The index (in the list given) of the member that holds most of them; null when no member holds any. */
  owner: number | null;
  /** How many of the partitions of the cell no member holds. */
  free: number;
}

export interface AssignGrid {
  cells: AssignCell[];
  /** The partitions each cell covers (1 up to MAX_CELLS partitions). */
  per: number;
  /** The partitions no member holds. */
  unassigned: number;
}

/**
 * The cells of `parts` partitions (0 to parts-1) of a topic: the member of each, by what `assigned[topic]` says. A cell that covers
 * several partitions takes the member that holds most of them (the first of the list on a tie); a partition no member holds is free.
 * A partition a member holds beyond `parts` widens the topic.
 */
export function assignGrid(members: Pick<GroupMember, 'assigned'>[], topic: string, parts: number, max = MAX_CELLS): AssignGrid {
  const owner = new Map<number, number>();
  let top = parts;
  members.forEach((m, i) => {
    for (const p of m.assigned?.[topic] ?? []) {
      if (!owner.has(p)) owner.set(p, i);
      if (p + 1 > top) top = p + 1;
    }
  });
  const n = Math.max(0, top);
  const per = Math.max(1, Math.ceil(n / Math.max(1, max)));
  const cells: AssignCell[] = [];
  for (let from = 0; from < n; from += per) {
    const to = Math.min(n, from + per) - 1;
    const count = new Map<number, number>();
    let free = 0;
    for (let p = from; p <= to; p++) {
      const o = owner.get(p);
      if (o === undefined) free++;
      else count.set(o, (count.get(o) ?? 0) + 1);
    }
    let best: number | null = null;
    for (const [o, c] of count) if (best === null || c > count.get(best)! || (c === count.get(best) && o < best)) best = o;
    cells.push({ from, to, owner: best, free });
  }
  return { cells, per, unassigned: cells.reduce((a, c) => a + c.free, 0) };
}
