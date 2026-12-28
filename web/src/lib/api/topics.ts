// Types and calls of the domain "topics" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, put } from './http';
import type { CriticalMark, Dated, ListQuery, Page } from './common';
import type { FlowState, TopicUsual } from './flow';
import type { ObjectLevel } from './home';
import type { Behind, CatchUp, ManualJudgement, RetentionLeft } from './groups';
import type { Judged } from './advice.ts';
import type { TopicStateCode } from '../topicState.ts';

/** A partition as the captures saw it from `from` to `to`. */
export interface PartitionState {
  from: number;
  to?: number;
  leader: number;
  replicas: number[];
  isr: number[];
  offline?: number[];
  adding?: number[];
  removing?: number[];
}

/** The states of one partition over a period, oldest first. */
export interface PartitionStates {
  partition: number;
  states: PartitionState[];
}

/** A group that reads a topic, and how it reads it. */
export interface TopicReader extends ManualJudgement {
  group: string;
  /** In Kafka; health is what it means for this topic. */
  state: string;
  health?: FlowState;
  members: number;
  /** What it reads of the topic, in msg/s. */
  rate: number;
  lag?: number;
  /** The lag over the speed of reading, in seconds: the delay the state rests on, no catch-up (see `catchup`). */
  delay?: number;
  catchup?: CatchUp;
  /** The true delay, bounded, live only. */
  behind?: Behind;
  growing?: boolean;
  lost?: boolean;
  /** A share group: why its lag on the topic was not read (`lag` is then absent). */
  lag_unreadable?: string;
  /** The retention has caught up with it or is about to; absent otherwise. */
  retention_risk?: boolean;
  /** `rate` is 0 for want of a measure. */
  rate_unknown?: boolean;
  /** When its position on this topic last moved, Unix ms; live only, absent when not seen. */
  last_advance?: number;
}

/** Where a reader stands, a partition each, in the order of `TopicReaders.partitions`; with `bands`, a band each, oldest first. */
export interface ReaderPositions {
  /** Age of the oldest unread, s: 0 nothing to read; null not known. */
  age_s: (number | null)[];
  /** Messages; absent with `bands`. */
  lag?: (number | null)[];
  /** Messages the retention deleted unread; absent when none, or when the start of the log was not read. */
  lost?: (number | null)[];
  /** The partitions whose age is a least one only. */
  open?: number[];
  /** The partitions whose position is past the end of the log: their lag of 0 is not « up to date ». */
  past_end?: number[];
}

/** Why the positions of a reader are not given. */
export type NoPositions = 'cut' | 'lag_unread' | 'not_kept' | 'past_cut' | 'none';

/** A reader with its positions (`?positions=1`). */
export interface TopicReaderPlace extends TopicReader {
  type?: 'share';
  /** `rate` is 0 for want of a measure. */
  rate_unknown?: boolean;
  /** Distinct machines of the members. */
  hosts?: number;
  team?: string;
  /** How many other topics it reads. */
  other_topics?: number;
  /** How many partitions have unread messages that nothing dates. */
  undated?: number;
  /** The oldest age minus the youngest, ms. */
  gap_ms?: number;
  /** Absent: not known, never 0. */
  lost_messages?: number;
  retention_left?: RetentionLeft;
  positions?: ReaderPositions;
  no_positions?: NoPositions;
  /** The partitions that make most of the delay, the worst ones named. */
  far?: { partition: number; age_ms: number; lag: number }[];
  far_total?: number;
}

/** The readers of a topic and where each stands, in the order of the screen. */
export interface TopicReaders {
  at: number;
  live: boolean;
  /** msg/s; absent: not measured. */
  produced?: number;
  /** The oldest reader minus the youngest, share groups apart, ms. */
  spread_ms?: number;
  /** How many readers are not measured, left out of `spread_ms`. */
  undated_readers?: number;
  /** Past 64 partitions, absent: `bands` says how many the lists hold. */
  partitions?: number[];
  bands?: number;
  items: TopicReaderPlace[] | null;
}

/** The worst reader of a topic, the living ones first. */
export interface WorstReader {
  group: string;
  /** Age of its oldest unread message, in seconds; 0 without lag, absent when not known. */
  age_s?: number;
  lag: number;
  /** Nobody reads in this group. */
  stopped?: boolean;
}

export interface TopicRow {
  /** Never absent: what is read late counts, which `level` ignores. */
  state: TopicStateCode;
  /** Absent for a topic with no known reader, as `live_readers`. */
  reader?: WorstReader;
  live_readers?: number;
  /** Ms before the retention deletes a message that a group has not read; absent when nothing waits or not known. */
  erased_in_ms?: number;
  /** The retention already did. */
  erased?: boolean;
  /** The retention caught a group of the topic or is about to. */
  at_risk?: boolean;
  /** The level of the topic, judged on its own facts (the list and the summary of the detail). */
  level?: ObjectLevel;
  name: string;
  internal: boolean;
  partitions: number;
  replication: number;
  min_isr: number;
  /** The minimum is above the copies of the topic while the brokers bound it to them (Kafka 3.7 and later): a setting to review, nothing is refused. Absent when not. */
  min_unreachable?: boolean;
  offline: number;
  under_replicated: number;
  under_min_isr: number;
  brokers: number[] | null;
  end?: number;
  /** Produced into it, in msg/s. */
  rate?: number;
  rate_partial?: boolean;
  /** What some reader reads is not measured: `read` is a floor. */
  read_partial?: boolean;
  /** Known live only. */
  bytes?: number;
  /** A replica gave no size, or a kept one: `bytes` is a floor or not fresh. */
  size_partial?: boolean;
  lag?: number;
  /** In a list: a group did not give its lag on the topic (a share group whose broker did not say), so `lag` is the sum of the others. */
  lag_unreadable?: boolean;
  /** In a list: what its readers, the groups, read of it, added up, in msg/s; absent when none reads it. */
  read?: number;
  readers?: number;
  /** It holds data that no consumer group reads (false for an internal or an empty topic); absent when not known (positions not read yet, a group that did not answer). */
  no_reader?: boolean;
  /** In a list: its family, by the rules of the families of the cluster. */
  family?: string;
  /** The team that owns it, by its name; absent when none does. */
  team?: string;
  /** Those of its entry in the catalogue. */
  tags?: string[];
  /** An operator marked it critical; absent otherwise. */
  critical?: boolean;
  /** In the detail only. */
  description?: string;
  /** Live, in a list: when an end offset last rose (ms); absent when unknown. */
  last_write?: number;
  /** With `last_write`: no rise seen, the date is the start of the data and the write is older. */
  last_write_open?: boolean;
  /** Every end is 0. */
  never_written?: boolean;
  /** Live: the latest date of the messages, only where the last write is open or unknown (never a write date). */
  newest?: TopicNewest;
  /** Live: the partitions that hold a message dated in the future. */
  future?: TopicFuture;
  /** When a group last moved its position on the topic (ms); `last_read_open`: none in the data (older than 15 days); `last_read_gone`: the group no longer exists. */
  last_read?: number;
  last_read_open?: boolean;
  last_read_gone?: boolean;
  /** Mean size of a message, in bytes; absent when unknown and for a compacted topic. */
  mean_size?: number;
  /** What retention purges, in msg/s over 24 h; absent when unknown and for a compacted topic. */
  purge_rate?: number;
  /** `rate` times `mean_size`, in bytes/s: an estimate (Kafka measures bytes by broker only); absent when either is, and while the rate is not measured yet (the first minute after the start); 0 when nothing is written. */
  bytes_rate?: number;
  compacted?: boolean;
  /** Live, in a list: usually written to and silent for longer than its silence (the problem `producer_silent`). */
  silent?: boolean;
  /** Live: what it usually does at this hour of the day; absent until the server has read the last 7 days, and for a topic without series. */
  usual?: TopicUsual;
  /** Live, in a list: what decides its retention now (`RetentionVerdict`), the real duration a message stays (the median over its partitions, ms), the highest fill of retention.bytes (1 is the limit); absent when unknown and at a past date. */
  retention_by?: RetentionVerdict;
  /** The retention.ms in force (the time that is set), against the real duration; absent without one. */
  retention_set_ms?: number;
  retention_kept_ms?: number;
  retention_fill?: number;
  /** The mean size of a message is half of max.message.bytes or more; `max_message_bytes` is then given. */
  near_max?: boolean;
  max_message_bytes?: number;
  /** What it is, from its name: `user`, `kafka`, `streams`, `connect` or `other`. */
  nature?: TopicNature;
  /** In the detail: the Connect cluster that declares the topic as one of its internal topics. */
  declared_by?: string;
  /** A technical topic listed though the nature asked hides it, because it is in trouble. */
  shown_for_problem?: boolean;
  /** Live, in a list: the heaviest partition over the median, on the writes (`skew_on` `produced`) or the size (`size`). */
  skew?: number;
  skew_on?: 'produced' | 'size';
  /** Live, in a list: the verdict on the number of partitions. */
  split?: SplitVerdict;
  concentrated?: boolean;
  /** Live, in a list: the partitions that break the rule of the racks. */
  rule_broken?: number;
  /** In the detail, live: what the logs hold (offsets: more than the messages of a compacted topic) and the cleanup policy. */
  messages_approx?: number;
  policy?: string;
}

export type SplitVerdict = 'under' | 'over' | 'fine' | 'unknown';

export type DistAxisKey = 'size' | 'produced' | 'produced_bytes' | 'read' | 'lag' | 'leaders_by_broker' | 'replicas_by_broker' | 'replicas_by_rack';

export interface DistAxis {
  key: DistAxisKey;
  /** One value a partition (the first five), a broker or a rack (the last three; the id is then the broker, or the rack's name). */
  values: { id: string; value: number }[];
  /** The median of the partitions, or the fair share of a broker or a rack. */
  reference: number;
  reference_kind: 'median' | 'fair_share';
  /** The heaviest over the reference; absent when none can be given (`note` says why). */
  skew?: number;
  /** The heaviest partition, broker or rack. */
  top?: string;
  level: 'ok' | 'orange' | 'none';
  note?: 'unmeasured' | 'one_carries_all' | 'nothing_to_spread';
  /** What carries twice the reference or more, the heaviest first; never on `lag` nor on racks. */
  outliers?: string[];
}

export interface SplitReason {
  kind: 'rate' | 'size' | 'consumers' | 'over';
  partition?: number;
  group?: string;
  value: number;
  threshold: number;
}

export interface SplitThresholds {
  under_rate: number;
  under_disk_share: number;
  over_rate: number;
  over_factor: number;
  target_rate: number;
}

export interface SplitTerm {
  kind: 'rate' | 'size' | 'group' | 'members';
  value: number;
}

export interface SplitProposal {
  kind: 'add' | 'new_topic' | 'copy';
  partitions: number;
  terms: SplitTerm[];
  warnings?: ('compacted' | 'copartitioned' | 'max_partitions')[];
  copartitioned?: string[];
}

/** The verdict on the number of partitions of a topic. */
export interface Splitting {
  verdict: SplitVerdict;
  reason?: 'not_user' | 'no_rate' | 'no_mean_size' | 'no_size';
  reasons?: SplitReason[];
  thresholds: SplitThresholds;
  shares?: { replicas: number; writes: number };
  proposal?: SplitProposal;
  no_proposal?: 'group_not_reading' | 'enough' | 'not_fewer';
  partitions: number;
  brokers: number;
}

/** The consumer group at fault on a partition: the one whose oldest message waits the longest. */
export interface LatePartition {
  partition: number;
  group: string;
  lag: number;
  /** The age of the oldest message it has not read, ms. */
  behind_ms: number;
  level: 'warn' | 'bad';
  /** How many other groups are late on it. */
  others: number;
}

/** How the partitions of a topic share the load, along eight axes. */
export interface Distribution {
  topic: string;
  partitions: number;
  axes: DistAxis[];
  preferred?: { led: number; of: number; away_count: number; away?: { partition: number; preferred: number; leader: number }[] };
  rule_broken?: { partition: number; why: 'rack' | 'host' | 'lost' }[];
  concentrated: boolean;
  /** Live only. */
  partitioning?: Splitting;
  /** Live only: the partitions read late, `[]` when nobody is. */
  late?: LatePartition[];
}

export interface SplitRow {
  topic: string;
  partitions: number;
  team?: string;
  reasons?: SplitReason[];
  shares?: { replicas: number; writes: number };
  proposal?: SplitProposal;
  no_proposal?: 'group_not_reading' | 'enough' | 'not_fewer';
  /** Percent of a disk taken by the heaviest partition; absent: not known. */
  largest_disk_share?: number;
}

/** What a whole list of the partitioning holds, whatever `top` cuts. */
export interface SplitList {
  families: { family: string; topics: number }[];
  /** The reason that more than half of the topics of the list share. */
  cause?: { kind: string; group?: string; topics: number };
  /** With the over partitioned list: what its topics weigh together, as parts (0 to 1) of the replicas of the cluster and of its writes. Absent: not measured. */
  shares?: { replicas: number; writes: number };
}

export interface HeavyPartition {
  topic: string;
  partition: number;
  value: number;
  leader: number;
  team?: string;
  single?: boolean;
}

/** The view "Découpage" of the list of topics. */
export interface PartitioningView {
  live: boolean;
  header: {
    judged: number;
    under: number;
    over: number;
    fine: number;
    unknown: number;
    concentrated: number;
    rule_broken: number;
    /** The topics with a partition that breaks the rule (rule_broken counts the partitions). */
    rule_broken_topics: number;
    brokers: number;
    thresholds: SplitThresholds;
  };
  under: SplitRow[] | null;
  over: SplitRow[] | null;
  concentrated: { topic: string; partitions: number; team?: string; brokers: number; rule_broken: number }[] | null;
  heaviest: { produced: HeavyPartition[] | null; read: HeavyPartition[] | null; size: HeavyPartition[] | null };
  /** With `top`, live. */
  lists?: Partial<Record<'under' | 'over' | 'concentrated', SplitList>>;
}

export type TopicNature = 'user' | 'kafka' | 'streams' | 'connect' | 'other';
export const TOPIC_NATURES: readonly TopicNature[] = ['user', 'kafka', 'streams', 'connect', 'other'];

/** What decides the retention of a partition or of a topic now. */
export type RetentionVerdict = 'size' | 'time' | 'size_soon' | 'not_yet' | 'unlimited' | 'compacted' | 'unknown';

export interface EffectivePartition {
  partition: number;
  verdict: RetentionVerdict;
  /** With `unknown`: no_config (the configuration of the topic was not read), no_size, no_history, or no_rate (the size limit is reached, the fill says so, but no write is measured: the duration is not known). */
  reason?: 'no_config' | 'no_size' | 'no_history' | 'no_rate';
  size: number;
  /** The size over retention.bytes; absent without a limit, with tiered storage or without a size. */
  fill?: number;
  /** How long a message stays, ms; absent when not known. */
  kept_ms?: number;
  /** With `size_soon`: when the limit will be reached at the write rate, ms. */
  reached_in_ms?: number;
  /** Bytes per second. */
  write_bytes?: number;
  /** Bounds of the age of the oldest message, from the marks (a control), ms; only when they close it. */
  age_min_ms?: number;
  age_max_ms?: number;
}

/** A local day of the profile of a topic (TOP-14): its messages, whole (`complete`), still running (`open`) or with holes. */
export interface ProfileDay {
  /** YYYY-MM-DD, in the zone asked. */
  day: string;
  start: number;
  messages: number;
  complete: boolean;
  open?: boolean;
}

/** The profile of a topic by day, computed by the server from the ends kept (the cluster is not asked). */
export interface TopicProfile {
  tz: string;
  /** The period, in Unix seconds. */
  from: number;
  to: number;
  compacted?: boolean;
  days: ProfileDay[];
  /** The days that are whole: the median and the peak are on them only. */
  complete: number;
  median?: number;
  peak?: ProfileDay;
  peak_hour?: { start: number; messages: number };
}

/** The block `retention` of the detail of a topic (live only). */
export interface EffectiveRetention {
  verdict: RetentionVerdict;
  /** The two limits as set; -1 is none. */
  set_ms: number;
  set_bytes: number;
  counts: Partial<Record<RetentionVerdict, number>>;
  unknown?: Record<string, number>;
  shortest_ms?: number;
  median_ms?: number;
  longest_ms?: number;
  fill_max?: number;
  remote_storage?: boolean;
  /** The retention.bytes that would keep the time set on the busiest partition, and the disk it adds over every replica. */
  proposal?: { retention_bytes: number; extra_bytes: number };
  /** The partitions that retention.bytes erases before retention.ms; absent: none, or no time set. */
  early?: number;
  partitions: EffectivePartition[];
}

/** How many topics there are of each nature (a nature with none is absent). */
export type NatureCounts = Partial<Record<TopicNature, number>>;

/** A page of topics with, when the nature hides some, how many it hid of each, and how many topics the other filters keep of each nature. */
/** `read_idles`: the topics that the other filters keep and that no group read for longer than 24 h, 7 d, 15 d. */
export type TopicsPage = Page<TopicRow> & { hidden?: NatureCounts; natures?: NatureCounts; read_idles?: Partial<Record<'24h' | '7d' | '15d', number>>; summary?: TopicsSummary };

/** A row of `rows=short`: a count of partitions at fault, `lag` and `readers` are left out when 0. */
export type ShortTopicRow = Pick<
  TopicRow,
  'name' | 'family' | 'team' | 'nature' | 'critical' | 'partitions' | 'bytes' | 'size_partial' | 'rate' | 'rate_partial' | 'bytes_rate' | 'read' | 'purge_rate' | 'state' | 'reader' | 'live_readers' | 'erased_in_ms' | 'erased' | 'read_partial' | 'no_reader' | 'at_risk' | 'retention_set_ms' | 'retention_kept_ms' | 'retention_by'
> &
  Partial<Pick<TopicRow, 'offline' | 'under_replicated' | 'under_min_isr' | 'lag' | 'readers'>>;

export type ShortTopicsPage = Page<ShortTopicRow> & Pick<TopicsPage, 'hidden' | 'natures' | 'read_idles' | 'summary'>;

export interface TopicsGroup {
  group: string;
  topics: number;
}

/** What the topics that the filters keep add up to, `state`, `limit` and `offset` left aside. A figure that is not measured is absent. */
export interface TopicsSummary {
  total: number;
  states: Partial<Record<TopicStateCode, number>>;
  /** Topics read late, those in a replication state included. */
  late: number;
  /** Bytes on disk, replicas included; absent at a past date. */
  bytes?: number;
  /** A replica gave no size or a kept one: `bytes` is a floor. */
  bytes_partial?: boolean;
  /** msg/s. */
  rate?: number;
  bytes_rate?: number;
  /** `bytes_rate` is a floor: a topic that is written to, or not measured, has no mean size. */
  bytes_rate_partial?: boolean;
  /** `rate` is a floor: some topic is not measured. */
  rate_partial?: boolean;
  /** What the technical topics left out by the nature add to `rate` and `bytes`: the whole of the cluster is their sum. */
  hidden_rate?: number;
  hidden_bytes?: number;
  read?: number;
  read_partial?: boolean;
  partitions: number;
  faulty_partitions: number;
  at_risk: number;
  /** Distinct consumer groups that read them. */
  groups: number;
  cause?: TopicsGroup;
  stopped?: TopicsGroup;
  /** Live only. */
  split?: Partial<Record<'under' | 'over' | 'concentrated' | 'rule' | 'unknown', number>>;
}

/** The latest date of the messages of a topic, past ones only; `clock` is `message.timestamp.type`; `pending`: partitions not read yet. */
export interface TopicNewest {
  at?: number;
  clock?: string;
  read_at?: number;
  pending?: boolean;
}

/** The partitions that hold a message dated in the future; `until`: when the purge stops being held back (only when the topic deletes by age). */
export interface TopicFuture {
  partitions: number[];
  until?: number;
  /** In force, the broker's included; absent when not read. `limit_ms` 9223372036854775807 and -1 for the sizes: none. */
  limit_ms?: number;
  retention_ms?: number;
  retention_bytes?: number;
  /** message.timestamp.type in force; absent when not read. */
  clock?: string;
}

/** A partition's largest timestamp; `denied`: Kafka refused the reading (at and offset are -1). */
export interface PartNewest {
  at: number;
  offset: number;
  read_at: number;
  future?: boolean;
  denied?: boolean;
}

/** How far the first reading of the timestamps goes, while it is not done (partitions, not replicas); `eta` in ms. */
export interface NewestTour {
  read: number;
  total: number;
  eta: number;
}

export interface PartitionInfo {
  id: number;
  leader: number;
  leader_epoch?: number;
  replicas: number[];
  isr: number[];
  offline?: number[];
  /** Replicas in sync that the partition needs to take writes with acks=all: min.insync.replicas, bounded to its copies from Kafka 3.7. */
  need?: number;
  adding?: number[];
  start?: number;
  end?: number;
  rate?: number;
  size?: number;
  /** The size of one copy, the biggest; `size` adds the copies up. */
  size_one?: number;
  /** Live only: when its end offset last rose (ms), as for a topic (`TopicRow`). */
  last_write?: number;
  last_write_open?: boolean;
  never_written?: boolean;
  /** Live only: the largest timestamp read, where the last write is open or unknown. */
  newest?: PartNewest;
  /** Live only: producers active within 15 min (idempotent and transactional ones only); absent when unknown. */
  producers?: number;
  /** Live only: where the oldest transaction still open began, whatever its age; absent when none is open. */
  open_txn_offset?: number;
  /** Eligible leader replicas and last known ones (Kafka 4.x), only when read: `[]` is read and empty, absent is not read. */
  elr?: number[];
  last_known_elr?: number[];
  /** The preferred replica, only when the leader is not it. */
  preferred?: number;
  /** The preferred replica is not in sync: no election gives it back the lead yet. */
  preferred_waiting?: boolean;
  /** Live only: why the partition breaks the rule of the racks; absent when it holds it. */
  rule?: 'rack' | 'host' | 'lost';
}

export interface TopicDetail extends Dated, Judged {
  /** When the offsets were read: apart from the topology that `at` dates. Live only. */
  offsets_at?: number;
  /** Describe is lost on the topic, or it is gone (Kafka answers the same code): the topic is known by its name only. */
  undescribable?: boolean;
  summary: TopicRow;
  id: string;
  /** What is set on the topic: all a past date knows of its configuration. */
  config?: Record<string, string> | null;
  partitions: PartitionInfo[] | null;
  groups: string[] | null;
  /** Live only; absent when the series of the day could not be read. */
  retention?: EffectiveRetention;
  /** Live, while the first reading of the timestamps is not done. */
  tour?: NewestTour;
}

/** When the message at the commit of a group was produced, Unix ms: `since` is null when nothing remembered is older. */
export interface TimelineCommit {
  since: number | null;
  until: number;
}

/** One partition on the axis of time: the messages produced in each step (-1: not read), and the position of the group asked for. */
export interface TimelineItem {
  partition: number;
  produced: number[];
  /** Only when a group is asked for: null when it commits nothing on the partition. */
  commit?: TimelineCommit | null;
}

/** The partitions of a topic on a common axis of time: `step` seconds, `data_from` when the data begin after `from`. Dates are Unix ms. */
export interface TopicTimeline extends Dated {
  from: number;
  to: number;
  step: number;
  data_from?: number;
  group?: string;
  items: TimelineItem[];
}

export interface ConfigEffect {
  ok: boolean;
  /** Absent when `ok`. */
  level?: 'warn' | 'bad';
  code: 'unlimited' | 'size_first' | 'not_reached' | 'not_applied' | 'forever' | 'reader_at_end' | 'kept' | 'none_may_stop' | 'one_copy' | 'may_stop' | 'never_stale' | 'stale_leader';
  params?: { partitions?: number; partition?: number; kept_ms?: number; fill?: number; group?: string; behind_ms?: number; kept?: number; of?: number; replicas?: number; brokers?: number };
}

export interface ConfigEntry {
  key: string;
  value: string;
  source: string;
  sensitive?: boolean;
  /** The type Kafka gives it (LONG, INT, LIST, ...); absent for what the collection keeps. */
  type?: string;
  /** The form to show, computed once by the server (see `lib/configReadable.ts`). */
  readable?: Readable;
  /** The chain Kafka applies, from the override to the default; absent when it does not say. */
  synonyms?: ConfigLink[];
  /** The link of the chain that comes from Kafka's defaults (by the name the broker gives it, in its unit). */
  default?: ConfigLink;
  /** What would apply without the override of this entry. */
  inherited?: ConfigLink;
  /** What a setting of a topic does here; absent: not judged, or not measured. */
  effect?: ConfigEffect;
}

export type ReadableKind = 'duration' | 'bytes' | 'ratio' | 'count' | 'bool' | 'enum' | 'list' | 'text';

/** A value in a form that has no language: `value` is in milliseconds, bytes or percent according to `kind`; `code` names a special value. */
export interface Readable {
  kind: ReadableKind;
  value?: number;
  /** unlimited, same_as_retention, derived, never_forced, true, false, or the value of an enumeration. */
  code?: string;
  items?: string[];
}

export interface ConfigLink {
  name: string;
  value: string;
  source: string;
  readable?: Readable;
}

/** The answer of the routes of configuration: when the cluster does not answer, `stale_at` dates what the collection knows and `reason` says why. */
export interface ConfigAnswer {
  items: ConfigEntry[];
  stale_at?: number;
  reason?: 'unreachable' | 'denied';
  /** With `denied`: the right that Koncierge lacks. */
  right?: string;
}

/** What is said of a topic in Koncierge. */
export interface CatalogEntry {
  topic: string;
  description: string;
  tags: string[];
  author?: string;
  updated?: number;
  /** Its topic is gone. */
  orphan?: boolean;
}

/** A setting that a new configuration changes; a secret shows `********` on both sides. */
export interface ConfigChange {
  key: string;
  kind: 'added' | 'changed' | 'removed';
  before?: string;
  after?: string;
  secret?: boolean;
}

/** A connector with its settings, masked, as the plan of a connector.create or connector.config shows it; `changes` in the after of a change of configuration. */
export interface ConfigView {
  connect: string;
  connector: string;
  plugin?: string;
  type?: string;
  settings: Record<string, string>;
  changes?: ConfigChange[];
  /** In the after of a plan: the names of the settings that hold a secret, as the server masks them (absent when there is none). */
  secrets?: string[];
}

const rowOf = (r: SplitRow): SplitRow => ({ ...r, reasons: r.reasons ?? [], proposal: r.proposal && { ...r.proposal, terms: r.proposal.terms ?? [] } });

export const topicsApi = {
  partitionHistory: (c: string, name: string, partition: number, from: number, to: number, s?: AbortSignal) =>
    get<{ items: PartitionState[] | null }>(`/clusters/${enc(c)}/topics/${enc(name)}/partitions/${partition}/history`, { from, to }, s).then((r) => r.items ?? []),
  /** The partitions that changed over the period or are not whole; `truncated`: the answer may be incomplete. */
  partitionsHistory: (c: string, name: string, from: number, to: number, s?: AbortSignal) =>
    get<{ items: PartitionStates[]; truncated: boolean }>(`/clusters/${enc(c)}/topics/${enc(name)}/partitions/history`, { from, to }, s),
  /** Every group that reads a topic, what is wrong first. */
  topicGroups: (c: string, name: string, at?: number, s?: AbortSignal, positions?: boolean) =>
    get<{ items: TopicReader[] | null }>(`/clusters/${enc(c)}/topics/${enc(name)}/groups`, { at, positions: positions ? 1 : undefined }, s).then((r) => r.items ?? []),
  /** The readers of a topic with their positions, what loses messages first. */
  topicReaders: (c: string, name: string, at?: number, s?: AbortSignal) => get<TopicReaders>(`/clusters/${enc(c)}/topics/${enc(name)}/groups`, { at, positions: 1 }, s),
  topics: (c: string, q: ListQuery, s?: AbortSignal) => get<TopicsPage>(`/clusters/${enc(c)}/topics`, { ...q }, s),
  /** The rows of a drawing of every topic; `counts` adds `read_idles`. */
  shortTopics: (c: string, q: ListQuery & { counts?: boolean }, s?: AbortSignal) => get<ShortTopicsPage>(`/clusters/${enc(c)}/topics`, { ...q, rows: 'short' }, s),
  /** How the partitions of a topic share the load; at a past date, the placement and the size only. */
  distribution: (c: string, name: string, at?: number, s?: AbortSignal) =>
    get<Distribution>(`/clusters/${enc(c)}/topics/${enc(name)}/distribution`, { at }, s).then(
      // Go writes an empty list as null: the lists are lists here.
      (d): Distribution => ({
        ...d,
        axes: (d.axes ?? []).map((a) => ({ ...a, values: a.values ?? [] })),
        rule_broken: d.rule_broken ?? [],
        preferred: d.preferred && { ...d.preferred, away: d.preferred.away ?? [] },
        partitioning: d.partitioning && { ...d.partitioning, reasons: d.partitioning.reasons ?? [], proposal: d.partitioning.proposal && { ...d.partitioning.proposal, terms: d.partitioning.proposal.terms ?? [] } },
      }),
    ),
  /** The topics under and over partitioned, those concentrated, and the heaviest partitions; live only. */
  partitioning: (c: string, q: { nature?: string; family?: string; team?: string; q?: string; tag?: string; group?: string; broker?: string; at?: number; top?: number }, s?: AbortSignal) =>
    get<PartitioningView>(`/clusters/${enc(c)}/partitioning`, { ...q }, s).then(
      (v): PartitioningView => ({
        ...v,
        under: (v.under ?? []).map(rowOf),
        over: (v.over ?? []).map(rowOf),
        concentrated: v.concentrated ?? [],
        heaviest: { produced: v.heaviest?.produced ?? [], read: v.heaviest?.read ?? [], size: v.heaviest?.size ?? [] },
        lists: v.lists && Object.fromEntries(Object.entries(v.lists).map(([k, l]) => [k, { ...l, families: l.families ?? [] }])),
      }),
    ),
  topic: (c: string, name: string, at?: number, s?: AbortSignal) => get<TopicDetail>(`/clusters/${enc(c)}/topics/${enc(name)}`, { at }, s),
  /** The partitions of a topic on an axis of time (range: 1h, 6h, 24h, 72h, 7d or 15d; `steps` from 1 to 240 sets the columns, 240 when absent); a group is dated by the marks of the present only. */
  topicTimeline: (c: string, name: string, q: { range: string; steps?: number; group?: string; at?: number }, s?: AbortSignal) =>
    get<TopicTimeline>(`/clusters/${enc(c)}/topics/${enc(name)}/timeline`, { ...q }, s),
  topicProfile: (c: string, name: string, q: { tz: string; from: number; to: number }, s?: AbortSignal) =>
    get<TopicProfile>(`/clusters/${enc(c)}/topics/${enc(name)}/profile`, q, s),
  topicConfig: (c: string, name: string, s?: AbortSignal) =>
    get<ConfigAnswer & { items: ConfigEntry[] | null }>(`/clusters/${enc(c)}/topics/${enc(name)}/config`, {}, s).then((r): ConfigAnswer => ({ ...r, items: r.items ?? [] })),
  /** Replaces the description and the tags of a topic; an empty entry removes it. Audited. */
  saveCatalog: (c: string, topic: string, body: { description: string; tags: string[] }) => put<CatalogEntry>(`/clusters/${enc(c)}/topics/${enc(topic)}/catalog`, body),
  /** Marks a topic critical, or removes the mark. Audited; nothing is written to Kafka. */
  setTopicCritical: (c: string, topic: string, critical: boolean) => put<CriticalMark>(`/clusters/${enc(c)}/topics/${enc(topic)}/critical`, { critical }),
};
