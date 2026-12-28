// What the tab Replicas of a broker computes from the answer: the lines that the search keeps, their sums and their order. Without a
// search the screen shows the sums of the server. Pure.
import type { BrokerReplicas, ReplicaRow, ReplicaSummary, ReplicaTopic } from '../../../lib/api/home';
import type { Axis, Lu } from './address';

/** Past this many topics the screen tells the families rather than the topics. */
export const CROWD = 24;
export const isCrowd = (topics: number): boolean => topics > CROWD;

/** A partition answers by its topic and number (`orders/3`, `p3`), or by a broker that shares it (`9`, `br 9`, `broker 9`). */
function matcher(q: string): (topic: string, id: number, r?: ReplicaRow) => boolean {
  const term = q.trim().toLowerCase();
  const broker = /^(?:(?:broker|br\.?)\s*)?(\d+)$/.exec(term);
  const n = broker ? Number(broker[1]) : undefined;
  return (topic, id, r) =>
    `${topic}/${id}`.toLowerCase().includes(term) || term === `p${id}` || (n !== undefined && !!r && (r.leader === n || r.others.includes(n)));
}

/** The topics with the replicas and the partitions gone that the search keeps; all of them without a search. */
export function filterTopics(topics: ReplicaTopic[], q: string): ReplicaTopic[] {
  if (!q.trim()) return topics;
  const match = matcher(q);
  return topics.flatMap((t) => {
    const replicas = t.replicas.filter((r) => match(t.topic, r.id, r));
    const gone = t.gone?.filter((p) => match(t.topic, p));
    return replicas.length || gone?.length ? [{ ...t, replicas, gone }] : [];
  });
}

/** The sum of the known values, absent when none is. */
function total(rows: ReplicaRow[], of: (r: ReplicaRow) => number | undefined): number | undefined {
  let out: number | undefined;
  for (const r of rows) {
    const v = of(r);
    if (v !== undefined) out = (out ?? 0) + v;
  }
  return out;
}

/** The weight of the replicas: zero is not said of them while one is not measured. */
function weight(rows: ReplicaRow[]): number | undefined {
  const out = total(rows, (r) => r.size);
  return out === 0 && rows.some((r) => r.size === undefined) ? undefined : out;
}

/** What the broker holds, when every replica of it is measured: no part of a floor is said. */
export const wholeBytes = (s: Pick<ReplicaSummary, 'bytes' | 'bytes_unknown'>): number | undefined => (s.bytes_unknown ? undefined : s.bytes);

/** A replica that the sum of the axis should count is not measured: only a leader is summed for what is produced, and what arrived has no growth. */
export const partialOf = (rows: ReplicaRow[], axis: 'size' | 'growth' | 'produced'): boolean =>
  rows.some((r) => (axis === 'size' ? r.size === undefined : axis === 'growth' ? r.growth === undefined && r.change !== 'arrived' : r.role === 'leader' && r.rate === undefined));

/** A sum as it is said: a floor when it misses a replica; a growth or a zero of that kind is not a figure at all (undefined). */
export const sumSaid = (v: number | undefined, partial: boolean, axis: 'size' | 'growth' | 'produced', say: (n: number) => string): string | undefined =>
  v === undefined || (partial && (v === 0 || axis === 'growth')) ? undefined : `${partial ? '≥ ' : ''}${say(v)}`;

/** What a broker gone leaves to copy again: a floor when a size is missing. */
export const toCopyOf = (s: ReplicaSummary, say: (n: number) => string): string | undefined => sumSaid(s.bytes, !!s.bytes_unknown, 'size', say);

/** The summary of the server, made again over the lines kept. */
export function sumsOf(topics: ReplicaTopic[]): ReplicaSummary {
  const all = topics.flatMap((t) => t.replicas);
  const count = (test: (r: ReplicaRow) => boolean | undefined) => all.filter(test).length;
  const late = all.filter((r) => r.role === 'out_of_isr');
  const out: ReplicaSummary = {
    replicas: all.length,
    topics: topics.filter((t) => t.replicas.length).length,
    moving: count((r) => r.moving),
    bytes_unknown: count((r) => r.size === undefined),
    bytes: weight(all),
    // What arrived is not growth; what left has no size here.
    growth: total(all, (r) => (r.change === 'arrived' ? undefined : r.growth)),
    arrived_bytes: total(all, (r) => (r.change === 'arrived' ? r.size : undefined)),
    rate: total(all, (r) => (r.role === 'leader' ? r.rate : undefined)),
    closed: count((r) => r.after === 'closed'),
    offline: count((r) => r.after === 'offline'),
    closed_now: count((r) => r.after === 'closed' && r.was === r.after),
    offline_now: count((r) => r.after === 'offline' && r.was === r.after),
    stays: count((r) => !r.after),
  };
  // A partition that stays led under an unread min.insync.replicas: nothing says it stays writable.
  const unread = topics.filter((t) => t.min_isr === undefined).flatMap((t) => t.replicas).filter((r) => !r.after).length;
  if (unread) {
    out.min_unread = unread;
    out.stays -= unread;
  }
  const undated = late.filter((r) => r.out_since === undefined).length;
  if (undated) out.late_undated = undated;
  // Without roles (a broker gone whose past is not found) nothing is said of them.
  if (all.every((r) => r.role)) {
    out.leaders = count((r) => r.role === 'leader');
    out.copies = all.length - out.leaders;
    out.late = late.length;
  }
  const since = late.flatMap((r) => (r.out_since === undefined ? [] : [r.out_since]));
  if (since.length) out.late_since = Math.min(...since);
  const sources = new Set(late.map((r) => r.leader));
  if (sources.size === 1) out.late_source = late[0].leader;
  const keep = new Map<number, number>();
  for (const b of late.flatMap((r) => r.keep ?? [])) keep.set(b, (keep.get(b) ?? 0) + 1);
  if (keep.size) out.keep = [...keep.keys()].sort((a, b) => keep.get(b)! - keep.get(a)! || a - b);
  return out;
}

/** When the first late copy left the ISR; unsaid when one of them has no date: it may be older. */
export const allSince = (late: ReplicaRow[]): number | undefined => (late.length && late.every((r) => r.out_since !== undefined) ? Math.min(...late.map((r) => r.out_since!)) : undefined);

/** A topic as one line: what the broker holds of it, with its sums. */
export interface TopicLine {
  topic: ReplicaTopic;
  late: number;
  size?: number;
  growth?: number;
  produced?: number;
}

export const lineOf = (topic: ReplicaTopic): TopicLine => ({
  topic,
  late: topic.replicas.filter((r) => r.role === 'out_of_isr').length,
  size: weight(topic.replicas),
  growth: total(topic.replicas, (r) => r.growth),
  produced: total(topic.replicas, (r) => (r.role === 'leader' ? r.rate : undefined)),
});

/** The topics with copies out of the ISR first, then by the measure of the axis (a fall counts as much as a rise), then by their replicas. */
export const order = (lines: TopicLine[], axis: Axis): TopicLine[] =>
  [...lines].sort(
    (a, b) =>
      b.late - a.late ||
      Math.abs(b[axis] ?? 0) - Math.abs(a[axis] ?? 0) ||
      b.topic.replicas.length - a.topic.replicas.length ||
      a.topic.topic.localeCompare(b.topic.topic),
  );

/** The family that a crowd shows topic by topic: the one chosen, or the one of the topic or partition chosen. */
export function openFamily(lu: Lu | null, topics: ReplicaTopic[]): string | null {
  if (!lu || lu.kind === 'broker') return null;
  if (lu.kind === 'family') return lu.name;
  const name = lu.kind === 'partition' ? lu.topic : lu.name;
  return topics.find((t) => t.topic === name)?.family ?? null;
}

/** The exported lines: a partition each, with the part of its topic in what the broker holds; absent when a size of the two is not measured. */
export function exportRows(shown: ReplicaTopic[], data: Pick<BrokerReplicas, 'estimated' | 'summary'>) {
  const total = wholeBytes(data.summary);
  return shown.flatMap((x) => {
    const size = x.replicas.every((r) => r.size !== undefined) ? x.replicas.reduce((n, r) => n + r.size!, 0) : undefined;
    const share = total && size !== undefined ? (size / total) * 100 : undefined;
    return x.replicas.map((r) => ({ topic: x.topic, partition: r.id, role: r.role, leader: r.leader, bytes: r.size, growth_bytes: r.growth, rate: r.rate, share_percent: share, estimated: data.estimated }));
  });
}
