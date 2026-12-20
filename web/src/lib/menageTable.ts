// The table of the cleanup screen (0.50), pure: the same candidates as the map and the timeline, one line each, sorted on a heading.
import type { Menage, Picked } from './menage.ts';
import { candidateRows, startOf } from './menageFrieze.ts';

export type MenageColumn = 'name' | 'reason' | 'since' | 'partitions' | 'size';

/** The candidates in the order of the screen (topics, then groups) until a column is chosen. */
export function sortMenage(m: Menage, col: MenageColumn | null, dir: 1 | -1, reasonText: (r: Picked['reason']) => string = (r) => r): Picked[] {
  const rows = candidateRows(m);
  if (!col) return rows;
  // What is not known (no date, no size, a group's size) is last whatever the direction.
  const num = (r: Picked): number | undefined => (col === 'since' ? startOf(m, r) : col === 'partitions' ? r.partitions : col === 'size' ? r.bytes : undefined);
  return rows.sort((a, b) => {
    if (col === 'name') return dir * a.name.localeCompare(b.name);
    if (col === 'reason') return dir * reasonText(a.reason).localeCompare(reasonText(b.reason)) || a.name.localeCompare(b.name);
    const [x, y] = [num(a), num(b)];
    if (x === undefined || y === undefined) return x === y ? a.name.localeCompare(b.name) : x === undefined ? 1 : -1;
    return dir * (x - y) || a.name.localeCompare(b.name);
  });
}
