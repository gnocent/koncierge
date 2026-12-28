// What the Partitions tab of a topic knows, from the topic, the map of the cluster and the distribution. Pure: no Svelte, no DOM, no clock.
// What is not measured is null, never 0; what stands out is what the server names (`outliers`, `late`), judged nowhere else.
import type { ClusterMap } from '../../../lib/api/home';
import type { DistAxis, DistAxisKey, Distribution, LatePartition, PartitionInfo, TopicDetail } from '../../../lib/api/topics';

export type WeightKey = 'size' | 'produced' | 'read' | 'lag';
export const WEIGHTS: readonly WeightKey[] = ['size', 'produced', 'read', 'lag'];
/** From this many partitions on, a drawing says each one by a square. */
export const MANY = 30;

export interface PartsPartition extends PartitionInfo {
  off: boolean;
  /** Replicas out of the ISR that are not on their way in. */
  behind: number[];
  /** Led by another replica than the preferred one. */
  away: boolean;
  /** Offline only: the replicas still in the ISR or the ELR, which reopen it without loss. */
  last: number[];
  /** One copy (size), msg/s (produced, read), messages (lag); null when not measured. */
  weight: Record<WeightKey, number | null>;
  /** The consumer group at fault, when this partition is read late. */
  late: LatePartition | null;
}

export interface PartsBroker {
  id: number;
  /** Empty when the cluster has no racks. */
  rack: string;
  host: string;
  lost: boolean;
  copies: number[];
  leads: number[];
  /** Its copies that are behind. */
  behind: number[];
}

export interface PartsRack {
  name: string;
  brokers: PartsBroker[];
}

export interface PartsFacts {
  racks: PartsRack[];
  brokers: PartsBroker[];
  partitions: PartsPartition[];
  off: PartsPartition[];
  behind: PartsPartition[];
  away: PartsPartition[];
  moving: PartsPartition[];
  /** All its copies in one rack, while the cluster has several. */
  one: PartsPartition[];
  /** By axis, the partitions that stand out, the heaviest first; none on lag. */
  heavy: Record<WeightKey, PartsPartition[]>;
  /** The median of the partitions by axis, null when not measured. */
  median: Record<WeightKey, number | null>;
  /** Held by too few brokers or racks, or copies or leaders unevenly shared: a rebalance of the topic answers it. */
  unbalanced: boolean;
  /** Those that break the rule of the racks: a rebalance answers them too. */
  broken: PartsPartition[];
  /** The brokers that hold or lead twice their share. */
  heavyBrokers: number[];
  /** The partitions read late, the oldest first; null when not judged (a past date). */
  late: PartsPartition[] | null;
  /** Replicas, those on their way in left out. */
  copies: number;
  many: boolean;
  /** How many partitions lack their size or their rate. */
  unmeasured: number;
  /** The size or the rate is uneven, whether or not a partition is named. */
  skewed: boolean;
  /** By axis: whether it has a value at all, the server's note and the heaviest over the median. */
  axes: Record<WeightKey, { has: boolean; note?: DistAxis['note']; skew: number | null }>;
  /** The equal share of a broker (copies, leaders) and of a rack (copies); null when not given. */
  share: { copies: number | null; leaders: number | null; rack: number | null };
}

/** The greater of its copies and its leaders over an equal share. */
export function overShare(facts: PartsFacts, b: PartsBroker): number {
  const cols = Math.max(1, facts.brokers.length);
  const fair = facts.copies / cols;
  const leads = (facts.partitions.length - facts.off.length) / cols;
  return Math.max(fair ? b.copies.length / fair : 0, leads ? b.leads.length / leads : 0);
}

/** A measured zero is written 0: only a leader that did not answer is unknown. */
export const producersSaid = (n: number | undefined, unknown: string, write: (n: number) => string): string => (n === undefined ? unknown : write(n));

/** The group of the brokers the map does not have: nobody knows their rack. No rack can be named so. */
export const LOST_GROUP = '\0lost';

/** What the log of a partition says: not read is unknown, never empty. */
export const logOf = (p: { leader: number; start?: number; end?: number; open_txn_offset?: number }) => ({
  unread: p.start === undefined || p.end === undefined,
  empty: p.start !== undefined && p.start === p.end,
  openTxn: p.open_txn_offset,
});

export function partsFacts(topic: TopicDetail, map: ClusterMap, dist: Distribution | null): PartsFacts {
  const axis = (key: DistAxisKey) => dist?.axes.find((a) => a.key === key);
  const values = Object.fromEntries(WEIGHTS.map((k) => [k, new Map((axis(k)?.values ?? []).map((v) => [v.id, v.value]))])) as Record<WeightKey, Map<string, number>>;
  const reading = new Map((dist?.late ?? []).map((l) => [l.partition, l]));

  const partitions: PartsPartition[] = (topic.partitions ?? []).map((p) => {
    const off = p.leader < 0;
    return {
      ...p,
      off,
      behind: p.replicas.filter((b) => !p.isr.includes(b) && !p.adding?.includes(b)),
      away: !off && p.preferred !== undefined,
      last: off ? p.replicas.filter((b) => p.isr.includes(b) || p.elr?.includes(b)) : [],
      weight: Object.fromEntries(WEIGHTS.map((k) => [k, values[k].get(String(p.id)) ?? null])) as Record<WeightKey, number | null>,
      late: reading.get(p.id) ?? null,
    };
  });

  const known = new Map<number, PartsBroker>();
  const gone = new Set<number>();
  const broker = (id: number, rack = '', host = '', lost = true) => {
    let b = known.get(id);
    if (!b) known.set(id, (b = { id, rack, host, lost, copies: [], leads: [], behind: [] }));
    return b;
  };
  for (const r of map.racks) for (const m of r.machines) for (const b of m.brokers) broker(b.id, r.name, b.host, b.lost);
  const mapped = new Set(known.keys());
  for (const p of partitions) {
    for (const id of p.replicas) {
      if (!mapped.has(id)) gone.add(id);
      broker(id).copies.push(p.id);
      if (p.behind.includes(id)) broker(id).behind.push(p.id);
    }
    if (!p.off) broker(p.leader).leads.push(p.id);
  }
  const brokers = [...known.values()].sort((a, b) => a.id - b.id);
  const here = brokers.filter((b) => !gone.has(b.id));
  const racks = [...new Set(here.map((b) => b.rack))].sort().map((name) => ({ name, brokers: here.filter((b) => b.rack === name) }));
  if (gone.size) racks.push({ name: LOST_GROUP, brokers: brokers.filter((b) => gone.has(b.id)) });

  const byId = new Map(partitions.map((p) => [String(p.id), p]));
  const named = (key: WeightKey) => (axis(key)?.outliers ?? []).flatMap((id) => byId.get(id) ?? []);
  const measured = (key: WeightKey) => (axis(key) && axis(key)!.note !== 'unmeasured' ? axis(key)!.reference : null);
  const rackNames = racks.filter((r) => r.name && r.name !== LOST_GROUP).length;

  return {
    racks,
    brokers,
    partitions,
    off: partitions.filter((p) => p.off),
    behind: partitions.filter((p) => p.behind.length),
    away: partitions.filter((p) => p.away),
    moving: partitions.filter((p) => p.adding?.length),
    one: rackNames > 1 ? partitions.filter((p) => p.replicas.length > 1 && new Set(p.replicas.map((id) => known.get(id)!.rack)).size === 1) : [],
    heavy: { size: named('size'), produced: named('produced'), read: named('read'), lag: [] },
    median: { size: measured('size'), produced: measured('produced'), read: measured('read'), lag: measured('lag') },
    unbalanced: !!dist?.concentrated || (['leaders_by_broker', 'replicas_by_broker'] as const).some((k) => axis(k)?.level === 'orange'),
    broken: partitions.filter((p) => dist?.rule_broken?.some((r) => r.partition === p.id)),
    heavyBrokers: [...new Set([...(axis('leaders_by_broker')?.outliers ?? []), ...(axis('replicas_by_broker')?.outliers ?? [])].map(Number))].sort((a, b) => a - b),
    late: dist?.late ? partitions.filter((p) => p.late).sort((a, b) => b.late!.behind_ms - a.late!.behind_ms) : null,
    copies: partitions.reduce((n, p) => n + p.replicas.length - (p.adding?.length ?? 0), 0),
    many: partitions.length > MANY,
    unmeasured: partitions.filter((p) => p.weight.size === null || p.weight.produced === null).length,
    skewed: axis('size')?.level === 'orange' || axis('produced')?.level === 'orange',
    axes: Object.fromEntries(WEIGHTS.map((k) => [k, { has: !!values[k].size, note: axis(k)?.note, skew: axis(k)?.skew ?? null }])) as PartsFacts['axes'],
    share: { copies: axis('replicas_by_broker')?.reference ?? null, leaders: axis('leaders_by_broker')?.reference ?? null, rack: axis('replicas_by_rack')?.reference ?? null },
  };
}

/** Why this partition stands out, the axis shown first: its weight over the median of the partitions. Null when it does not. */
export function hotOf(facts: PartsFacts, p: PartsPartition, shown: WeightKey): { key: WeightKey; skew: number } | null {
  const key = [shown, 'produced' as const, 'size' as const, 'read' as const].find((k) => facts.heavy[k].includes(p));
  const [v, m] = key ? [p.weight[key], facts.median[key]] : [null, null];
  return key && v !== null && m ? { key, skew: v / m } : null;
}
