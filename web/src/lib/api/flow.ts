// Types and calls of the domain "flow" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, post, put, send } from './http';
import type { Dated, ListQuery, Page } from './common';
import type { Behind, CatchUp, GroupUsual } from './groups';
import type { SecurityState } from './security';
import type { CatalogEntry } from './topics';

/** `end` is one partition, keyed `topic/partition`. */
export type CurveKind ='topic_end' | 'topic_bytes' | 'end' | 'group_commit' | 'group_commits' | 'group_lag' | 'group_total' | 'group_behind' | 'broker_replicas' | 'broker_leaders' | 'broker_out_of_isr' | 'broker_disk' | 'broker_disk_ratio' | 'broker_metric' | 'host_metric'
  // The series of the lot 6 (read by `grid` once the server keeps them).
  | 'part_bytes' | 'part_readers' | 'group_parts' | 'broker_est' | 'topic_est';

/** One kind of series cut into the same columns for many keys (`/grid`): column `i` begins at `from + i × step` (seconds), a `null` cell has no measure. `speed` is true for a counter (cells are speeds per second). */
export interface Grid {
  kind: CurveKind;
  from: number;
  step: number;
  cols: number;
  speed: boolean;
  rows: { key: string; cells: (number | null)[] }[];
}

/** The band of one column of a curve (`spread=1`): the lowest, the median and the highest measure, at the start `t` (Unix second) of the column. */
export interface SpreadCol {
  t: number;
  lo: number;
  mid: number;
  hi: number;
}

/** One point of a curve, at Unix second t. */
export interface CurvePoint {
  t: number;
  v: number;
}

/** One row of the grid of a list in its view Temporel: a family or a topic over the columns of a period (`cells`, null where there is no measure). */
export interface OrgHeatRow {
  name: string;
  cells: (number | null)[];
  mean: number;
  /** For a family, how many topics it counts. */
  topics?: number;
  /** Lag only: the messages a second read on average over the period, which turns the lag into a delay. */
  rate_ref?: number;
  usual?: TopicUsual;
  /** A group: its health, the point before its name. */
  state?: 'ok' | 'warn' | 'bad';
  /** Growth: the part of the growth of all the rows that grew that this row holds, 0 to 100 (absent when it fell). */
  share?: number;
}

/** The families or the topics over a period, one measure: the 48 rows of the greatest mean, the others folded in `rest` (the maximum of each column). */
export interface OrgHeat extends Dated {
  of: 'families' | 'topics' | 'groups';
  by: OrgMeasure;
  unit: string;
  /** Unix second, the start of column 0. */
  from: number;
  /** Seconds of a column. */
  step: number;
  cols: number;
  /** The cells are bytes a second worked out from the messages and the mean size of a message. */
  estimated?: boolean;
  /** When the answer was made (ms): over 7 days and more it is kept by the server and may be some minutes old. */
  computed_at?: number;
  /** The rows the filters let through. */
  total: number;
  rows: OrgHeatRow[];
  rest?: {
    count: number;
    cells: (number | null)[];
    /** Growth: how many rows are drawn before the folded row (it stands between the growths and the falls), and the part of the growth that the folded rows hold. */
    after?: number;
    share?: number;
    /** Lag only: the mean of the `rate_ref` of the folded rows. */
    rate_ref?: number;
  };
}

export type OrgMeasure = 'size' | 'produced' | 'read' | 'lag' | 'growth';

/** Where a flow stands: the exact state of one pair of group and topic, the
 *  share of them in trouble beyond; absent when nobody reads it. */
export type FlowState = 'ok' | 'warn' | 'bad';

/** Reads of partitions by the copy deduced for each (KIP-392), never observed:
 *  the leader, the only copy of the reader's rack, one of several there; and
 *  the reads of a reader of known rack from another rack. */
export interface FlowCopies {
  leader: number;
  rack: number;
  rack_any: number;
  cross_rack: number;
}

/** One node of the flow. The id carries its kind: p:, f:, t:, r:, b:, pa:topic/n, gf:, g:, m:, others:. */
export interface FlowNode {
  id: string;
  kind: 'producers' | 'family' | 'topic' | 'rack' | 'broker' | 'partition' | 'group_family' | 'group' | 'member' | 'others';
  name: string;
  /** Nature of a group node: absent for an application. */
  nature?: 'connect' | 'streams';
  /** Topics, brokers or groups behind the node; the producers counted for a producers node; 1 for a partition and a
   *  member, 0 for the member node that stands for what no member of a group holds (it carries the name of its group). */
  count: number;
  /** Of the topics, led by a broker, read by a member (by none of the members, for the node of count 0). */
  partitions?: number;
  members?: number;
  /** Produced into the topics or into what a broker leads, or read by the groups or members, in msg/s. */
  rate: number;
  /** `rate` in bytes/s, estimated from the mean sizes of the topics (topic, family and group nodes); absent when none is known. */
  bytes_rate?: number;
  /** A topic with a rate and no mean size is not counted: `bytes_rate` is a floor. */
  bytes_partial?: boolean;
  /** Read from a broker, and what it copies from the leaders as a follower, in msg/s. */
  read?: number;
  replication?: number;
  lag?: number;
  /** The delay in seconds, lag over the rate it is read at, which the state rests on; absent when nothing is consumed. No catch-up: see `catchup`. */
  delay?: number;
  catchup?: CatchUp;
  state?: FlowState;
  /** The pairs of group and topic behind the node, and those in trouble. */
  pairs: number;
  trouble: number;
  /** Groups reading a topic node. */
  readers: number;
  /** The producers of the node were not counted. */
  uncounted?: boolean;
  /** A broker node (physical view): how many of the groups of the flow it coordinates (its leaders of `__consumer_offsets` receive their commits); the group flow of one group marks `coordinator` on the one that does. */
  coordinates?: number;
  coordinator?: boolean;
  /** A member node: it is the leader of its group (classic protocol), the member that computed the assignment. */
  leader?: boolean;
  /** The group and the rack of a member, the first partitions it reads. */
  group?: string;
  rack?: string;
  assigned?: string[];
  /** The machine of a member (its client host, cleaned), when the group tells it. */
  host?: string;
  copies?: FlowCopies;
  /** A group node of the logical view: `lag` in bytes (lag × mean size of the topics read), absent when no size is known; `lag_bytes_partial`: a topic in lag of unknown size is not counted. */
  lag_bytes?: number;
  lag_bytes_partial?: boolean;
  /** How old the oldest message not read can be, ms, the worst pair; absent when not known. */
  behind?: Behind;
  /** None of the pairs of the node had its lag read: its `lag` of 0 is not a lag. */
  lag_unknown?: boolean;
  /** A group node that is a share group: several members read one partition, each a share of it. */
  share?: boolean;
  /** A group node (not a family of groups), the state of the group in Kafka as it was read, in its own word (`Stable`, `Reconciling`…); a name that Koncierge does not list is given as it is. */
  group_state?: string;
  /** A group node (not a family of groups): the topic it reads that is in the worst state: bad, then warn, then the longest delay, then the largest lag. */
  worst_topic?: string;
  /** A topic node, live only: the date of its last write (ms); with `last_write_open` the data start there and the last write is at that date or before. */
  last_write?: number;
  last_write_open?: boolean;
  /** Every end offset of the topic is 0. */
  never_written?: boolean;
  /** The mean size of a message in bytes. */
  mean_size?: number;
}

/** The curve of a node of the flow over the period of the band, in the columns of `series_from` and `series_step`: null where a column has
 *  no measure. A node that has none says why (`na`: `capped`, the request is at its bound; `old`, the series of a partition are kept 72
 *  hours); one that has too many series for its curve gives that of its busiest (`partial`). */
export interface FlowCurve {
  cells?: (number | null)[];
  na?: 'capped' | 'old';
  partial?: { n: number; of: number };
}

export interface FlowLink {
  source: string;
  target: string;
  /** From the producers to a topic (or to the family zoomed), from the family to its topics, from the topic zoomed to its
   *  partitions, from a topic to the leaders, from the middle stage to the members or the groups, from a member to its group. */
  kind: 'produced' | 'contains' | 'partition' | 'leader' | 'read' | 'member' | 'replica';
  /** What is produced or read through it, added up, in msg/s. */
  rate: number;
  /** `rate` is an estimate: a share group has no commit, its ribbons carry what its partitions produce. */
  approx?: boolean;
  lag: number;
  delay?: number;
  catchup?: CatchUp;
  state: FlowState | '';
  pairs: number;
  trouble: number;
  /** The topic nodes whose reads a read link carries. */
  topics?: string[];
  copies?: FlowCopies;
  /** A `replica` link (physical view, `replication=1`): the copies it counts, deduced from the placement, never measured; `source` and `target` are racks (`r:`) or brokers (`b:`). */
  replica?: { partitions: number; out_of_sync?: number; unmeasured?: number };
}

export interface Flow extends Dated {
  level: 'families' | 'topics' | 'family' | 'topic' | 'group' | 'group_family';
  name?: string;
  view: 'logical' | 'physical';
  producers: FlowNode[] | null;
  /** The family zoomed, alone, between the producers and its topics. */
  scope: FlowNode[] | null;
  topics: FlowNode[] | null;
  /** The middle stage: the brokers (racks) of the physical view, the partitions of the topic zoomed in the logical view. */
  brokers: FlowNode[] | null;
  /** The members of the groups, with the switch. */
  members: FlowNode[] | null;
  /** The groups, or their families at the level of the cluster. */
  groups: FlowNode[] | null;
  links: FlowLink[] | null;
  topics_total: number;
  brokers_total: number;
  groups_total: number;
  consumers_total?: number;
  /** What the followers copy from the leaders of the scope, in msg/s. */
  replication: number;
  /** A broker lets consumers read a copy of their rack. */
  rack_aware: boolean;
  copies: FlowCopies;
  /** How recent a producer's last write must be to count, in seconds. */
  producer_window: number;
  /** Live: what the nodes of one topic or one group usually do at this hour, by node id (`t:orders`, `g:billing`); absent until the server has read the last 7 days. */
  usual?: Record<string, TopicUsual | GroupUsual>;
  /** With `series`: the start (Unix seconds) and the width (seconds) of the columns of the curves of the nodes, by node id: what a topic or a family
   *  produces (and a partition, a broker taking in), what a group, a member or a broker reads, and the lag of the readers. */
  series_from?: number;
  series_step?: number;
  produced_series?: Record<string, FlowCurve>;
  read_series?: Record<string, FlowCurve>;
  lag_series?: Record<string, FlowCurve>;
  /** The series could not be read: the flow is served without its curves. */
  series_unavailable?: boolean;
  /** With `series`, a group or a family of groups: what the topics of its pairs produce, to set against `read_series` (same pairs); `na: capped` when the request has no room. */
  intake_series?: Record<string, FlowCurve>;
  /** Live: by group node id, what upstream of the group differs from its usual of this hour (a coincidence, never a cause). Absent when empty. */
  upstream?: Record<string, FlowUpstream>;
  /** With `vs`: what the flow differs from the flow of that date. */
  compare?: FlowCompare;
}

/** What upstream of a group differs from its usual: it reads under 70 % of it (`is_slow`; `slow` is the share, absent for a reader that has stopped: 0), and the topics it reads that produce at least 1.5 times theirs. Means of the last hour. */
export interface FlowUpstream {
  slow?: number;
  is_slow?: boolean;
  read?: number;
  usual?: number;
  topics?: {
    name: string;
    burst: number;
    now: number;
    usual: number;
    /** The topic is a node of the flow shown. */
    drawn: boolean;
    /** With `drawn` false: what left it out. */
    why?: 'folded' | 'filter' | 'search' | 'zoom';
  }[];
  /** The topics read that produce above their usual and under 1.5 times it, the nearest to the threshold first. */
  below?: { name: string; ratio: number }[];
  /** How many topics the group reads were looked at, drawn or not. */
  looked?: number;
}

/** One thing that differs between two flows: a node, or a couple of group and topic (kind `pair`). */
export interface FlowChange {
  id: string;
  kind: 'topic' | 'family' | 'group' | 'group_family' | 'pair';
  name: string;
  change: 'new' | 'gone' | 'rate' | 'from_zero';
  /** Rates in msg/s of the older and the newer side. */
  before: number;
  after: number;
  /** In percent, absent for `from_zero`. */
  pct?: number;
  source?: string;
  target?: string;
}

/** The comparison of the flow with an older date (`vs`): the changes, or why there is none (`none`). */
export interface FlowCompare {
  vs: number;
  at: number;
  /** No comparison: the history holds nothing at `vs`, or, live, the collection has been silent for over an hour. */
  none?: 'no_history' | 'collect_silent';
  history_from?: number;
  /** The date of the last reading collected: the newer side when it is that reading and not a finished slice, or the one a silent collection stopped at. */
  last_read?: number;
  nodes?: FlowChange[];
  links?: FlowChange[];
  new?: number;
  gone?: number;
  rate?: number;
  from_zero?: number;
  truncated?: boolean;
}

/** One family of topics in the logical organization. */
export interface Family {
  name: string;
  topics: number;
  partitions: number;
  replicas: number;
  bytes: number;
  /** Produced into its topics, and read of them by its groups, added up, in msg/s. */
  rate: number;
  /** `rate` in bytes/s, estimated from the mean size of the messages of each topic; absent when no topic has one. */
  bytes_rate?: number;
  /** A topic with a rate and no mean size is not counted: `bytes_rate` is a floor. */
  bytes_partial?: boolean;
  read: number;
  groups: number;
  lag: number;
  delay?: number;
  catchup?: CatchUp;
  state?: FlowState;
  pairs: number;
  trouble: number;
  under_replicated: number;
  offline: number;
}

/** The usual value of a figure for the last hour: `value` is the median, over the 7 days before, of the mean of the same hour (absent when not known); `days` counts the days of the 7 that have measures in that hour; `now` is the mean of the last hour, what is compared with it (absent when half its slots have no measure). When `value` is absent, `reason` says why: `short_history` (the series is younger than 7 days, `age_days` says how old) or `few_days` (fewer than 5 of the 7 days have measures in that hour, `days` says how many). */
export interface UsualFigure {
  value?: number;
  now?: number;
  days: number;
  reason?: 'short_history' | 'few_days';
  age_days?: number;
}

/** What a topic usually does at this hour: what is produced into it, in msg/s. */
export interface TopicUsual {
  rate?: UsualFigure;
}

/** What a team owns on a cluster: counts, and the first names of each kind. */
export interface TeamOwnership {
  /** Empty for what no team owns. */
  name: string;
  topics: number;
  groups: number;
  principals: number;
  topic_names: string[] | null;
  group_names: string[] | null;
  principal_names: string[] | null;
  /** Its own channels, on top of the global ones. */
  channels?: ('webhook' | 'mail')[];
  /** What is written to its topics, msg/s; absent when the rates are not known. */
  rate?: number;
  /** How many of its principals no ACL names (a SCRAM account with none counts); absent when the ACLs are not readable. */
  principals_without_acl?: number;
}

/** What a group reads of a topic drawn, msg/s. */
export interface TeamFlowRead {
  topic: string;
  rate: number;
}

/** A group that reads the topics of a team: `team` is its own (absent: none), `other` is set when it is not the team drawn. */
export interface TeamFlowGroup {
  name: string;
  team?: string;
  other?: boolean;
  /** Read on all the topics of the team, the drawn or not. */
  rate: number;
  reads: TeamFlowRead[];
}

export interface TeamFlowTopic {
  name: string;
  rate: number;
}

/** The flow of one team (S-8); `name` is empty for what no team owns. The topics and the groups are the first ones, the others are counted. */
export interface TeamFlow {
  name: string;
  written: number;
  topics: TeamFlowTopic[];
  more_topics: number;
  groups: TeamFlowGroup[];
  more_groups: number;
}

export interface Teams extends Dated {
  items: TeamOwnership[] | null;
  none: TeamOwnership;
  /** How the ACLs were read, where the principals come from. */
  principals: SecurityState;
  /** The flow of each team, the configuration's order then what no team owns; null when the rates are not known (`flow_state` is `no_rates`). */
  flow: TeamFlow[] | null;
  flow_state: 'ok' | 'no_rates';
}

/** One line of the inventory of what the teams own. */
export interface TeamObject {
  type: 'topic' | 'group' | 'principal';
  name: string;
  /** Absent for what no team owns. */
  team?: string;
  /** msg/s: written for a topic, read for a group; absent for a principal and when it is not known. */
  rate?: number;
}

/** The objects of the teams, flat and paginated, with the facets of the two rows of tokens. */
export interface TeamObjects extends Dated {
  total: number;
  offset: number;
  /** Per type, with the team and the search but not the type. */
  counts: Record<'topic' | 'group' | 'principal', number>;
  /** Per team, with the type and the search but not the team; `none` is what no team owns. */
  teams: { name: string; n: number }[];
  none: number;
  principals: SecurityState;
  items: TeamObject[];
}

/** A note of the organization: what people wrote down, in Markdown, about a team, a cluster or neither. */
export interface Note {
  id: number;
  title: string;
  keywords: string[];
  /** Markdown; absent from the lists. */
  body: string;
  /** About this cluster, or about this team; both absent: a general note. */
  cluster?: string;
  team?: string;
  /** The last person who saved it. */
  author: string;
  created: number;
  updated: number;
}

export type NoteItem = Omit<Note, 'body'>;

/** What is sent to write a note. */
export type NoteBody = Pick<Note, 'title' | 'keywords' | 'body' | 'cluster' | 'team'>;

export interface NoteQuery {
  q?: string;
  cluster?: string;
  team?: string;
  /** Only the notes about neither a team nor a cluster. */
  general?: boolean;
  limit?: number;
  offset?: number;
}

export const flowApi = {
  /** The notes the person may read, the latest saved first. */
  notes: (f: NoteQuery, s?: AbortSignal) => get<{ total: number; offset: number; items: NoteItem[] | null }>('/notes', { ...f }, s),
  note: (id: number, s?: AbortSignal) => get<Note>(`/notes/${id}`, {}, s),
  noteAdd: (b: NoteBody) => post<Note>('/notes', b),
  noteSave: (id: number, b: NoteBody) => put<Note>(`/notes/${id}`, b),
  // A DELETE takes a body: the guard against forged requests wants one.
  noteDelete: (id: number) => send<void>('DELETE', `/notes/${id}`, {}),
  /** `at` is the date of a past view: the curve then reads only the slices finished at it. */
  curve: (c: string, kind: CurveKind, key: string, from: number, to: number, at?: number, s?: AbortSignal) =>
    get<{ points: CurvePoint[] | null }>(`/clusters/${enc(c)}/curve`, { kind, key, from, to, at }, s).then((r) => r.points ?? []),
  /** The band of the columns of a metric of a broker or of a host: none for a column with fewer than three measures. */
  curveSpread: (c: string, kind: CurveKind, key: string, from: number, to: number, at?: number, s?: AbortSignal) =>
    get<{ spread?: SpreadCol[] | null }>(`/clusters/${enc(c)}/curve`, { kind, key, from, to, at, spread: 1 }, s).then((r) => r.spread ?? []),
  /** `kind` of the keys of `of`: the partitions of a topic, or up to 200 named keys; `cols` columns over [from, to] (ms). */
  grid: (c: string, kind: CurveKind, of: { topic: string } | { keys: string[] }, from: number, to: number, cols: number, at?: number, s?: AbortSignal, by?: 'growth') =>
    get<Grid>(`/clusters/${enc(c)}/grid`, { kind, ...('topic' in of ? { topic: of.topic } : { key: of.keys }), from, to, cols, at, by }, s),
  /** The usual value of each hour of [from, to] (ms) for one series (`topic_end`, `group_commit`, `group_lag`, `group_total`), at Unix second `t`: an hour with no known usual has no point. */
  usualBand: (c: string, kind: CurveKind, key: string, from: number, to: number, s?: AbortSignal) =>
    get<{ speed: boolean; points: CurvePoint[] | null }>(`/clusters/${enc(c)}/usual-band`, { kind, key, from, to }, s).then((r) => r.points ?? []),
  /** The families, the topics or the groups of a list over a period, for its view Temporel: `from` and `to` in ms, `cols` columns; the filters of the list narrow the rows. */
  orgHeat: (c: string, q: { of: 'families' | 'topics' | 'groups'; by: OrgMeasure; unit?: 'msg' | 'bytes'; cols: number; from: number; to: number; family?: string; team?: string; tag?: string; q?: string }, at?: number, s?: AbortSignal) =>
    get<OrgHeat>(`/clusters/${enc(c)}/org-heat`, { ...q, at }, s),
  /** The flow from topics to groups: families by default, or zoomed on one name. */
  flow: (c: string, zoom: { family?: string; topic?: string; group?: string; group_family?: string; level?: string; view?: string; replication?: string; broker?: string; members?: string; q?: string; trouble?: string; vs?: string; series?: string; cols?: string; from?: string; to?: string }, at?: number, s?: AbortSignal) =>
    get<Flow>(`/clusters/${enc(c)}/flow`, { at, ...zoom }, s),
  /** The families of topics, the busiest first. */
  families: (c: string, q: ListQuery, s?: AbortSignal) => get<Page<Family>>(`/clusters/${enc(c)}/families`, { ...q }, s),
  /** What each team owns on a cluster, and what no team owns. */
  teams: (c: string, at?: number, s?: AbortSignal) => get<Teams>(`/clusters/${enc(c)}/teams`, { at }, s),
  /** The inventory of what the teams own (`team=-`: what no team owns). */
  teamObjects: (c: string, q: { type?: string; team?: string; q?: string; sort?: string; desc?: boolean; limit?: number; offset?: number }, at?: number, s?: AbortSignal) =>
    get<TeamObjects>(`/clusters/${enc(c)}/teams/objects`, { ...q, at }, s),
  /** The entries whose topic is gone. */
  orphans: (c: string, s?: AbortSignal) => get<Page<CatalogEntry>>(`/clusters/${enc(c)}/catalog`, { orphan: true, limit: 50 }, s),
};
