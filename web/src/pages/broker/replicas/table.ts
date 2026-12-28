// The lines of the Table of the replicas of a broker: a topic (a family in a crowd), and under an open topic its partitions. Pure.
import type { ReplicaRow, ReplicaTopic } from '../../../lib/api/home';
import { sumsOf, partialOf } from './facts.ts';

export interface Stop {
  /** `unread`: it stays led, but min.insync.replicas is not read, so nothing says it stays writable. */
  kind: 'offline' | 'closed' | 'unread' | 'stays' | 'none';
  /** Partitions offline or read only; else the fewest copies left. */
  n: number;
}

export interface TableLine {
  key: string;
  /** `unchanged`: the fold of what did not change since the date compared to. */
  kind: 'family' | 'topic' | 'partition' | 'unchanged';
  /** Family or topic; the topic of a partition. */
  name: string;
  partition?: number;
  open?: boolean;
  topics?: number;
  replicas?: number;
  leaders?: number;
  late: number;
  /** How many other brokers share what the line holds. */
  brokers?: number;
  others?: number[];
  copy?: boolean;
  source?: number;
  role?: ReplicaRow['role'];
  size?: number;
  growth?: number;
  /** Of a partition, what changed since the date compared to; `gone` is held no longer. */
  change?: 'arrived' | 'led' | 'gone';
  /** Of a family or a topic, the partitions that changed. */
  changes?: { arrived: number; led: number; gone: number };
  /** Of a copy, the production of its partition: shown apart and summed nowhere. */
  rate?: number;
  /** Of a family or a topic, the sums that miss a replica. */
  partial?: { size: boolean; growth: boolean; produced: boolean };
  apart?: boolean;
  stop: Stop;
}

function stopOf(rows: ReplicaRow[], unread: boolean): Stop {
  if (!rows.length) return { kind: 'none', n: 0 };
  for (const kind of ['offline', 'closed'] as const) {
    const n = rows.filter((r) => r.after === kind).length;
    if (n) return { kind, n };
  }
  return { kind: unread ? 'unread' : 'stays', n: Math.min(...rows.map((r) => r.left)) };
}

function groupLine(kind: 'family' | 'topic', name: string, held: ReplicaTopic[]): TableLine {
  const s = sumsOf(held);
  const rows = held.flatMap((t) => t.replicas);
  return {
    key: `${kind}:${name}`,
    kind,
    name,
    topics: held.length,
    replicas: s.replicas,
    leaders: s.leaders,
    late: s.late ?? 0,
    brokers: new Set(rows.flatMap((r) => r.others)).size,
    size: s.bytes,
    growth: s.growth,
    rate: s.rate,
    partial: { size: partialOf(rows, 'size'), growth: partialOf(rows, 'growth'), produced: partialOf(rows, 'produced') },
    stop: stopOf(rows, held.some((t) => t.min_isr === undefined)),
    changes: {
      arrived: rows.filter((r) => r.change === 'arrived').length,
      led: rows.filter((r) => r.change === 'led').length,
      gone: held.reduce((n, t) => n + (t.gone?.length ?? 0), 0),
    },
  };
}

const partitionLine = (t: ReplicaTopic, r: ReplicaRow): TableLine => ({
  key: `partition:${t.topic}/${r.id}`,
  kind: 'partition',
  name: t.topic,
  partition: r.id,
  late: r.role === 'out_of_isr' ? 1 : 0,
  others: r.others,
  copy: r.role !== undefined && r.role !== 'leader',
  source: r.leader,
  role: r.role,
  size: r.size,
  growth: r.growth,
  change: r.change,
  rate: r.rate,
  apart: r.apart?.includes('size'),
  stop: stopOf([r], t.min_isr === undefined),
});

/** A partition gone: held at the date compared to, and no longer. */
const goneLine = (topic: string, partition: number): TableLine => ({ key: `partition:${topic}/${partition}`, kind: 'partition', name: topic, partition, late: 0, change: 'gone', stop: { kind: 'none', n: 0 } });

/** Same leader, same size, nothing wrong: what a comparison may fold away. A size not measured says nothing. */
const same = (r: ReplicaRow) => !r.change && r.growth === 0 && !r.after && r.role !== 'out_of_isr' && r.role !== 'adding';

const RANK = { offline: 0, closed: 1, unread: 2, stays: 3, none: 4 } as const;

/** The value a column sorts on; unknown ones come last whatever the direction. */
function valueOf(l: TableLine, sort: string): number | undefined {
  if (sort === 'name') return l.partition;
  if (sort === 'stop') return -(RANK[l.stop.kind] * 1000 + l.stop.n);
  if (sort === 'growth') return l.growth === undefined ? undefined : Math.abs(l.growth);
  if (sort === 'gap') return l.changes ? l.changes.arrived + l.changes.led + l.changes.gone : l.change ? 1 : 0;
  return sort === 'replicas' ? l.replicas : sort === 'leaders' ? l.leaders : sort === 'rate' ? l.rate : l.size;
}

function sorted(lines: TableLine[], sort: string, down: boolean): TableLine[] {
  const way = down ? -1 : 1;
  return [...lines].sort((a, b) => {
    const x = valueOf(a, sort), y = valueOf(b, sort);
    if (x !== y) return x === undefined ? 1 : y === undefined ? -1 : (x - y) * way;
    return (sort === 'name' ? way : 1) * a.name.localeCompare(b.name) || (a.partition ?? 0) - (b.partition ?? 0);
  });
}

/** The fold of the unchanged lines, with the number of their replicas; open, they follow it. */
function folded(name: string, lines: TableLine[], n: number, unfolded: boolean): TableLine[] {
  if (!n) return [];
  const fold: TableLine = { key: `unchanged:${name}`, kind: 'unchanged', name, replicas: n, open: unfolded, late: 0, stop: { kind: 'none', n: 0 } };
  return unfolded ? [fold, ...lines] : [fold];
}

/** `fold`: under a comparison, what did not change is kept aside; `unfolded` names the folds opened (a topic, or '' for the lines of the table). */
export function tableLines(
  topics: ReplicaTopic[],
  o: { sort: string; down: boolean; open: ReadonlySet<string>; families: boolean; compare?: boolean; fold?: boolean; unfolded?: ReadonlySet<string> },
): TableLine[] {
  const still = (held: ReplicaTopic[]) => !!o.fold && held.every((t) => !t.gone?.length && t.replicas.every(same));
  // Without a comparison, a topic whose replicas all left has no line here.
  const kept = topics.filter((t) => t.replicas.length || (o.compare && t.gone?.length));
  const groups = new Map<string, ReplicaTopic[]>();
  for (const t of kept) {
    const name = o.families ? t.family : t.topic;
    groups.set(name, [...(groups.get(name) ?? []), t]);
  }
  const lines = sorted([...groups].map(([name, held]) => groupLine(o.families ? 'family' : 'topic', name, held)), o.sort, o.down);
  const unfold = (line: TableLine): TableLine[] => {
    if (o.families || !o.open.has(line.name)) return [line];
    const t = groups.get(line.name)![0];
    const rows = [...t.replicas.map((r) => partitionLine(t, r)), ...(o.compare ? (t.gone ?? []).map((p) => goneLine(t.topic, p)) : [])];
    const quiet = new Set(o.fold ? t.replicas.filter(same).map((r) => r.id) : []);
    const aside = sorted(rows.filter((l) => quiet.has(l.partition!)), o.sort, o.down);
    return [{ ...line, open: true }, ...sorted(rows.filter((l) => !quiet.has(l.partition!)), o.sort, o.down), ...folded(line.name, aside, aside.length, !!o.unfolded?.has(line.name))];
  };
  const quiet = lines.filter((l) => still(groups.get(l.name)!));
  return [
    ...lines.filter((l) => !quiet.includes(l)).flatMap(unfold),
    ...folded('', quiet.flatMap(unfold), quiet.reduce((n, l) => n + l.replicas!, 0), !!o.unfolded?.has('')),
  ];
}
