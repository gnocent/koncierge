// Types and calls of the domain "groups" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, put } from './http';
import type { CriticalMark, Dated, ListQuery, Page } from './common';
import type { FlowState, UsualFigure } from './flow';
import type { ObjectLevel } from './home';

/** A delay in ms: between lo and hi, or beyond lo with no known end when open (hi is then left out). */
export interface Behind {
  lo: number;
  hi?: number;
  open?: boolean;
  /** The age to show, ms; absent: take the bounds. */
  age?: number;
}

/** The lag of a row, column by column: in messages, then in seconds. */
interface LagCells {
  cells: (number | null)[];
  now: number | null;
  behind: (number | null)[];
  open?: boolean;
  /** With `lost`: messages of the lag the retention deleted unread, a column each; absent when no column is measured (or not asked). */
  lost?: (number | null)[];
}

/** The lag of the partitions a group has on a topic, an hour a column over 72 h (or the columns of a period asked for): the greatest of the column, null where there is no measure. */
export interface LagGrid {
  at: number;
  live: boolean;
  group: string;
  topic: string;
  /** Unix second, the start of the first hour. */
  from: number;
  /** Seconds of an hour column. */
  step: number;
  hours: number;
  /** Those of the topic, those read, those with a lag in some hour; complete: all were read. */
  partitions: number;
  read: number;
  measured: number;
  complete: boolean;
  /**
   * `now` is the lag of the last measure, null when it is older than 15 minutes; `behind` the worst age of the oldest unread message in each column, in
   * seconds, and `open` says that the age is a lower bound. `produced` and `read` (msg/s, a column each) only when asked with `rates`.
   */
  rows: ({ partition: number; max: number; produced?: (number | null)[]; read?: (number | null)[] } & LagCells)[] | null;
  /** The partitions that are not in `rows`, folded: the worst of each column. */
  rest?: { count: number } & LagCells;
  /** With `rates`: what the group read of the whole topic over the period, msg/s; absent when it read nothing. */
  read_rate?: number;
}

/** What holds the partitions whose sums are the rows of a grid `by`. */
export type LagBy = 'member' | 'host' | 'topic' | 'family';

/** The columns of a row of a grid `by`: sums over the partitions measured (`behind` the worst age), null where none is. */
export interface LagSums {
  partitions: number;
  /** Those 60 s late or more at the last measure; a partition not measured is not counted. */
  late: number;
  lag: (number | null)[];
  behind: (number | null)[];
  produced: (number | null)[];
  read: (number | null)[];
  /** Absent when no column has it, or not asked. */
  lost?: (number | null)[];
  now: number | null;
  /** Absent: no age of `behind` is only a lower bound. */
  open?: boolean;
  /** Live: the mean size of the messages of `read` and of `produced` over the window, bytes; partial: some are of a topic of no known size. */
  read_size?: number;
  read_size_partial?: boolean;
  produced_size?: number;
  produced_size_partial?: boolean;
}

/** One member, machine, topic or family; `key` is empty for the partitions that no member holds. */
export interface LagByRow extends LagSums {
  key: string;
  /** `member` only; absent for the partitions that no member holds. */
  client_id?: string;
  /** `member` only; absent for the partitions that no member holds. */
  host?: string;
  /** `family` only: how many topics the row adds up; absent with the other axes. */
  topics?: number;
}

/** The lag of a group summed by member, machine, topic or family, a column an hour or those of the period asked for. */
export interface LagGridBy {
  at: number;
  live: boolean;
  group: string;
  /** Absent without a topic asked for: all the topics of the group. */
  topic?: string;
  by: LagBy;
  from: number;
  step: number;
  hours: number;
  partitions: number;
  read: number;
  measured: number;
  complete: boolean;
  rows: LagByRow[];
  /** The rows past 200, folded; absent when there is none. */
  rest?: { count: number; topics?: number } & LagSums;
}

/** One partition, topic or family of by=all. A folded line runs from `key` to `last` and adds up `count` of them. */
export interface LagLine extends LagSums {
  key: string;
  /** Folded lines only. */
  last?: string;
  /** Folded lines only; absent: the line is one. */
  count?: number;
  /** Lines of families only: how many topics the line adds up. */
  topics?: number;
}

/** One reading for the whole page of a large group: its total, its machines, its members and the lines of its drawings, in columns of the period. */
export interface LagGridAll {
  at: number;
  live: boolean;
  group: string;
  /** Absent without a topic asked for: all the topics of the group. */
  topic?: string;
  by: 'all';
  from: number;
  step: number;
  hours: number;
  partitions: number;
  topics: number;
  read: number;
  measured: number;
  complete: boolean;
  total: LagSums;
  hosts: { rows: LagByRow[]; rest?: LagGridBy['rest'] };
  members: { rows: LagByRow[]; rest?: LagGridBy['rest'] };
  lines: { by: 'partition' | 'topic' | 'family'; rows: LagLine[] };
}

/**
 * When what a group, a node or a link of the flow gathers catches up (one formula everywhere: the lag over what is read less
 * what is produced, for the longest of its topics, when it reads at least 5 % faster than it is produced). `delay`, the lag over
 * the speed of reading, stays what the state of health rests on and is no catch-up. `eta`: `eta_ms` is the time; `never`: it
 * lags and reads under what is produced by more than 5 % (its lag rises); `keeping_pace`: it lags and reads within 5 % of what is produced (stable: no time, no hypothesis); `up_to_date`; `stopped`: it lags and nothing reads it; `unknown`: a speed is not measured yet.
 */
export interface CatchUp {
  state: 'eta' | 'never' | 'keeping_pace' | 'up_to_date' | 'stopped' | 'unknown';
  eta_ms?: number;
  /** The topic that decides (left out for what gathers several groups). `read` and `produced`, msg/s: for a group what it reads of all its topics and what is produced into them (positions whose two speeds are measured; `partial` when some are not), for a node, a link or a pair the base. */
  topic?: string;
  read?: number;
  produced?: number;
  /** A group that reads several topics: the speeds of `topic` alone, and its net speed. */
  topic_read?: number;
  topic_produced?: number;
  topic_net_rate?: number;
  /** The sums leave out a position whose speed is not measured. */
  partial?: boolean;
  /** A group (list, page) that does not catch up and whose usual speed is known. */
  hypothesis?: CatchHypothesis;
  /** The slope of the lag, read in the same formula; absent when up to date or when a speed is not measured. */
  trend?: LagTrend;
  /** (production - reading) over production, in %, of the base topic: positive, the lag rises (+28: it grows by 28 % of the production), negative it falls. Absent when nothing is produced. */
  net_pct?: number;
  /** The same in msg/s, the same sign; with nothing produced, what is read, negative. */
  net_rate?: number;
  /** When the rise began, ms; `rising` only, absent when not known. */
  since?: number;
}

/** The slope of a lag: it rises, stays or falls. */
export type LagTrend = 'rising' | 'stable' | 'falling';

/** The class of a lag that poses a problem (health warn or bad): to deal with first, or draining. A healthy group has none. */
export type LagClass = 'act' | 'easing';

/** What a group is: an application (the default, absent on a row), a sink of Connect or its workers, a Kafka Streams application. */
export type GroupNature = 'app' | 'connect' | 'streams';

/** The time the retention leaves before it deletes messages not read, at the earliest (over every topic of the group, on its worst partition); live only. */
export interface RetentionLeft {
  ms?: number;
  /** The retention of `topic`, ms. */
  retention_ms?: number;
  /** The topic the time is of, or the one whose messages are already deleted (`lost`). */
  topic?: string;
  /** The age of the oldest message not read has no known end: `ms` is a most. */
  open?: boolean;
  lost?: boolean;
  /** Without a figure: a compacted topic, an age not yet known (`topic` is the one whose age is not known: no bound is given, however near the others are), a topic that keeps for ever. */
  reason?: 'compacted' | 'age_unknown' | 'no_retention';
  /** The topic also keeps a retention in bytes, which can delete first: the figure is by time alone. */
  bytes_too?: boolean;
  /** What decides `ms`: the retention by time, or the purge by size (projected, nearer). */
  basis?: 'time' | 'size';
  /** When the first message was deleted unread, ms, at the earliest; on the readers of a topic only. */
  lost_from?: number;
}

/** What coincides with the rise of a lag, of a group to deal with, live: a production above its habit, a reading below its own. */
export interface LagContext {
  /** Production over its habit of this hour (a ratio, from 1.5). */
  burst?: number;
  /** A topic that is usually silent at this hour (a median of 0) receives a batch: a burst with no ratio. */
  burst_from_silence?: boolean;
  /** Reading over its habit of this hour (a ratio, under 0.7). */
  slow?: number;
  /** Nothing to compare with, each reason its own: less than 7 days of history, less than 5 days measured of 7, no series for the topic or the group in the pass, or what is produced or read now not measured. */
  usual_missing?: 'short_history' | 'few_days' | 'no_series' | 'no_now';
  age_days?: number;
}

/** What a group that does not catch up would take at its usual speed of reading (the 95th percentile over 7 days); `eta_ms` is absent when even that speed does not exceed what is produced. */
export interface CatchHypothesis {
  eta_ms?: number;
  read_p95: number;
  /** What is written into all the topics the group reads (`topics` of them): the usual speed is that of the whole group, not of the topic the base of the figure is of. Absent: one topic. */
  produced: number;
  topics?: number;
  days: number;
}

/** What a group usually does at this hour: what it reads (msg/s), its lag (messages), and its usual speed of reading (msg/s, the 95th percentile over the 7 days, known from 4 days; `value` and `days` only). */
export interface GroupUsual {
  read?: UsualFigure;
  lag?: UsualFigure;
  read_p95?: UsualFigure;
}

/**
 * What is said of a group that assigns its partitions itself (assign(), Flink, Spark): absent for a coordinated group.
 * In a view at a date only `coordination` stands: an absent `active` is "not judged", never "stopped".
 */
export interface ManualJudgement {
  coordination?: 'manual';
  active?: 'active' | 'inactive' | 'unknown';
  /** Where the advances of its position were read: the stream of __consumer_offsets, or the captures (coarser). */
  active_source?: 'stream' | 'captures';
  /** When its position last moved forward, ms. */
  last_advance?: number;
  /** Not active and judged on the captures alone: stopped, stuck or rare commits look alike. */
  indiscernible?: boolean;
  /** The group page only, live, for a group judged active: the partitions (stream) or topics (captures) that lag and no longer move. */
  stalled?: Stall[];
  stalled_total?: number;
  /** The group page only, live: the crossings whose verdict is blocked, one a topic. */
  blocked?: BlockedCrossing[];
}

/** A crossing of the group whose verdict is blocked: the partition it does not move on, from when (ms; `no_commit`: the date Koncierge watches from). */
export interface BlockedCrossing {
  topic: string;
  partition: number;
  lag?: number;
  since?: number;
  no_commit?: boolean;
  /** The other partitions of the topic that stand still too, in order (a limited list): the jump of several partitions takes them all. */
  others?: number[];
}

/** A partition (stream) or a topic (captures, no partition) of a group judged active that lags and does not move. */
export interface Stall {
  topic: string;
  partition?: number;
  /** The last commit known, ms; with no_commit, the instant from which none was seen. */
  since: number;
  no_commit?: boolean;
}

/** The groups by value of the two filters that have blocks, each counted with the other filters on and its own off. */
export interface GroupCounts {
  /** The four types, 0 when none: a block exists for those present only. */
  type: Record<GroupType, number>;
  coordination: Record<'coordinated' | 'manual', number>;
  activity: Record<'active' | 'inactive' | 'unknown', number>;
  /** All nine verdicts, 0 when none. */
  verdict: Record<VerdictName, number>;
  /** The groups to deal with, those that drain and those with no class (`none`: healthy, up to date, not judged, a speed not measured), with every filter on (a block of the filter does not own them); the three add up to the groups listed. */
  class: Record<LagClass | 'none', number>;
  /** The groups whose oldest unread message has waited 60 s or more, every filter on: the late ones of the board. */
  late: number;
  /** By slope, the others on and its own off; the groups with no position are not counted. */
  trend: Record<LagTrend | 'up_to_date' | 'unmeasured', number>;
  nature: Record<GroupNature, number>;
  /** By share of the load between the members, the other filters on and its own off. */
  balance: Record<BalanceState, number>;
  /** By state in Kafka: the five of the classic protocol always, the others when present; a state that Koncierge does not know is counted under `Unknown`. */
  state: Record<string, number>;
}

/** The query of the list of groups: the common one, and the filters that only groups have. */
export type GroupListQuery = ListQuery & {
  trend?: LagTrend | 'up_to_date';
  /** Machine: the groups with a member on this address. */
  host?: string;
  /** Sub-network (CIDR): the groups with a member on an address of it. */
  net?: string;
  /** The groups with a position on a topic of this family of topics (not `family`, that of the name of the group). */
  topic_family?: string;
  /** The groups that this broker coordinates. */
  coordinator?: number;
  /** The groups exposed to these brokers (they read a partition one of them leads), by identifier, separated by commas. */
  broker?: string;
  /** The state of the share of the load between the members. */
  balance?: BalanceState;
  /** The topics of a row are cut to the first five, `topics_total` counting them all. */
  brief?: boolean;
};

// --- the board of the consumer groups -----------------------------------------------------------------------------------------

export type BoardAxis = 'host' | 'subnet' | 'broker' | 'topic';

/** The filters of the list, without its pages: all the rows come. */
export type BoardQuery = Omit<GroupListQuery, 'offset' | 'limit' | 'sort' | 'dir' | 'brief'> & {
  /** An axis adds `values`, `more` and `rest`; `size` adds `read` to the cells, for 48 groups at most. */
  by?: BoardAxis | 'size';
  at?: number;
};

/** One consumer group of the board: the fields it shares with a row of the list say the same. */
export interface BoardRow extends Pick<GroupRow, 'name' | 'team' | 'state' | 'type' | 'nature' | 'critical' | 'level' | 'partitions' | 'coordinator' | 'coordinator_unreachable' | 'class' | 'last_advance' | 'commits_refused' | 'lag' | 'lag_unreadable' | 'retention_left' | 'behind' | 'lost' | 'produced'> {
  family?: string;
  /** Which way its lag goes; absent when not measured. */
  trend?: LagTrend;
  coordination?: 'manual';
  verdict?: VerdictName;
  /** Live, a draining group: when it will have read what waits, ms; absent otherwise. */
  drains_at?: number;
  /** Absent: unknown (`undescribed`), never 0. */
  members?: number;
  undescribed?: boolean;
  /** How many topics it reads. */
  topics: number;
  /** msg/s; absent: unknown. */
  read?: number;
  /** Rebalancing over the threshold, and not late. */
  restless?: boolean;
  /** Late groups only, five at most. */
  topics_by_lag?: GroupRow['topics_by_lag'];
  /** Late groups only: the machines late for it, three at most, the worst first. */
  late_hosts?: { host: string; read?: number; produced?: number }[];
}

/** The whole cluster, whatever the filters. */
export interface BoardSummary {
  total: number;
  late: number;
  /** Not late for lack of a figure; absent: not known, never 0. */
  undated?: number;
  /** Groups the retention has caught up with. */
  retention: number;
  /** The worst level of the late groups; absent when none is late. */
  level?: ObjectLevel['state'];
  lag?: number;
  most?: { name: string; lag: number };
  read?: number;
  produced?: number;
  /** The two in bytes per second, estimates, live; `…_partial`: some of the messages have no known size, the figure is a floor. */
  read_bytes?: number;
  read_bytes_partial?: boolean;
  produced_bytes?: number;
  produced_bytes_partial?: boolean;
  no_member: { count: number; name?: string; waiting?: boolean };
  restless: number;
  /** How many of the restless groups are late as well. */
  restless_late?: number;
  /** How many of the late groups drain (class easing); absent when none does. */
  late_easing?: number;
  /** The late group that has waited longest, `age` in ms, a floor when `open`. */
  oldest?: { name: string; age: number; open?: boolean };
  trouble: number;
  /** Absent: the activity of no group is known. */
  active?: number;
  stopped: number;
}

/** A value of an axis where a group is late. Unknown figures are absent; at a date, those of an axis `by_topic`, and `late` on `topic`. */
export interface BoardValue {
  /** Empty: no member, or `manual`. */
  value: string;
  manual?: boolean;
  partitions: number;
  late?: number;
  lag?: number;
  produced?: number;
  read?: number;
  /** Those late on this value. `of`: how many values of the axis the group has, `late_of` how many of them are late. */
  groups: { name: string; late?: number; lag?: number; produced?: number; read?: number; of: number; late_of: number }[];
}

export interface Board extends Dated, GroupListReading {
  counts: GroupCounts;
  total: number;
  summary: BoardSummary;
  rows: BoardRow[];
  /** A coordinator did not answer: some groups are missing, `total` is a floor. Live only. */
  groups_partial?: boolean;
  /** `by_topic`: at a date, late is counted by (group, topic), the age being known by topic only. */
  axes?: Record<BoardAxis, { late: number; total: number; by_topic?: boolean }>;
  /** With `by`: 60 at most, `more` counting the late ones left out, `rest` those where none is late. */
  values?: BoardValue[];
  more?: number;
  rest?: { count: number; names?: string[] };
}

/** With `cols`, `from` and `to`: a column each, instead of the rows. `lag` for the first 16 groups, `read` with `by=size` only. */
export interface BoardCells extends Dated, GroupListReading {
  counts: GroupCounts;
  total: number;
  /** Unix second, the start of the window. */
  from: number;
  /** Seconds of a column. */
  step: number;
  cols: number;
  cells: { name: string; behind: (number | null)[]; lag?: (number | null)[]; read?: (number | null)[] }[];
}

/** How the load is shared between the members of a group. `idle`: not unbalanced, but a member has no partition. `unmeasured`: the rates are not known, the partitions are counted. `not_applicable`: a share group or a manual one. */
export type BalanceState = 'balanced' | 'unbalanced' | 'idle' | 'no_member' | 'unmeasured' | 'not_applicable';

/** The share of the load between the members, on a row of the list. */
export interface GroupBalanceRow {
  state: BalanceState;
  /** The busiest member's rate over the fair share. */
  worst_x?: number;
  /** Members with no partition. */
  idle?: number;
}

/** What a member holds: its partitions and, when the rates are known, the messages per second to read and that over the fair share. */
export interface BalanceMember {
  id: string;
  partitions: number;
  rate?: number;
  x?: number;
  /** Live: what it reads, msg/s; null or absent when not measured, never 0 for unknown. */
  read?: number | null;
  /** Live: messages behind on its partitions; null or absent when one is not read. */
  lag?: number | null;
  /** Live: age of the oldest message it has not read, ms (0: nothing waits); null or absent when one is not dated. */
  behind_ms?: number | null;
}

/** The share of the load of a group between its members, the way diag.MemberBalance counts it. */
export interface Balance {
  state: BalanceState;
  members?: BalanceMember[];
  fair_rate?: number;
  worst_x?: number;
  /** The best split that whole partitions allow, as a factor of the fair share; `best_approx`: a bound that can be reached, not the proven optimum. */
  best_x?: number;
  best_approx?: boolean;
  idle?: number;
  /** Live: members with a partition 1 minute late or more; null or absent when not known. */
  behind?: number | null;
  /** `partitions`: the split in whole partitions allows no better; `assignment`: a better one exists. */
  cause?: 'partitions' | 'assignment';
  /** For a cause in the partitions with equal rates: that many partitions in all, or one of these numbers of members, would share evenly. */
  even?: { partitions: number; members?: number[] };
}

/** Why a leader is not told: no_stream (the stream is not read), not_held, no_member, no_event (at a date, no rebalance before it), consumer (the broker computes the assignment), none (share, streams). */
export type LeaderReason = 'no_stream' | 'not_held' | 'no_member' | 'no_event' | 'consumer' | 'none';

/** The leader of a classic group: the member that computed the assignment. `from`: the stream (live) or the event of the rebalance (at a date). */
export interface Leader {
  member: string;
  client_id?: string;
  host?: string;
  /** The time it took to compute the assignment of the generation, ms, when it was dated. */
  assign_ms?: number;
  /** When the coordinator stored the generation, ms. */
  at?: number;
  assign_slow?: boolean;
  from: 'stream' | 'event';
}

/** The coordinator of a group: a broker. `coordinated`: how many groups it coordinates in all, whatever the filters. */
export interface Coordinator {
  id: number;
  rack?: string;
  host?: string;
  unreachable?: boolean;
  coordinated: number;
}

export interface GroupRoles {
  coordinator: Coordinator;
  leader?: Leader;
  leader_reason?: LeaderReason;
}

/** The delays a member declared (classic protocol, stream read), and whether they are long. */
export interface MemberTimeouts {
  session_ms?: number;
  rebalance_ms?: number;
  session_high?: boolean;
  rebalance_high?: boolean;
}

/** The verdicts of a group, from the worst to the best (the order of the sort). */
export type VerdictName = 'retention' | 'stuck' | 'stopped' | 'hot_partition' | 'slow' | 'unsettled' | 'healthy' | 'idle' | 'unknown';

/**
 * What decided a verdict: a code and its values (dates in ms, delays in ms, speeds in msg/s) for the page to write the sentence; `text` is the English one.
 * Of `slow`: `lag_growing`, or `oldest_unread` (topic, topics, lag, age_ms; `open` when the age is a minimum; `eta_ms` or `steady`; read and produced when known of that topic).
 * Of `unsettled`: `rebalancing_often` (count, longest_ms) and `member_lagging` (members, since, unread: the partitions with no reader); a proof absent does not apply.
 */
export interface VerdictProof {
  code: string;
  values?: Record<string, string | number | boolean>;
  text: string;
}

/** The one word that says what is wrong with a group, or not, with its proofs (the decisive ones first). */
export interface Verdict {
  name: VerdictName;
  proofs: VerdictProof[];
}

/** The type of a group in Kafka; `classic` too for a broker that does not tell it. */
export type GroupType = 'classic' | 'consumer' | 'share' | 'streams';

export interface GroupRow extends ManualJudgement {
  name: string;
  verdict?: Verdict;
  state: string;
  /** Always given by a list; absent only on an answer of an older server. */
  type?: GroupType;
  /** `consumer`, `share`, `streams` or that of a client (`connect`); absent when Kafka does not tell it. */
  protocol_type?: string;
  protocol?: string;
  /** Every rebalance stops all its members (eager assignor); absent: it does not, or the assignor is not known. */
  stops?: boolean;
  /** Absent: not known, never 0. */
  members?: number;
  /** The broker did not describe the group. */
  undescribed?: boolean;
  topics: string[] | null;
  /** A share group: the lag the broker counts; absent, not 0, when it was not read (`lag_unreadable`). */
  lag?: number;
  /** At a date, when more positions than the reading takes: how many had their series read (the most behind); absent otherwise. */
  positions_read?: number;
  /** Known live only. */
  lag_max?: number;
  /** A share group: why its lag was not read; `lag` and `lag_max` are then absent. */
  lag_unreadable?: string;
  /** Live: estimate of what it reads, bytes/s; absent, not 0, when no topic with a measured speed has a mean size. */
  read_bytes?: number;
  /** Live: estimate of the bytes it has not read; absent, not 0, when no topic has a mean size. */
  lag_bytes?: number;
  /** A topic is left out of the two estimates, so they are floors; absent: none is. */
  bytes_partial?: boolean;
  /** Page of a group and list: how long the oldest message not read has waited; absent: unknown, not up to date. */
  behind?: Behind;
  /** Page of a group and list, live only: messages of `lag` that the retention deleted unread; absent: unknown, not 0. */
  lost?: number;
  /** What is written to the topics it reads, msg/s; absent: nothing measured. */
  produced?: number;
  /** No partition it reads has a measured speed: `rate` says nothing. */
  rate_unknown?: boolean;
  /** With `brief`: how many topics it reads, `topics` being cut. */
  topics_total?: number;
  /** Those of the topics it reads, and what it reads of them in msg/s. */
  partitions?: number;
  rate?: number;
  health?: FlowState;
  /** The level of the group, judged on its own facts (the list and the summary of the detail); `verdict` and `health` stay. */
  level?: ObjectLevel;
  /** Up to 5 of the topics it reads, the most behind first. */
  topics_by_lag?: { topic: string; lag: number }[];
  /** The team that owns it, by its name; absent when none does. */
  team?: string;
  /** An operator marked it critical; absent otherwise. */
  critical?: boolean;
  /** How it rebalanced over the last hour: the page of a group, live only, absent when not known. */
  rebalances?: RebalanceSummary;
  /** Live: what it usually does at this hour of the day; absent until the server has read the last 7 days, and for a group without series. */
  usual?: GroupUsual;
  /** When it catches up, with its base, and for a group that does not, the hypothesis at its usual speed; absent for a group with no position and a share group. */
  catchup?: CatchUp;
  /** To deal with, or draining: absent for a healthy group, a group up to date, not judged or whose speed is not measured. */
  class?: LagClass;
  /** Live: when the retention reaches what it has not read; absent for a group with nothing waiting. */
  retention_left?: RetentionLeft;
  /** A sink of Connect (or its workers) or a Streams application; absent for an application. */
  nature?: Exclude<GroupNature, 'app'>;
  /** Live, a group to deal with: what coincides with its lag. */
  lag_context?: LagContext;
  /** The broker that answers for the group (0 is an identifier like another); `coordinator_unreachable`: it is no broker of the reading, or the collection set it aside. */
  coordinator?: number;
  coordinator_unreachable?: boolean;
  /** The rack of the coordinator, when it declares one. */
  coordinator_rack?: string;
  /** The share of the load between the members; absent for none. */
  balance?: GroupBalanceRow;
  /** Live: the window of reprocessing; absent with its `reprocess_reason` when it is not known. */
  reprocess?: Reprocess;
  reprocess_reason?: ReprocessReason;
  /** With the filter `host` or `net`: how many of its members are there, and whether its leader is one of them. */
  members_here?: number;
  leader_here?: boolean;
  /** Live, list: the broker refused the commits of the group at the last reading of the offsets (a right missing, a coordinator out of reach): its lag, slope and deadline are unknown, never 0. */
  commits_refused?: boolean;
}

/** What the list of groups says of the reading it stands on (live): the clock of the server, when the offsets were read, whether they are not there yet, and how many groups of the cluster have their commits refused. */
export interface GroupListReading {
  /** The clock of the server, ms: the age of a reading is counted from it, never from the browser's. */
  now?: number;
  /** When the offsets that the lags, the speeds and the slopes stand on were read, ms; absent until a reading is there. */
  offsets_at?: number;
  /** No reading of the offsets is there yet: no group is said to be unreadable. */
  offsets_pending?: boolean;
  /** The groups of the cluster whose commits the broker refuses, whatever the filters. */
  refused?: number;
  /** A coordinator did not answer: some groups are missing, the total and the counts are floors. */
  groups_partial?: boolean;
}

/** How a group rebalanced over the last hour. For the source `epoch` (KIP-848) `count` is a number of changes of assignment, a restart making 2. */
export interface RebalanceSummary {
  count: number;
  /** Restarts of a member in the hour, the number `threshold` is read on (the same in both protocols). */
  restarts: number;
  /** `count` is a minimum (list cut, part of the hour not seen, or the captures as source); absent: it is whole. */
  at_least?: boolean;
  /** The restarts from which the group is in the problem (the server's threshold); absent when the group is not judged. */
  threshold?: number;
  /** The longest, ms, a lower bound; 0 when none was seen lasting. */
  longest_ms: number;
  /** The latest, ms. */
  last?: number;
  /** The member that came or went the most often, and how many times; the stream only. */
  top_member?: string;
  top_member_moves?: number;
  over?: boolean;
  source: 'stream' | 'captures' | 'epoch' | 'journal';
}

export interface GroupMember {
  id: string;
  client_id: string;
  client_host: string;
  /** The `client.rack` it declares, when it declares one. */
  rack?: string;
  /** Its `group.instance.id` (static membership), when it has one. */
  instance_id?: string;
  assigned?: Record<string, number[]>;
  /** Consumer or share protocol (Kafka 4.x): the epoch of the member. Absent for a classic group. */
  member_epoch?: number;
  /** Consumer protocol: the partitions the group has decided it must hold (topic to partitions). `{}`: it must give up everything. Absent when the group says none. */
  target?: Record<string, number[]>;
  /** Consumer protocol, live: what a member behind must still give up (topic to partitions, `{}`: nothing), deduced from the last assignment the collection saw it hold up to date. Present only for a member behind; absent for a member up to date, and when that is not known (Koncierge started during the move). */
  to_give_up?: Record<string, number[]>;
}

/** A group's position on one partition. */
export interface Position {
  topic: string;
  partition: number;
  commit?: number;
  end?: number;
  lag?: number;
  rate?: number;
  /** Live only: the rate produced on the partition, msg/s. */
  produced?: number;
  member?: string;
  /** The broker that leads the partition; absent when none is online. */
  leader?: number;
  /** Estimated age of the message it is about to read, ms (0: nothing waits); null: not dated (unknown, not up to date). */
  behind?: number | null;
  /** Page of a group, live only: messages of `lag` that the retention deleted unread; absent: unknown, not 0. */
  lost?: number;
  /** Live: the offsets the commit stands past the end of the log, confirmed by two readings (the lag is 0); absent otherwise. */
  beyond_end?: number;
  /** When a commit last moved the position forward, ms: from the stream only, absent for a partition it saw no advance of. */
  last_advance?: number;
  /** A share group (no `commit`): where the broker holds the start of its share, approximate (it stays behind the acknowledgements). */
  start_offset?: number;
  /** A share group: how many of its members hold the partition (several share one), 0 when none does. */
  members?: number;
  /** The crossing, live: from when the group has not moved this position though it lags, ms (the oldest is the one the verdict designates). */
  stalled_since?: number;
  /** The crossing asked with `from` and `to`: the slope of the lag over that period, by the rule of the group. Absent when a speed is not measured. */
  trend?: 'rising' | 'stable' | 'falling';
  /** With `trend`: produced less read over the period, msg/s (positive when the lag rises). */
  net_rate?: number;
  /** Live only: the retention by time less the age of the message the position is about to read, ms, never under 0; absent when nothing waits, when the topic has no retention by time or when the age is not known yet. */
  retention_left_ms?: number;
  /** The message is older than anything remembered: its age is a lower bound and `retention_left_ms` a most. */
  /** `behind` is a lower bound (« plus de »). */
  behind_open?: boolean;
  retention_left_open?: boolean;
  /** The topic also has a retention in bytes, which can delete before: `retention_left_ms` is by time alone. */
  retention_bytes_too?: boolean;
}

/** What the trend of the positions of a crossing rests on: the period, how many partitions were read of how many, or why there is none. */
export interface TrendWindow {
  from?: number;
  to?: number;
  read?: number;
  of?: number;
  /** Among the partitions read of this topic, by the trend of their lag over the period. */
  rising?: number;
  stable?: number;
  falling?: number;
  absent?: 'past' | 'share' | 'error';
}

/** A topic that a group reads, judged like a pair of the flow. */
export interface GroupTopic {
  topic: string;
  /** Absent for a topic of a share group whose lag was not read. */
  health?: FlowState;
  /** What the group reads of it, in msg/s. */
  rate: number;
  lag: number;
  /** The lag over the speed of reading, in seconds: the delay the state rests on, no catch-up (see `catchup`). */
  delay?: number;
  catchup?: CatchUp;
  /** The true delay on its worst partition, bounded, live only. */
  behind?: Behind;
  growing?: boolean;
  /** A commit stands before the start of the log: messages went unread. */
  lost?: boolean;
  /** The retention caught the group on this topic or is about to. */
  retention_risk?: boolean;
  /** A share group: why the lag on this topic was not read (`lag` is then 0 for want of a reading). */
  lag_unreadable?: string;
}

/** The positions of a group on one topic, summed. */
export interface TopicPositions {
  topic: string;
  /** Its family by the rules of the cluster. */
  family?: string;
  /** Positions of the group on the topic. */
  partitions: number;
  /** Their lag, added up. */
  lag: number;
  /** What the group reads of them in msg/s, absent when none is known. */
  rate?: number;
  /** Live: the mean size of a message of the topic, bytes; absent when not known (a compacted topic). */
  mean_size?: number;
  /** A share group: the lag of a partition at least was not read, so `lag` is that of the others. */
  lag_unreadable?: boolean;
  /** A share group at a date: the age of its oldest message not acknowledged on the topic, ms; absent: not kept. */
  behind?: number;
}

export interface GroupDetail extends Dated {
  summary: GroupRow;
  /** How often the cluster is read, ms; live or at a date. */
  every_ms?: number;
  group: {
    name: string;
    state: string;
    /** `classic`, `consumer` or `share` (Kafka 4.x); absent when the broker does not say. */
    type?: string;
    /** The epoch of the group, consumer and share protocols. */
    epoch?: number;
    /** Consumer protocol: the epoch of the target assignment (under `epoch` while the target is not computed again). Absent when the broker does not say; then `epoch` stands. */
    assignment_epoch?: number;
    coordinator?: number;
    members: GroupMember[] | null;
  };
  /** Live, consumer protocol: the members that are behind, by member id, since when (ms). Absent when none is. */
  lagging?: Record<string, number>;
  /** One page of the positions, the most behind of those whose topic holds the filter, by topic then partition. */
  positions: Position[] | null;
  /** All the positions of the group, whatever the page and the filter. */
  positions_total: number;
  /** The load and the lag of the group shared along each axis it can be read by; absent when the server gives none. */
  axes?: GroupAxes;
  /** Every topic it has positions on, by name, whatever the page and the filter. */
  topics: TopicPositions[] | null;
  /** The topics it has positions on, what is wrong first. */
  readings: GroupTopic[] | null;
  /** The group is a Kafka Streams application (its topology is at /streams/{name}); left out otherwise. */
  streams_app?: boolean;
  /** Live: the members the group needs to read what is written, from the server (rates over the same window; `cap` is what can work, `by` why). Absent when not measured. */
  members_need?: { members: number; need: number; cap: number; by: 'partitions' | 'widest_topic' | 'tasks'; capped?: boolean; percent: number };
  /** Live, classic groups, when the stream of __consumer_offsets reads the metadata of the group: the session timeout each member declared, in ms, by member id. The delay, not the time left: the last heartbeat is not published. */
  session_timeouts?: Record<string, number>;
  /** The coordinator (a broker) and the leader (a member, classic protocol only) of the group. */
  roles: GroupRoles;
  /** How the load is shared between the members. */
  balance: Balance;
  /** Live, classic protocol, stream read: the delays each member declared, by member id, with the long ones told. */
  timeouts?: Record<string, MemberTimeouts>;
  /** Live: when the offsets the figures stand on were read, ms; the hour a catch-up ends at counts from it. */
  offsets_at?: number;
  /** The brokers that lead the partitions the group has a position on, most partitions first. */
  brokers?: GroupBroker[];
  /** Live: the static members probably gone, and, when none is judged for want of a session delay, `static_reason` (`session_unknown`). */
  static_gone?: StaticGone[];
  coord_lost?: { since: number; cause: string; broker?: number };
  static_reason?: string;
  /** Live: the assignor stops everyone and the group rebalanced often. */
  eager?: GroupEager;
  /** The clients told new or gone (v33): absent when nothing follows the group yet. */
  clients?: GroupClients;
}

/** What the follow of the client names says of a group: 20 names at most each, the totals whole. `unread`: not read at the last reading, which is not "nothing". */
export interface GroupClients {
  new?: string[];
  new_total?: number;
  gone?: string[];
  gone_total?: number;
  churning?: boolean;
  unread?: boolean;
  /** When the follow began, ms. */
  since_ms: number;
  /** While in the future, the new ones are not told yet. */
  ready_ms?: number;
  /** While in the future, no one is told gone (the window after a start). */
  gone_from_ms?: number;
  /** Churning: the new names seen in the last 24 h. */
  new_24h?: number;
  /** Unread: the date of the last reading that could read the group, ms. */
  read_ms?: number;
  /** While `gone_from_ms` is set: when Koncierge started, ms. */
  started_ms?: number;
  /** The least and the greatest span between the first and the last sight of the names gone listed, ms. */
  gone_min_ms?: number;
  gone_max_ms?: number;
}

/** Who holds a partition and since when: `exact` the date of the handover, otherwise the date of the reading that saw it (« towards »); `at_least`: it may be longer. */
export interface PartitionHolder {
  topic: string;
  partition: number;
  member: string;
  instance?: string;
  since: number;
  exact?: boolean;
  at_least?: boolean;
}

export interface GroupHolders {
  holders: PartitionHolder[];
  /** The start of the window that was read, ms. */
  from: number;
  last_rebalance?: number;
  /** The group was not described: the empty list means "not read", never "nobody". */
  unread?: boolean;
}

/** An address told gone (v33): the last sight, and how long it had been seen. */
export interface GoneHost {
  host: string;
  net?: string;
  last_ms: number;
  span_ms: number;
}

/** What a group would read again after a hard stop (K-21): the offsets it jumps between two validations, added up (about messages), the mean time between two validations, and the date of its last one. */
export interface Reprocess {
  messages: number;
  every_ms: number;
  at: number;
}

/** Why the window of reprocessing is not known: the stream is not read, it holds no offsets, it left the group out, or it has not seen two validations that moved forward. */
export type ReprocessReason = 'stream_off' | 'capped' | 'untracked' | 'unseen' | 'idle';

/** One value of an axis: its partitions, its lag and rates (`produced`, `read`: msg/s), and its shares (0 to 1): `load` of the load, `share` of the lag
 * (mode lag) or of the rate read (mode read). A bar is drawn from `load` and `share`, never from `read`, which is a rate. */
export interface GroupAxisValue {
  key: string;
  partitions: number;
  lag: number;
  /** msg/s; `produced` and `read` are left out when nothing is measured (not 0). */
  produced?: number;
  read?: number;
  load: number;
  share: number;
  /** Partitions 60 s late or more; absent when no partition of the value has an age (not 0). */
  late?: number;
  /** Partitions 300 s late or more; absent as `late`. */
  beyond?: number;
  /** The worst age of its partitions, ms; absent as `late`. */
  behind?: number;
}

/** One axis the partitions of a group are grouped by, with how far the lag stands from the load. */
export interface GroupAxis {
  axis: string;
  values: GroupAxisValue[];
  excess: number;
  top: string;
  gap: number;
  common: boolean;
}

/** The reading of the axes of a group, computed by the server: what the sentence of the page says comes from `conclusion`. */
export interface GroupAxes {
  mode: 'lag' | 'read';
  base: 'produced' | 'partitions';
  axes: GroupAxis[];
  conclusion: 'spread' | 'one_value' | 'all_on_one' | 'unbalanced' | '';
  conclusion_axis: string;
  conclusion_value: string;
  default_axis: string;
  /** Partitions read from another rack than their leader's, out of the `known` ones; absent when both racks are known for none. */
  cross_rack?: { count: number; known: number };
  /** The lead sentence, written once by the server in both languages; absent when it concluded nothing. */
  sentence?: { fr: string; en: string };
}

/** What a group asks of one broker: the partitions it reads that the broker leads, and their lag. */
export interface GroupBroker {
  id: number;
  rack?: string;
  partitions: number;
  lag?: number;
}

/** A member with a static instance that is probably gone: its place expires between `not_before` and `not_after` (ms). */
export interface StaticGone {
  member: string;
  instance: string;
  partitions: string[];
  last_commit: number;
  session_ms: number;
  not_before: number;
  not_after: number;
}

/** The note on the assignor of a group (K-18): it stops every member at each rebalance, and the group rebalanced often. */
export interface GroupEager {
  assignor: string;
  count: number;
  members: number;
  at_least?: boolean;
}

/** A partition in the corridor of retention of a group (v16). The series have one value a step, -1 where none was read. */
export interface RetentionPartition {
  topic: string;
  partition: number;
  start: number[];
  end: number[];
  commit: number[];
  /** Messages an hour purged and read (the trends of the day); absent when nothing is projected. By age, the start says nothing: no purge_rate, but the rate of the writes. */
  purge_rate?: number;
  read_rate?: number;
  write_rate?: number;
  /** How the dates are projected: the lines of the start and of the position meet (steps), or the age of the message at the position reaches the retention (age). */
  method?: 'steps' | 'age';
  zone?: 'overrun' | 'danger' | 'risk';
  /** Unix ms: the date of the catch, estimated for an overrun, projected for danger and risk. */
  overrun_at?: number;
  /** Already caught at the start of the window: the catch is older than `overrun_at`. */
  overrun_open?: boolean;
  /** Unix ms: the earliest date of the catch, beyond the horizon as well (absent by age when the age of the message is only known from below); past the date of the answer, nothing has said that it came. */
  eta?: number;
  /** Unix ms, by age: the latest date, a segment of the log later. */
  eta_late?: number;
  /** Unix ms: the last reading of the day where the start was past the position, when it no longer is (the group started again); `lost` is what was lost then. */
  overrun_seen_at?: number;
  lost?: number;
  no_overrun?: boolean;
  no_projection?: 'compacted' | 'short_history' | 'segments' | 'past';
  history_ms?: number;
}

export interface RetentionTopic {
  topic: string;
  partitions: number;
  /** retention.ms in force, -1 for no limit; absent when unread. */
  retention_ms?: number;
  segment_ms?: number;
  compacted?: boolean;
}

export interface RetentionDeadline {
  topic: string;
  partition: number;
  at: number;
}

/** The corridor of retention of a group: where the retention stands against its position, partition by partition. */
export interface GroupRetention extends Dated {
  /** The window of the series, Unix ms; the step is in seconds, as is the horizon of the projection. */
  from: number;
  to: number;
  step: number;
  horizon: number;
  group: string;
  total: number;
  items: RetentionPartition[];
  topics: RetentionTopic[];
  summary: { zones: { overrun: number; danger: number; risk: number }; /** The partitions caught, the most messages lost first, 12 at most. */ overrun_parts?: { topic: string; partition: number }[]; lost?: number; resumed?: number; resumed_lost?: number; /** Partitions of the whole group whose lag rises over the 24 h; absent when not measured. */ rising?: number; next?: RetentionDeadline };
}

/** Where the commits of a group come from, and what the stream of __consumer_offsets tells of them. */
export interface GroupCommits {
  /** stream: read as they were written; captures: deduced from the offsets of the captures. */
  source: 'stream' | 'captures';
  /** The reading of __consumer_offsets: not read (off), starting, live, denied (Read is missing), failing or closed. */
  stream: 'off' | 'starting' | 'live' | 'denied' | 'failing' | 'closed';
  error?: string;
  /** The group has a commit of a version the reading does not know. */
  untracked?: boolean;
  /** The stream has no room for every group (its limit is reached) and does not hold this one: it may be among those it left. */
  dropped?: boolean;
  /** The commits of the cluster go above the ceiling of the stream (20 000 a second): it holds no offsets then, the commits are the captures'. */
  capped?: boolean;
  /** When the stream began (ms): what was written before is not in it. */
  since?: number;
  /** The stream's last commit, else the date Koncierge kept (from the captures without the stream: the last reading in which a position moved). */
  last_commit?: number;
  commits_total: number;
  window_minutes?: number;
  /** Commits by minute, the oldest first, the last being the minute under way. */
  per_minute?: number[];
  /** Commits a minute over the whole minutes since the stream began; absent while there is none. */
  rate?: number;
  partitions_total: number;
  /** The last commit of the partitions, the oldest first. */
  partitions?: { topic: string; partition: number; offset: number; at: number }[];
}

/** What the verdict of a crossing checked and set aside. */
export interface RuledOut {
  /** `stalled`: every partition advances; `hot`: the lag is spread; `rebalance`: none in the window. */
  code: 'stalled' | 'hot' | 'rebalance';
  partitions?: number;
  min?: number;
  max?: number;
  ratio?: number;
  window_ms?: number;
}

/** The verdict of a crossing, live: which partition the group does not move on, or what was checked and set aside. Correlation, not cause. */
export interface CrossingVerdict {
  /** `blocked`: a partition lags and does not advance; `hot`: none stands still but one holds more than half of the lag; `few`: at most half of the partitions hold 90 % of the lag; `none`: the advances are known and no partition is in cause; `unknown`: no verdict, `reason` says why. */
  kind: 'blocked' | 'hot' | 'few' | 'none' | 'unknown';
  /** `few` only: the partitions that hold the lag, in order; absent with the other kinds. */
  partitions?: number[];
  /** `few` only: the part of the topic's lag they hold, 0 to 1. */
  share?: number;
  /** `few` only: the address that reads them all; absent when several do or one is held by no member. */
  host?: string;
  /** `few` only: the member that holds them all; absent when several do or one is held by none. */
  member?: string;
  /** With `unknown`: `stopped` (the group reads nothing: every partition stands still) or `no_activity` (its advances are not known). */
  reason?: 'stopped' | 'no_activity';
  partition?: number;
  lag?: number;
  /** For `blocked`, ms from which it has not moved; with `no_commit` it is the date from which Koncierge watches (no advance was ever seen). */
  since?: number;
  no_commit?: boolean;
  /** The lag of the other partitions, when one is designated. */
  others?: { partitions: number; min: number; max: number };
  /** How many partitions of the topic stand still. */
  blocked: number;
  ruled_out: RuledOut[];
}

/** The reading of one topic by one group. */
export interface Crossing extends Dated, ManualJudgement {
  group: string;
  /** In Kafka. */
  state: string;
  members: number;
  topic: string;
  /** Produced into the topic, in msg/s. */
  produced?: number;
  /** Absent while the group has no position on it. */
  reading?: GroupTopic;
  /** Every partition of the topic, with or without a commit. */
  positions: Position[];
  holders: { id: string; client_id: string; client_host: string; partitions: number[] }[];
  /** Live only. */
  verdict?: CrossingVerdict;
  /** With `from` and `to` in the request. */
  trend_window?: TrendWindow;
  /** The team that owns the group, or the topic when the group has none, and how it is told; absent when none does. The address of a webhook is never given. */
  team?: CrossingTeam;
  /** The subjects of the Schema Registry that the name of each ties to the topic; empty without a registry. */
  subjects?: string[];
}

/** The team of a crossing and its channel: `webhook` when it has one, else `mail` when it has addresses, else empty. */
export interface CrossingTeam {
  name: string;
  channel: '' | 'webhook' | 'mail';
  mail: string[];
}

/** The partitions of one topic that a machine or a member reads. */
export interface AssignmentPart {
  topic: string;
  partitions: number[];
}

/**
 * The last assignment known of a group, dated: `live` when the group has members now (`at` is the last reading), otherwise that of the last
 * capture in which it had members. `known: false` says why none is (`never_seen_with_members`, `capture_gone`). A machine is the address a member
 * connects from, the only thing Kafka says of it.
 */
export interface GroupAssignment {
  known: boolean;
  reason?: 'never_seen_with_members' | 'capture_gone';
  live: boolean;
  /** Unix ms. */
  at?: number;
  members: { id: string; instance_id?: string; client_host: string; parts: AssignmentPart[] }[];
  hosts: { host: string; members: number; parts: AssignmentPart[] }[];
}

export const groupsApi = {
  /** The lag of the partitions of a group on a topic, hour by hour over 72 h; or, with `period` (ms), in `cols` columns of [from, to], and the speeds written and read when `rates`. */
  lagGrid: (c: string, group: string, topic: string, at?: number, s?: AbortSignal, period?: { from: number; to: number; cols: number; rates?: boolean | 'read' }, lost?: boolean) =>
    get<LagGrid>(`/clusters/${enc(c)}/groups/${enc(group)}/lag-grid`, { topic, at, lost: lost ? 1 : undefined, ...(period ? { from: period.from, to: period.to, cols: period.cols, rates: period.rates === 'read' ? 'read' : period.rates ? 1 : undefined } : {}) }, s),
  /** The same grid summed by what holds the partitions; without `topic`, all the topics of the group. */
  lagGridBy: (c: string, group: string, by: LagBy, q: { topic?: string; at?: number; period?: { from: number; to: number; cols: number }; lost?: boolean } = {}, s?: AbortSignal) =>
    get<LagGridBy>(`/clusters/${enc(c)}/groups/${enc(group)}/lag-grid`, { by, topic: q.topic, at: q.at, ...q.period, lost: q.lost ? 1 : undefined }, s),
  /** The reading `by=all`, `lost` with it; `q` is the filter of the page, `lines` how many lines at most. */
  lagGridAll: (c: string, group: string, q: { period?: { from: number; to: number; cols: number }; at?: number; q?: string; lines?: number; line?: 'partition' } = {}, s?: AbortSignal) =>
    get<LagGridAll>(`/clusters/${enc(c)}/groups/${enc(group)}/lag-grid`, { by: 'all', at: q.at, q: q.q, lines: q.lines, line: q.line, ...q.period, lost: 1 }, s),
  groups: (c: string, q: GroupListQuery, s?: AbortSignal) => get<Page<GroupRow> & GroupListReading & { counts?: GroupCounts }>(`/clusters/${enc(c)}/groups`, { ...q }, s),
  /** The positions come by page, the most behind first; `q` keeps those on the topics whose name holds it. */
  group: (c: string, name: string, at?: number, s?: AbortSignal, q?: string, limit?: number) => get<GroupDetail>(`/clusters/${enc(c)}/groups/${enc(name)}`, { at, q, limit }, s),
  /** How a group reads one topic, partition by partition. */
  /** The commits of a group, live: when it committed last on each partition and how many a minute, from the stream of __consumer_offsets when it reads it. */
  groupRetention: (c: string, name: string, q: { at?: number; all?: boolean; topic?: string; partition?: number }, s?: AbortSignal) =>
    get<GroupRetention>(`/clusters/${enc(c)}/groups/${enc(name)}/retention`, { at: q.at, all: q.all ? '1' : undefined, topic: q.topic, partition: q.partition }, s),
  /** The same of every partition, without the series: what the retention will do of each. */
  groupLosses: (c: string, name: string, s?: AbortSignal) =>
    get<{ total: number; items: Omit<RetentionPartition, 'start' | 'end' | 'commit'>[] }>(`/clusters/${enc(c)}/groups/${enc(name)}/retention`, { all: '1', series: '0' }, s),
  groupCommits: (c: string, name: string, s?: AbortSignal, limit?: number) => get<GroupCommits>(`/clusters/${enc(c)}/groups/${enc(name)}/commits`, { limit }, s),
  /** Marks a group critical, or removes the mark. Audited; nothing is written to Kafka. */
  setGroupCritical: (c: string, group: string, critical: boolean) => put<CriticalMark>(`/clusters/${enc(c)}/groups/${enc(group)}/critical`, { critical }),
  /** The last assignment known of a group, dated: what the scope "by machine" of a gesture is built on. */
  groupAssignment: (c: string, group: string, s?: AbortSignal) => get<GroupAssignment>(`/clusters/${enc(c)}/groups/${enc(group)}/assignment`, {}, s),
  /** The machines the consumers run on, or the brokers that coordinate them (v31). */
  /** Who holds each partition of a group, and since when (v33). */
  groupHolders: (c: string, name: string, at?: number, s?: AbortSignal) => get<GroupHolders>(`/clusters/${enc(c)}/groups/${enc(name)}/holders`, { at }, s),
  groupsBoard: (c: string, q: BoardQuery = {}, s?: AbortSignal) => get<Board>(`/clusters/${enc(c)}/consumers/board`, { ...q }, s),
  /** The curves of the board over a period, `cols` columns of [`from`, `to`] (ms). */
  groupsBoardCells: (c: string, q: BoardQuery & { cols: number; from: number; to: number }, s?: AbortSignal) => get<BoardCells>(`/clusters/${enc(c)}/consumers/board`, { ...q }, s),
  consumerTopology: (c: string, q: Partial<TopologyQuery>, s?: AbortSignal) => get<ConsumerTopology>(`/clusters/${enc(c)}/consumers/topology`, { ...q }, s),
  /** `trend`: the period the trend of each partition is averaged over (live only: the server says why there is none otherwise). */
  crossing: (c: string, group: string, topic: string, at?: number, s?: AbortSignal, trend?: { from: number; to: number }) =>
    get<Crossing>(`/clusters/${enc(c)}/groups/${enc(group)}/topics/${enc(topic)}`, { at, from: trend?.from, to: trend?.to }, s),
};

// --- topology of the consumers (v31, lot B3) -------------------------------------------------------------------------------

export type TopologySide = 'machines' | 'brokers';
/** The sub-network the machines are grouped by: /24 (default) or none. */
export type TopologyBy = '24' | '0';
export type TopologySort = 'lag' | 'members' | 'groups' | 'leaders';

export interface RootCount {
  root: string;
  members: number;
}

/** A machine: an address that members connect from (Kafka gives no other name). */
export interface HostRow {
  host: string;
  /** The sub-network it is in, empty when the address is not an IP address. */
  net?: string;
  members: number;
  groups: number;
  topics: number;
  lag: number;
  lag_known: boolean;
  /** The longest delay of its groups, ms. */
  delay_hi_ms?: number;
  delay_known?: boolean;
  read_rate: number;
  /** msg/s written to the partitions its members hold; like `read_rate`, not to trust when `rate_known` is false. */
  produced_rate: number;
  rate_known: boolean;
  /** What the follow of the addresses says of it: `new_since`, the first sight of an address told new in the last 24 h. */
  seen?: { new_since?: number };
  /** The groups it holds the leader of. */
  leaders: number;
  idle_members: number;
  states: Record<string, number>;
  classes: Record<string, number>;
  /** It holds a late partition (served by the server); absent when not told. */
  late?: boolean;
  client_roots: RootCount[];
}

export interface NetRow {
  /** Empty for the addresses that are not IP addresses. */
  net: string;
  hosts: number;
  members: number;
  groups: number;
  classes: Record<string, number>;
  /** It holds a late partition (served by the server); absent when not told. */
  late?: boolean;
}

export interface ExposedRow {
  groups: number;
  lag: number;
  lag_known: boolean;
  classes: Record<string, number>;
  states: Record<string, number>;
}

export interface Committer {
  group: string;
  rate: number;
  share: number;
  read_rate?: number;
}

export interface ExposedGroup {
  group: string;
  /** Partitions it leads where the group has a position, out of `of` (all those the group reads, when known). */
  partitions: number;
  of?: number;
  lag: number;
  lag_known: boolean;
  class?: string;
  state?: string;
}

export interface BrokerRow {
  id: number;
  rack: string;
  host: string;
  unreachable?: boolean;
  coordinated: number;
  /** The partitions of __consumer_offsets it leads. */
  offsets_partitions: number;
  coordinated_states: Record<string, number>;
  coordinated_classes: Record<string, number>;
  exposed: ExposedRow;
  /** Validations per second it receives, when the stream is read and live. */
  commits_rate?: number;
  commits_share?: number;
  /** The five groups that validate the most through it. */
  top_committers?: Committer[];
  /** The groups that read the partitions it leads, the most behind first (ten at most): their lag counts those partitions only. */
  exposed_top?: ExposedGroup[];
}

/** The topology of the consumers: machines or brokers, by the same filters as the list of groups. */
export interface ConsumerTopology extends Dated, GroupListReading {
  /** The groups by coordination, activity and type at the filters, as the list gives them. */
  counts?: GroupCounts;
  /** At a date, the leaders were read from a cut list of events: some groups may lack theirs. */
  leaders_cut?: boolean;
  side: TopologySide;
  /** The groups the filters kept. */
  groups: number;
  nets?: NetRow[];
  hosts?: HostRow[];
  hosts_total?: number;
  /** Groups with no member, shown on no machine. */
  no_member_groups?: number;
  /** Groups whose members were not described (a right is missing). */
  undescribed?: number;
  /** Members behind an address shared by many: a relay hides them. */
  shared_hosts?: number;
  brokers?: BrokerRow[];
  offsets_partitions_total?: number;
  no_coordinator?: number;
  commits_rate_total?: number;
  /** The state of the stream of __consumer_offsets, `off` when none is read. */
  stream?: GroupCommits['stream'];
  /** The follow of the addresses (v33), the machines side: when it began, when it is ready, when "gone" is told again, the addresses gone. */
  since_ms?: number;
  ready_ms?: number;
  gone_from_ms?: number;
  new_24h?: number;
  read_ms?: number;
  started_ms?: number;
  gone_min_ms?: number;
  gone_max_ms?: number;
  churning?: boolean;
  unread?: boolean;
  gone_hosts?: GoneHost[];
  gone_hosts_total?: number;
}

export type TopologyQuery = Omit<GroupListQuery, 'limit' | 'offset' | 'sort' | 'desc'> & { side?: TopologySide; group_by?: TopologyBy; tsort?: TopologySort; limit?: number };
