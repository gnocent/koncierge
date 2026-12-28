// The History tab of a topic, one line a partition: what each was written, the changed and the heaviest ones when they do not all fit.
import type { PartitionInfo, TopicTimeline } from '../../../lib/api/topics.ts';
import { lastOf, total, type Cells, type Change } from './facts.ts';

export interface PartLine { id: number; leader: number | null; cells: Cells }
export interface PartsRead {
  /** Unix ms of the first column, and of the end of the last. */
  from: number;
  end: number;
  lines: PartLine[];
  /** The partitions that do not fit, as one; null when all do. */
  rest: { n: number; cells: Cells } | null;
}

/** `fit`: how many lines the band holds, the one of the rest included. */
export function partLines(timeline: TopicTimeline, partitions: Pick<PartitionInfo, 'id' | 'leader'>[], changes: Change[], fit: number): PartsRead {
  const leaders = new Map(partitions.map((p) => [p.id, p.leader]));
  const n = Math.max(0, ...timeline.items.map((i) => i.produced.length));
  const all = timeline.items
    .map((i): PartLine => ({ id: i.partition, leader: leaders.get(i.partition) ?? null, cells: i.produced.map((v) => (v < 0 ? null : v / timeline.step)) }))
    .sort((a, b) => a.id - b.id);
  const span = { from: timeline.from, end: timeline.from + n * timeline.step * 1000 };
  if (all.length <= fit) return { ...span, lines: all, rest: null };
  const changed = new Set(changes.flatMap((c) => (c.kind === 'leaders' ? [...c.moved.map((m) => m.id), ...c.shrunk] : [])));
  const ranked = [...all].sort((a, b) => Number(changed.has(b.id)) - Number(changed.has(a.id)) || (lastOf(b.cells) ?? 0) - (lastOf(a.cells) ?? 0) || a.id - b.id);
  const rest = ranked.slice(Math.max(1, fit - 1));
  return { ...span, lines: ranked.slice(0, Math.max(1, fit - 1)), rest: { n: rest.length, cells: total(rest.map((p) => p.cells), n) } };
}

/** The partition a typed number names, among those of the topic; null when it names none. */
export function partitionAsked(text: string, partitions: Pick<PartitionInfo, 'id'>[]): number | null {
  const n = /^\s*p?(\d+)\s*$/i.exec(text)?.[1];
  return n !== undefined && partitions.some((p) => p.id === Number(n)) ? Number(n) : null;
}
