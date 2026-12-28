// Types and calls of the domain "common" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { get } from './http';
import type { GroupType, VerdictName } from './groups';

/** A search hit (header search box). */
export interface Hit {
  cluster: string;
  kind: 'broker' | 'machine' | 'topic' | 'group' | 'schema';
  /** A schema: the subject. */
  value: string;
  label?: string;
  /** Kind schema: the last version of the subject, and the identifier asked for. */
  version?: number;
  schema_id?: number;
}

/** Answers about a date carry it, with `live` for the latest reading. */
export interface Dated {
  at: number;
  live: boolean;
  /** A list at a past date: when the reading it shows was taken, ms (not the minute asked). Absent live. */
  read_at?: number;
}

export interface Page<T> extends Dated {
  total: number;
  offset: number;
  items: T[] | null;
}

/** The mark "critical" of a topic or a group, as the server keeps it (`critical` false and nothing else once removed). */
export interface CriticalMark {
  kind: 'topic' | 'group';
  name: string;
  critical: boolean;
  author?: string;
  updated?: number;
  orphan?: boolean;
}

export interface ListQuery {
  q?: string;
  family?: string;
  /** A team's name, or `-` for what no team owns. */
  team?: string;
  /** A tag of the catalogue. */
  tag?: string;
  /** Topics: ok, under_replicated, under_min_isr or offline. Groups and families: ok, warn or bad. */
  health?: string;
  /** Topics: `any` for those a group reads, `none` for those no group reads. */
  readers?: string;
  /** Groups: their state in Kafka (Stable, Empty...). Topics: codes of TopicState, separated by commas. */
  state?: string;
  /** Groups: how they are coordinated; `manual` assign their partitions themselves. */
  coordination?: 'manual' | 'coordinated';
  /** Groups: whether they run. A coordinated group runs when it has members, a manual one when its commits say so. */
  activity?: 'active' | 'inactive' | 'unknown';
  /** Groups: those that have this verdict. */
  verdict?: VerdictName;
  /** Topics: those an operator marked critical. */
  critical?: boolean;
  /** Groups: those that read this topic. */
  topic?: string;
  /** Topics: those of this consumer group. */
  group?: string;
  /** Topics: those with a replica on one of these brokers, identifiers separated by commas. */
  broker?: string;
  /** Groups: their type in Kafka. */
  type?: GroupType;
  min_bytes?: number;
  /** Messages behind: the lag of the readers added up for a topic. */
  min_lag?: number;
  min_partitions?: number;
  /** Topics, live: those under or over partitioned, concentrated, or breaking the rule of the racks (`rule`). */
  split?: 'under' | 'over' | 'concentrated' | 'rule';
  /** Topics: those that no group read for longer than that (a topic no group reads is left out). */
  read_idle?: '24h' | '7d' | '15d';
  /** Topics: messages of at least that many bytes on average (a topic whose mean size is unknown is left out). */
  min_mean_size?: number;
  /** Topics: user (the default), kafka, streams, connect, other or all; the same name serves the groups, with values of its own. */
  nature?: string;
  sort?: string;
  desc?: boolean;
  limit: number;
  offset: number;
  at?: number;
}

export const commonApi = {
  search: (q: string, cluster?: string, s?: AbortSignal) => get<{ items: Hit[] | null }>('/search', { q, cluster }, s).then((r) => r.items ?? []),
};
