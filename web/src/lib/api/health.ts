// What the Health and History tabs of a broker and of a host read: the pace of the disks, a broker against its neighbours over time, and
// what touched it. An absent or null field is not measured, never 0.
import type { Dated } from './common';
import type { SaturationItem } from './home';
import { get } from './http';

/** A disk of `saturation?all=true`: the steady ones too, and what its last day says. */
export interface DiskItem extends Omit<SaturationItem, 'status'> {
  status: SaturationItem['status'] | 'stable';
  /** The share used at the last reading, 0 to 1, and its date (ms). */
  used?: number;
  used_at?: number;
  /** The share taken in 24 hours, negative when the disk empties. */
  taken_day?: number;
  /** ms: full if the pace of the last 24 hours holds. */
  full_at_day?: number;
  /** ms: the last passage over the limit; with `over_before`, it was not seen. */
  over_since?: number;
  over_before?: boolean;
}

export interface Disks {
  at: number;
  days: number;
  items: DiskItem[];
}

export interface NeighbourColumn {
  own: number | null;
  rack: { min: number; median: number; max: number } | null;
  cluster_median: number | null;
  cluster_sum: number | null;
  /** Brokers there without a value: the sum lacks them, no share is told. */
  cluster_missing?: number;
}

/** GET brokers/{broker}/neighbours, bytes per second; column i starts at from + i * (to - from) / cols (ms). */
export interface Neighbours extends Dated {
  from: number;
  to: number;
  cols: number;
  scope: 'rack' | 'cluster';
  estimated: boolean;
  written: NeighbourColumn[];
  /** Absent when what the broker gives out cannot be known. */
  read?: NeighbourColumn[];
  written_by: { id: number; rack: string; values: (number | null)[] }[];
  uneven_since?: number;
  uneven_before?: boolean;
}

export type ChangeKind = 'stop' | 'joined' | 'config' | 'moved' | 'isr' | 'dirs' | 'disk';

export interface ChangePeer {
  broker: number;
  count: number;
  from: number;
  to: number;
}

/** One thing that touched the broker (ms). `to` absent: still going on. `id` stays from a reading to the next. */
export interface BrokerChange {
  id: string;
  kind: ChangeKind;
  from: number;
  /** It had begun before the window, at a date that is not known: `from` is the start of the window. */
  before?: boolean;
  to?: number;
  down_ms?: number;
  how?: string;
  how_by?: string;
  synced_at?: number;
  led_at?: number;
  led?: { count: number; offline: number; peers?: ChangePeer[] };
  lines?: { key: string; old?: string; new?: string }[];
  /** Who did it: absent for a reader without the right to the journal, or when nothing matches. */
  by?: string;
  /** Someone did it, and this reader may not know who. */
  by_hidden?: boolean;
  received?: number;
  given?: number;
  topics?: number;
  batches?: number;
  /** The size of today of the partitions received. */
  bytes?: number;
  job?: number;
  peers?: ChangePeer[];
  partitions_max?: number;
  /** The id of the stop that covers it; absent: the cause is not known. */
  cause?: string;
  dir?: string;
  offline?: boolean;
  limit?: number;
}

export interface NeighbourChange {
  kind: ChangeKind;
  from: number;
  to?: number;
  count?: number;
}

/** GET brokers/{broker}/changes. */
export interface BrokerChanges extends Dated {
  changes: BrokerChange[];
  total: number;
  counts: Partial<Record<ChangeKind, number>>;
  window: { replicas_delta?: number; disk_delta?: number; isr_max?: number };
  neighbours?: { broker: number; same_machine: boolean; same_rack: boolean; changes: NeighbourChange[] }[];
  groups?: { count: number; from: number; to?: number };
  /** Before this date only stops, settings and disk are known. */
  reach_from?: number;
  /** The reading stopped at its bound: the counts are "at least". */
  partial?: boolean;
  pending_from?: number;
}

const path = (c: string) => `/clusters/${encodeURIComponent(c)}`;

export const healthApi = {
  disks: (c: string, s?: AbortSignal) => get<Disks>(`${path(c)}/saturation`, { all: true }, s),
  neighbours: (c: string, id: number, p: { at?: number; from?: number; to?: number; cols?: number }, s?: AbortSignal) =>
    get<Neighbours>(`${path(c)}/brokers/${id}/neighbours`, p, s),
  changes: (c: string, id: number, p: { at?: number; from?: number; to?: number }, s?: AbortSignal) =>
    get<BrokerChanges>(`${path(c)}/brokers/${id}/changes`, p, s),
};
