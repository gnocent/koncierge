// The sort of the page read: the order a reading came in, or by date or size. It sorts the messages on screen and nothing else:
// the order of reading stays the default (a sort by offset would say nothing more on a partition, and nothing between partitions).
export type Sort = 'read' | 'date' | 'size';
export const SORTS: Sort[] = ['read', 'date', 'size'];

/** The messages in the order asked: the date oldest first, the size biggest first; ties keep the order of reading. */
export function sorted<T extends { timestamp: number; size?: number }>(items: T[], by: Sort): T[] {
  if (by === 'read') return items;
  const key = (m: T) => (by === 'date' ? m.timestamp : -(m.size ?? 0));
  return items.map((m, i) => [m, i] as const).sort((a, b) => key(a[0]) - key(b[0]) || a[1] - b[1]).map(([m]) => m);
}
