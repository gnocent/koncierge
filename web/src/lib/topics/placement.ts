// v34 D3 c1: the placement of a topic, pure: one row per partition, one cell per replica under the rack of its broker, the track of
// its log and its facts. What the grid of the Partitions pane draws; no DOM, no clock. The rule of the racks is the server's
// (`rule` of the partition, read live): it is carried over, not computed again.
import type { ClusterMap, PartitionInfo } from '../api';

export type CellRole = 'leader' | 'follower' | 'out_of_isr' | 'adding' | 'elr';

/** One replica of a partition on a broker. */
export interface PlacementCell {
  broker: number;
  machine: string;
  role: CellRole;
  /** The first of the replicas: the one the leadership returns to. */
  preferred: boolean;
  inIsr: boolean;
  elr: boolean;
  /** The broker is absent from the cluster while the replica still names it. */
  lost: boolean;
}

/** A column of the grid: a rack and the brokers of it that hold the topic. */
export interface PlacementColumn {
  /** Stable key: the rack of the map by its name (`''` for a cluster without racks), the brokers unknown to the map apart. */
  key: string;
  rack: string;
  lost: boolean;
  /** The brokers the replicas name while the map does not know them: they close the grid under their own column. */
  unknown: boolean;
  brokers: { id: number; machine: string; machineLost: boolean; lost: boolean; copies: number }[];
}

/** The log of a partition: where it starts and ends; `unknown` when the offsets were not read, `empty` when it holds nothing. */
export interface LogTrack {
  state: 'unknown' | 'empty' | 'filled';
  start?: number;
  end?: number;
  messages: number;
}

export interface PlacementFacts {
  noLeader: boolean;
  /** The preferred replica when the leader is not it. */
  leaderMoved: number | null;
  underReplicated: boolean;
  adding: number;
  elr: number;
  /** Why the partition breaks the rule of the racks. */
  rule: 'rack' | 'host' | 'lost' | null;
  /** Where the oldest open transaction began. */
  openTransaction: number | null;
  producers: number | null;
}

export interface PlacementRow {
  id: number;
  cells: PlacementCell[];
  /** The cells by rack name. */
  byRack: Record<string, PlacementCell[]>;
  log: LogTrack;
  size: number | null;
  facts: PlacementFacts;
}

export interface Placement {
  columns: PlacementColumn[];
  rows: PlacementRow[];
  /** The partitions that break the rule of the racks. */
  ruleBroken: number;
}

export function roleOf(p: PartitionInfo, broker: number): CellRole {
  if (broker === p.leader) return 'leader';
  if (p.isr.includes(broker)) return 'follower';
  if (p.adding?.includes(broker)) return 'adding';
  if (p.elr?.includes(broker)) return 'elr';
  return 'out_of_isr';
}

export function logOf(p: PartitionInfo): LogTrack {
  if (p.start === undefined || p.end === undefined) return { state: 'unknown', messages: 0 };
  const messages = Math.max(0, p.end - p.start);
  return { state: messages === 0 ? 'empty' : 'filled', start: p.start, end: p.end, messages };
}

/** The rack of each broker the map knows; brokers it does not know (absent from the cluster) go under the rack `''`, marked lost. */
export function placement(partitions: PartitionInfo[], map: ClusterMap | null | undefined): Placement {
  const known = new Map<number, { rack: string; machine: string; lost: boolean }>();
  for (const r of map?.racks ?? []) for (const m of r.machines) for (const b of m.brokers) known.set(b.id, { rack: r.name, machine: m.name, lost: b.lost });
  const where = (id: number) => known.get(id) ?? { rack: '', machine: '', lost: true };

  const copies = new Map<number, number>();
  for (const p of partitions) for (const r of p.replicas) copies.set(r, (copies.get(r) ?? 0) + 1);

  // The columns follow the order of the map and keep every broker of the cluster, those without a copy too (they say where the topic is not); the brokers outside it close the grid.
  const columns: PlacementColumn[] = [];
  const column = (rack: string, lost: boolean, unknown = false) => {
    const key = unknown ? '!unknown' : `r:${rack}`;
    let c = columns.find((x) => x.key === key);
    if (!c) columns.push((c = { key, rack, lost, unknown, brokers: [] }));
    return c;
  };
  for (const r of map?.racks ?? []) {
    const brokers = r.machines.flatMap((m) => m.brokers.map((b) => ({ id: b.id, machine: m.name, machineLost: m.lost, lost: b.lost, copies: copies.get(b.id) ?? 0 })));
    if (brokers.length) column(r.name, r.lost).brokers.push(...brokers);
  }
  for (const id of [...copies.keys()].sort((a, b) => a - b)) {
    if (!known.has(id)) column('', true, true).brokers.push({ id, machine: '', machineLost: false, lost: true, copies: copies.get(id) ?? 0 });
  }

  const rows = [...partitions]
    .sort((a, b) => a.id - b.id)
    .map((p): PlacementRow => {
      const cells = p.replicas.map((b): PlacementCell => {
        const w = where(b);
        return { broker: b, machine: w.machine, role: roleOf(p, b), preferred: b === p.replicas[0], inIsr: p.isr.includes(b), elr: !!p.elr?.includes(b), lost: w.lost };
      });
      const byRack: Record<string, PlacementCell[]> = {};
      for (const c of cells) (byRack[where(c.broker).rack] ??= []).push(c);
      return {
        id: p.id,
        cells,
        byRack,
        log: logOf(p),
        size: p.size ?? null,
        facts: {
          noLeader: p.leader < 0,
          leaderMoved: p.preferred ?? null,
          underReplicated: p.isr.length < p.replicas.length,
          adding: p.adding?.length ?? 0,
          elr: p.elr?.length ?? 0,
          rule: p.rule ?? null,
          openTransaction: p.open_txn_offset ?? null,
          producers: p.producers ?? null,
        },
      };
    });
  return { columns, rows, ruleBroken: rows.filter((r) => r.facts.rule !== null).length };
}
