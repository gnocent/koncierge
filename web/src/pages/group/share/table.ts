// The table of a share group: a line a partition, the oldest first then the most loaded; at a date long past, a line a topic. Pure: no
// Svelte, no DOM. A figure that is not measured stays null. Ages are in seconds.
import type { GroupDetail } from '../../../lib/api/groups';
import { partitionKey } from '../../../lib/groupChoice.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';

export type Sort = 'partition' | 'lag' | 'age' | 'produced';
/** How many lines are written before « Tout afficher ». */
export const SHOWN = 40;

export interface ShareLine {
  key: string;
  topic: string;
  partition: number | null;
  lag: number | null;
  age: number | null;
  open: boolean;
  produced: number | null;
  start: number | null;
  end: number | null;
  leader: number | null;
  rack: string | null;
  /** The ids of the members that may read it. */
  readers: string[];
}

const names = new Intl.Collator(undefined, { numeric: true }).compare;

/** The coordinator does not answer and no member is read: « nobody » cannot be said. */
export const membersUnknown = (group: GroupDetail): boolean => !!group.coord_lost && !group.group.members?.length;

export function shareTable(model: GroupModel, group: GroupDetail, sort: Sort, down: boolean): ShareLine[] {
  const starts = new Map((group.positions ?? []).map((p) => [partitionKey(p.topic, p.partition), p.start_offset ?? null]));
  const readers = (topic: string, partition: number | null) =>
    (group.group.members ?? []).filter((m) => (partition === null ? !!m.assigned?.[topic]?.length : !!m.assigned?.[topic]?.includes(partition))).map((m) => m.id);
  const lines: ShareLine[] = model.rows.length
    ? model.rows.map((r) => ({
      key: partitionKey(r.topic, r.partition), topic: r.topic, partition: r.partition, lag: r.lag, age: r.behind, open: r.open, produced: r.produced,
      start: starts.get(partitionKey(r.topic, r.partition)) ?? null, end: r.end, leader: r.leader, rack: r.rack, readers: readers(r.topic, r.partition),
    }))
    : (group.topics ?? []).map((t) => ({
      key: t.topic, topic: t.topic, partition: null, lag: t.lag_unreadable ? null : t.lag, age: t.behind === undefined ? null : t.behind / 1000, open: false,
      produced: null, start: null, end: null, leader: null, rack: null, readers: readers(t.topic, null),
    }));
  const by = (a: ShareLine, b: ShareLine) => names(a.topic, b.topic) || (a.partition ?? 0) - (b.partition ?? 0);
  return lines.sort((a, b) => {
    if (sort === 'partition') return down ? -by(a, b) : by(a, b);
    // The unknown last, whatever the direction.
    const x = a[sort], y = b[sort];
    const first = x === null || y === null ? (x === y ? 0 : x === null ? 1 : -1) : down ? y - x : x - y;
    return first || (b.lag ?? -1) - (a.lag ?? -1) || by(a, b);
  });
}
