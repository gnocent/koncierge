// Types and calls of the domain "home" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import type { Judged } from './advice.ts';
import type { LagTrend } from './groups';
import { enc, get, post } from './http';
import type { Dated } from './common';
import type { RetentionDeadline } from './groups';
import type { ConfigAnswer, ConfigEntry, Readable } from './topics';
import type { ActionBody } from './actions';

/** What a broker holds of a configuration key; `absent` when its configuration was read and does not hold the key. */
export interface PeerValue {
  broker: number;
  value: string;
  absent?: boolean;
}
/** One key on which the brokers differ: `differ` lists the brokers off the majority (every broker on a tie, then `majority` is empty). */
export interface ConfigGap {
  key: string;
  majority?: string;
  majority_absent?: boolean;
  tie?: boolean;
  differ: PeerValue[];
  /** Another value than the majority, at the default of their release as the majority is: not set apart. */
  at_default?: PeerValue[];
}
/** GET /api/v1/clusters/{id}/brokers/config-gaps: `tracked` keys compared across `brokers` brokers whose settings were read, the oldest reading at `read_at`. */
export interface ConfigGaps {
  at: number;
  live: boolean;
  tracked: number;
  brokers: number;
  /** The brokers whose settings were read and compared: a broker that is not named was left out. */
  compared?: number[];
  read_at?: number;
  gaps: ConfigGap[];
}

export type SettingState = 'apart' | 'waiting' | 'same' | 'own' | 'default' | 'masked';
export type SettingDomain = 'security' | 'groups' | 'replication' | 'storage' | 'network' | 'topics' | 'broker';
/** Who holds a value of a key; `absent` when those brokers do not hold the key. */
export interface SettingHeld {
  value: string;
  absent?: boolean;
  brokers: number[];
}
/** A secret has no `value`, `readable`, `default` nor `held` (`state: masked`). */
export interface BrokerSetting {
  key: string;
  domain: SettingDomain;
  value?: string;
  readable?: Readable;
  source?: string;
  state: SettingState;
  /** The path of a key store: shown, never exported. */
  path?: boolean;
  /** Absent when Kafka did not say. */
  hot?: boolean;
  default?: string;
  /** What could give the value, what applies first; absent with a single origin. */
  synonyms?: SettingSynonym[];
  set_at?: number;
  /** `waiting` only, deduced from the history. */
  waits_since?: number;
  held?: SettingHeld[];
}
/** GET /api/v1/clusters/{id}/brokers/{b}/settings: `complete` is false when only some settings are given (a past date, no reading). */
export interface SettingSynonym {
  source: string;
  /** Only when it is read under another key, in the unit of that key. */
  name?: string;
  /** Absent for a secret. */
  value?: string;
}

export interface BrokerSettings {
  at: number;
  live: boolean;
  read_at?: number;
  failed?: { reason: 'denied' | 'unreachable'; at: number };
  right?: string;
  counts: Partial<Record<SettingState, number>>;
  complete: boolean;
  unsure?: string[];
  settings: BrokerSetting[];
}

/** One finalized feature of a cluster (KIP-584), at a level above 0: one that is not listed is at level 0. */
export interface ClusterFeature {
  name: string;
  level: number;
  /** The name of the level of `metadata.version` ("4.4-IV2") when it is known. */
  level_name?: string;
}

/** What GET /api/v1/clusters/{id}/summary says of the features: null when they could not be read (never an empty list made up). */
export interface ClusterFeatures {
  features: ClusterFeature[] | null;
  /** The quorum of the metadata (KRaft): its leader and its voters, dedicated controllers among them; absent when it was not read. */
  quorum?: { leader_id: number; voters: number[] | null; observers?: number[] | null };
}

/** The environments a cluster may declare, in the order of their priority. */
export const CLUSTER_ENVIRONMENTS = ['production', 'backup', 'preproduction', 'qualification', 'integration', 'development'] as const;
export type ClusterEnvironment = (typeof CLUSTER_ENVIRONMENTS)[number];

/** One configured cluster, as listed by GET /api/v1/clusters ({"items": [...]}). */
export interface ClusterSummary {
  id: string;
  name: string;
  /** The environment the cluster declares; `''` when it declares none. */
  environment: ClusterEnvironment | '';
  /** The rank of the environment, 1 (production) to 6 (development); 7 for a cluster that declares none: the lower, the sooner. */
  priority: number;
  /** The cluster is the in-process simulator, not a real Kafka. */
  sim: boolean;
  /** The role of the person on this cluster: only those where there is one are listed. */
  role: 'reader' | 'operator';
  /** The cluster takes changes; closed by default. */
  actions: boolean;
  /** The changes of the security (ACLs, SCRAM accounts, quotas) are open too, on top of the actions. */
  actions_security?: boolean;
  /** The writing of messages (message.produce) is open too, on top of the actions. */
  actions_produce?: boolean;
  /** On a cluster open to actions, the bounds its forms keep to. */
  guardrails?: Guardrails;
  /** The cluster could not start; the server log says why. */
  failed?: boolean;
  /** The names of the teams of the configuration, in its order: their tab and their filters show. Absent when there are none. */
  teams?: string[];
  /** The readers of the cluster see the contents of the messages (reading is on and open to them); absent when not. */
  messages_readers?: boolean;
  /** The cluster declares a Schema Registry: the schemas show. */
  schema_registry?: boolean;
  /** The cluster declares Kafka Connect clusters: the connectors show. */
  connect?: boolean;
  /** The cluster reads the agents of the metrics of its brokers or of its hosts: their metrics show. */
  agents?: boolean;
  /** The families of actions that the cluster submits to a second operator: "Submit for approval" shows, and the tab of the requests. Absent when none. */
  approval?: string[];
  /** The requests that wait and that the person can decide (not their own). Absent when none. */
  pending_approvals?: number;
  /** The requests under this cluster, whoever wrote them, decided ones included until they are purged: the tab of the requests shows when there are some, even with no family listed here (a replay onto a cluster that lists one). Absent when none. */
  approval_requests?: number;
  /** The date (ms Unix) of the first capture kept, 0 when there is none: a comparison that goes back further is out of the history. */
  history_from?: number;
  /** The objective of filling of the disks of the brokers, in percent (alerts.disk_target): from it a disk is a problem. */
  disk_target?: number;
  /** The share used (percent) of the fullest log directory of each broker in the last reading, with its date (ms). Absent before a first reading. */
  disk_percents?: { broker: number; percent: number; at: number }[];
  /** The date (ms) of the last reading of the cluster, the one its screens show; absent before a first reading. A cluster that no longer answers keeps its last. */
  read_at?: number;
}

/** Beyond one, a plan warns; it is refused when they are strict. */
export interface Guardrails {
  max_partitions: number;
  max_replication: number;
  /** The throttle of a job of moves, in MiB/s. */
  min_throttle_mib: number;
  max_throttle_mib: number;
  /** The most messages a replay may produce again. */
  max_replay_messages: number;
  strict: boolean;
}

/** One slice of a health timeline (time band). */
export type HealthStatus = 'green' | 'yellow' | 'red';

export interface Bucket {
  from: number;
  to: number;
  status?: HealthStatus | '';
  /** Nothing was read during the slice: the state is unknown. */
  unknown: boolean;
  /** Before the first capture or in the future: nothing was expected there. */
  no_history?: boolean;
  events: number;
  severe: number;
}

/** The agent of the metrics of a broker or of a host, as the collection last read it. */
export interface AgentState {
  /** The id of the broker, or the name of the host. */
  name: string;
  /** Where it is read, without any credential. */
  address: string;
  tried: boolean;
  ok: boolean;
  at?: number;
  ok_at?: number;
  /** When the current silence began. */
  since?: number;
  error?: string;
  /** The agent refused the credentials. */
  denied?: boolean;
  /** Metrics the last answer lacked. */
  missing?: string[];
  brokers?: number[];
  controller?: boolean;
}

export interface AgentSet {
  on: boolean;
  source?: string;
  items: AgentState[];
}

export interface Agents {
  brokers: AgentSet;
  hosts: AgentSet;
}

/** One metric of an agent: the latest value, the mean of the last 15 minutes and its trend. */
export interface MetricRow {
  metric: string;
  /** The mount point, the disk or the interface. */
  item?: string;
  unit: string;
  value: number | null;
  at?: number;
  avg_15m: number | null;
  trend?: 'rising' | 'falling' | 'steady';
  missing?: boolean;
}

/** The trend of a disk: the fullest log directory of a broker, or a file system of a host. */
export interface SaturationItem {
  scope: 'broker' | 'host';
  /** The broker id, or the host name. */
  name: string;
  /** The mount point of a file system of a host. */
  item?: string;
  brokers?: number[];
  /** full_in: the line reaches 100 % on full_at; insufficient_history: under 24 h of readings, no date. */
  status: 'full_in' | 'insufficient_history';
  /** The day (ms) the disk is full, the one date told everywhere (the nearer of the last day and the week); `full_basis` says which. */
  full_on?: number;
  full_basis?: 'day' | 'week';
  /** What the trend of the week alone says: days, and the day (ms). */
  days_left?: number;
  full_at?: number;
  /** The share of the disk (0 to 1) that the line fills in a day. */
  per_day?: number;
  /** The share taken in the last 24 hours: the pace of `full_on` when `full_basis` is `day`. */
  taken_day?: number;
  /** A broker with full_in: days to the day the line reaches the objective of filling, 0 when it is already over; target_at is that day (ms). */
  target_days?: number;
  target_at?: number;
}

export interface Saturation {
  at: number;
  /** alerts.saturation_days: a disk full within it is a problem. */
  days: number;
  items: SaturationItem[];
}

export interface MetricsAnswer {
  at: number;
  live: boolean;
  source?: string;
  broker?: number;
  host?: string;
  /** Only in the live view: the state of the agent. */
  state?: AgentState;
  items: MetricRow[];
  /** Metrics the agent lacks (a host). */
  lacking?: MetricRow[];
}

/** One broker of the grid of the bytes in; no `cells` when it has no agent. */
export interface HeatBroker {
  id: number;
  agent: boolean;
  /** Bytes per second, the mean of the hour. */
  cells?: (number | null)[];
  /** The last measure of the agent, bytes per second; null without agent or when it is older than 15 min. */
  now?: number | null;
}

/** The bytes in of the brokers, by rack, an hour a column over 72 h. */
export interface BytesInGrid {
  at: number;
  live: boolean;
  from: number;
  step: number;
  hours: number;
  /** The cluster reads the agents of its brokers; `with` of its `brokers` have a measure. */
  on: boolean;
  with: number;
  brokers: number;
  racks: { rack: string; brokers: HeatBroker[] }[] | null;
}

/** A list cut at 200 items, with its true length. */
export interface DiffList<T> {
  total: number;
  items?: T[];
}

export interface DiffBroker {
  id: number;
  host: string;
  rack: string;
}

/** What a broker gone held, and what remains of it. */
export interface DiffLoss extends DiffBroker {
  replicas: number;
  /** Replicas still assigned to it at the second date. */
  held_now: number;
  leaders: number;
  offline: number;
  under_min: number;
  lost: DiffList<{ topic: string; partition: number; leader: boolean; isr: number[] }>;
}

export interface DiffPartition {
  topic: string;
  partition: number;
  leader_from: number;
  leader_to: number;
  isr_from: number[] | null;
  isr_to: number[] | null;
  replicas_from: number[] | null;
  replicas_to: number[] | null;
}

/** Replicas that went from a broker to another (a negative id: no broker at that date). */
export interface DiffMove {
  from: number;
  to: number;
  count: number;
}

/** What a broker holds at one of the two dates. */
export interface DiffHeld {
  replicas: number;
  leaders: number;
}

/** A broker present at one of the two dates; a side is absent when it was not there. */
export interface DiffFigure extends DiffBroker {
  was?: DiffHeld;
  is?: DiffHeld;
  /** The last departure within the period (ms). */
  left_ms?: number;
  /** As on the map, only when the second date is the last reading. */
  stale_since?: number;
  values_at?: number;
}

/** A topic with the partitions whose replicas or leader changed (200 at most; `changed` is exact). */
export interface DiffTopic {
  name: string;
  partitions: number;
  changed: number;
  parts: { p: number; was: number[]; is: number[]; leader_from: number; leader_to: number }[];
}

/** What changed on a cluster between two dates. */
export interface TopologyDiff {
  /** The dates of the readings compared, the last one before each date asked, and the time between two collections, ms. */
  from_at?: number;
  to_at?: number;
  every_ms?: number;
  figures: DiffFigure[];
  /** Leaders that went from a broker to another, counted over all partitions. */
  leads?: DiffMove[];
  /** The topics that changed most, 10 at most. */
  topics: DiffList<DiffTopic>;
  brokers_joined: DiffList<DiffBroker>;
  brokers_left: DiffList<DiffBroker>;
  losses?: DiffLoss[];
  topics_created: DiffList<string>;
  topics_deleted: DiffList<string>;
  topic_configs: DiffList<{ name: string; changes: { key: string; from?: string; to?: string }[] }>;
  topic_partitions: DiffList<{ name: string; from: number; to: number }>;
  partitions: DiffList<DiffPartition>;
  leaders: number;
  isrs: number;
  replicas: number;
  moves?: DiffMove[];
  groups_created: DiffList<string>;
  groups_deleted: DiffList<string>;
  group_states: DiffList<{ name: string; from: string; to: string }>;
}

export interface Counts {
  brokers: number;
  topics: number;
  partitions: number;
  replicas: number;
  offline: number;
  under_replicated: number;
  under_min_isr: number;
  groups: number;
}

export type Severity = 'severe' | 'warn' | 'info';

export type IssueKind =
  | 'rack_lost'
  | 'machine_lost'
  | 'broker_lost'
  | 'broker_mute'
  | 'partitions_offline'
  | 'under_min_isr'
  | 'replicas_out_of_isr'
  | 'reassignment'
  | 'exposed_broker'
  | 'exposed_machine'
  | 'exposed_rack'
  | 'stopped_with_lag'
  | 'growing_lag'
  | 'group_late'
  | 'retention_risk'
  | 'no_reader'
  | 'producer_silent'
  | 'future_timestamp'
  | 'disk_full'
  | 'log_dir_offline'
  | 'disk_imbalance'
  | 'collection_failed'
  | 'collection_partial'
  | 'storage_failed'
  | 'move_paused'
  | 'replay_paused'
  | 'connector_failed'
  | 'connect_unreachable'
  | 'connector_dlq'
  | 'connect_worker_unusable'
  | 'connect_tasks_unassigned'
  | 'metadata_log_unreadable'
  | 'quorum_unreadable'
  | 'agent_silent'
  | 'host_agent_silent'
  | 'request_threads_saturated'
  | 'network_threads_saturated'
  | 'host_disk_full'
  | 'disk_saturation'
  | 'host_disk_saturation'
  | 'rule_crossed'
  | 'group_rebalancing'
  | 'group_member_lagging'
  | 'group_stuck'
  | 'controller_lost'
  | 'controllers_active'
  | 'group_emptied'
  | 'broker_fenced'
  | 'cert_expiring'
  | 'cluster_changed'
  | 'reading_incomplete'
  | 'group_no_position'
  | 'leaders_not_preferred'
  | 'group_coordinator_lost'
  | 'members_unbalanced'
  | 'eager_rebalances'
  | 'brokers_versions_mixed'
  | 'leadership_away'
  | 'streams_single_copy'
  | 'streams_not_compacted'
  | 'streams_not_purged'
  | 'registry_unreachable';

/** The certificate of an object of the problem `cert_expiring`, with the targets that end together. */
export type CertSource = 'broker' | 'controller' | 'registry' | 'connect' | 'agent' | 'client' | 'authority';

/** What an issue is about on the map. */
export interface IssueFocus {
  rack?: string;
  machine?: string;
  brokers?: number[];
  topics?: string[];
  groups?: string[];
}

/** What the eligible leader replicas say of the partitions of a problem. */
export interface IssueELR {
  /** Partitions that resume without loss as soon as one of the `brokers` is back (0 when none can). */
  resumable: number;
  /** The brokers awaited: the union of those ELR, sorted. */
  brokers: number[];
  /** Partitions whose ELR is empty and whose last known ELR is not (only the last known leader, or an unclean election, can reopen them). */
  emptied?: number;
}

/** controller_lost: how many voters of the metadata quorum answer, out of how many. */
export interface IssueQuorum {
  /** Absent when the quorum no longer answers its reading (`unread`): nobody knows. */
  responding?: number;
  voters: number;
  /** The quorum, read before, no longer answers while the brokers do: `voters` is what it had; the items are the controllers already silent before. */
  unread?: boolean;
}

/** cluster_changed: the id the history keeps, and the one the address answers with now. */
export interface IssueClusterChange {
  expected: string;
  received: string;
}

/** reading_incomplete: what the last reading of the topology lacks, and the other broker that still holds it (absent: no broker could confirm what the cluster holds). */
export interface IssueReading {
  /** The topics absent or short of partitions (0 at a first reading, which has nothing to compare with). */
  topics: number;
  /** The partitions missing in them. */
  partitions: number;
  broker?: number;
}

/** One line of "what is wrong". Kind and counts are data: the UI words them. */
export interface Issue {
  /** Stable from a reading to the next. */
  id: string;
  kind: IssueKind;
  severity: Severity;
  subject?: string;
  focus: IssueFocus;
  counts: {
    brokers?: number;
    partitions?: number;
    under_replicated?: number;
    under_min_isr?: number;
    offline?: number;
    lag?: number;
    /** The tasks of a connector that failed. */
    failed_tasks?: number;
    /** Entries a sink put in its dead letter queue in the last hour (connector_dlq). */
    dead_letters?: number;
  };
  /** broker_lost, partitions_offline, under_min_isr (Kafka 4.x): what the ELR say of their offline and under-min-ISR partitions; absent when the ELR was read for none. */
  elr?: IssueELR;
  /** controller_lost: the voters of the quorum that answer; the items are the dedicated controllers that do not (`since`: their last fetch, Unix ms). */
  quorum?: IssueQuorum;
  /** cluster_changed: the address answers for another Kafka cluster than the one the history keeps, since `since` (Unix ms). */
  cluster_change?: IssueClusterChange;
  /** reading_incomplete: what the reading lacks against what another broker still holds. */
  reading?: IssueReading;
  /** The objects concerned, worst first, at most 50; `total` tells how many. */
  /** rule_crossed with `rule.vs`: `reference` is what `reading` is compared with, `change` the variation in % that `rule.value` is the threshold of. */
  /** retention_risk: `overrun` partitions of the group already caught by the retention, `next` the nearest projected catch (first 10 groups). */
  /** group_no_position: the `topics` of the group (the item) on which it has members and no position, `value` counts them, `since` is the first reading of the pair (Unix ms). */
  /** group_stuck: `stalled` of its `of` partitions (the topics, when only the captures judge) do not move, since `since` (Unix ms); `value` is its lag. */
  /** cert_expiring: the `source` of the certificate and, for a file, what it serves (`for`); its `subject` and `role` in its chain (the one that ends first), its end `not_after` (Unix ms), `expired`, and the `group` of targets that end at the same minute (`name` is the first). */
  items?: { name: string; value?: number; reading?: number; added?: number[]; stalled?: number; of?: number; since?: number; stalled_topics?: boolean; topics?: string[]; verdict?: string; silence_ms?: number; longest_ms?: number; overrun?: number; next?: RetentionDeadline; source?: CertSource; for?: string; subject?: string; role?: 'leaf' | 'intermediate' | 'root'; not_after?: number; expired?: boolean; severe?: boolean; group?: { count: number; targets: string[] }; reference?: number; change?: number; trend?: LagTrend; net_pct?: number; drain_ms?: number; drain_at?: number; stopped?: boolean; cause?: string; broker?: number; partitions?: number[]; latest?: number }[];
  total: number;
  /** Live problems, on a root: the problems that coincide with it (not caused by it). */
  linked?: { id: string; touch: number; of: number }[];
  /** stopped_with_lag: how many of its groups have each verdict (`stopped`, `retention`, `unknown`), counted before the cut of the items; each item says its own `verdict`. */
  by_verdict?: Record<string, number>;
  since?: number;
  /** storage_failed only: `disk_full` when the write was refused for want of room (the `subject` is then the error as the system says it). */
  cause?: string;
  /** storage_failed with `cause: disk_full`: the data directory (`server.data_dir`, for the operators only) and the bytes still free there (absent when the system cannot tell). */
  disk?: { path?: string; free?: number };
  /** broker_mute only: the last cycle that heard the broker, the age of the figures shown of it (Unix ms). */
  values_at?: number;
  /** broker_lost and broker_fenced: how the lost brokers left (mixed when they differ; absent when a verdict is missing). */
  departure?: { how: 'clean' | 'abrupt' | 'mixed'; how_by?: 'shutdown' | 'fetch'; at: number };
  /** rule_crossed only: the threshold of alerts.rules (the subject is its name). The readings of the items are in its unit. */
  /** rule_crossed on the writes (slow_writes): what makes the writes wait, as the route of the writes says it. */
  writes?: { broker?: number; step: 'queue' | 'leader' | 'copies' | 'response'; waiting: number[] | null; mean_ms?: number; usual_ms?: number };
  rule?: { metric: string; op: '<' | '<=' | '>' | '>='; value: number; unit: string; for: number; vs?: '1h' | '1d' | 'peers'; floor?: number; and?: { metric: string; op: '<' | '<=' | '>' | '>='; value: number; unit: string }[] };
  /** cert_expiring only: how long before its end a certificate is told, in ms (alerts.certificates.warn). */
  within_ms?: number;
  /** The start of what went wrong, as the system says it: the trace of a connector that failed, why Connect does not answer. */
  detail?: string;
}

/** The layers of an entry of "what to do": what to check, what puts the risk aside now, what fixes it for good. */
export type RemedyLayer = 'check' | 'workaround' | 'fix';
/** Why a gesture is not prepared (yet): the pass has not seen the object, the sizes were not read, no broker has the room. */
export type RemedyReason = 'not_seen_yet' | 'sizes_unknown' | 'no_room';

/** One entry of the catalog of the remedies of a kind of problem; its text is the key `remedy.<code>`. */
export interface RemedyEntryBase {
  code: string;
  layer: RemedyLayer;
  /** The kind of action that Koncierge prepares for it; absent when there is none. */
  gesture?: string;
  /** The screen it points at (topic, group, crossing, broker, cluster, flow, events, moves, replays, connect, rules, health, rights) or an address. */
  link?: string;
  /** Done outside Koncierge: written, no button. */
  outside?: boolean;
}

/** The gesture of one object, or why there is none yet. */
export interface RemedyPrepared {
  /** The object (a group, a topic, a broker); empty for a gesture of the whole problem. */
  item?: string;
  kind?: string;
  /** The body of the action, as POST /actions/plan takes it. */
  body?: ActionBody;
  /** The page that opens it, under the cluster. */
  page?: string;
  /** The figures its text says. */
  params?: Record<string, string | number | boolean>;
  reason?: RemedyReason;
}

export interface RemedyEntry extends RemedyEntryBase {
  params?: Record<string, string | number | boolean>;
  gestures?: RemedyPrepared[];
  /** Objects past the fifth, which have no gesture. */
  more?: number;
}

/** A link of the team to what it does about a problem (alerts.procedures). */
export interface RemedyProcedure {
  kind?: string;
  label: string;
  url: string;
}

/** What GET /api/v1/clusters/{id}/remedies says of a problem, from the last pass that read the cluster. */
export interface Remedies {
  issue: string;
  kind: string;
  /** How the problem is counted; the entries are already in the order to read them. */
  class: 'problem' | 'risk' | 'operation';
  /** The date of that pass (ms); absent when none read the cluster. */
  pass_at?: number;
  /** A later pass did not read the cluster: these are the remedies of `pass_at`. */
  stale?: boolean;
  /** The last pass has not seen the problem yet: the text of the catalog, no figure, no gesture. */
  unseen?: boolean;
  /** A gesture of the box waits for an approval on this cluster. */
  approval?: boolean;
  entries: RemedyEntry[];
  /** The objects of the problem past the five that have a gesture. */
  more?: number;
  procedures: RemedyProcedure[];
  /** The caller operates the cluster and its actions are open. */
  can_act: boolean;
  act_reason?: 'role' | 'actions_closed';
}

/** One gesture asked by `code` and `item`: the body of the action and the page that opens it. */
export interface RemedyGesture {
  kind: string;
  body: ActionBody;
  page: string;
}

/** The catalog, without figures and without gestures (a view at a past date). */
export interface RemedyCatalog {
  items: { kind: string; entries: RemedyEntryBase[] }[];
}

export interface Issues extends Dated {
  counts: Counts;
  items: Issue[] | null;
  /** The work under way, live only: a reassignment, a limit of rate. Not problems. */
  operations?: FleetOperation[];
  /** False before the first reading of the cluster: the problems that need none, and no counts. */
  reading?: boolean;
}

/** The level of an object, judged on its own facts and computed once per view by the server. */
export interface ObjectLevel {
  state: 'ok' | 'warn' | 'bad' | 'mute';
  cause?: string;
}

export interface MapBroker {
  level?: ObjectLevel;
  id: number;
  host: string;
  port: number;
  /** Absent from the cluster while replicas still name it. True for an isolated broker too (`fenced`). */
  lost: boolean;
  /** Not in the metadata and still answering: isolated from its controller, not stopped (problem `broker_fenced`); `lost` is true as well. Absent otherwise and in a dated view. */
  fenced?: boolean;
  voter: boolean;
  quorum_leader: boolean;
  leaders: number;
  followers: number;
  out_of_isr: number;
  /** Replicas on their way to this broker, in a reassignment. */
  adding: number;
  replicas: number;
  bytes: number;
  /** -1 when unknown. */
  disk_total: number;
  disk_usable: number;
  /** What all the log directories hold, two on one disk counted once; absent while one is not read. */
  disk_size?: number;
  /** What they hold, by the same reading; absent with `disk_size`. */
  disk_used?: number;
  /** Every log directory, in bytes (-1 unknown); absent when not read. */
  dirs?: { dir: string; total: number; used: number; offline?: boolean; same_disk?: boolean }[];
  /** Lost brokers, on the map: the partitions it led at the last reading where it was there; absent when not found. */
  led_before?: number;
  /** While the collection sets the broker aside because it said nothing within a step (ms): the cycle that began its
   *  silence, and the date of the values shown, those of the last cycle that heard it. Absent otherwise, and in the past. */
  stale_since?: number;
  values_at?: number;
  /** In what the broker differs from its peers on the network (`domain`, `address`, `port`, `listeners`): a sign, not a problem. Absent when nothing does. */
  odd?: BrokerOdd[];
}

export interface MapMachine extends Judged {
  level?: ObjectLevel;
  name: string;
  lost: boolean;
  brokers: MapBroker[];
}

export interface MapRack extends Judged {
  level?: ObjectLevel;
  /** The rack; empty for a cluster without racks. */
  name: string;
  lost: boolean;
  machines: MapMachine[];
}

export interface ConfigState {
  at: number;
  every_ms: number;
  advice_ms: number;
}

/** Where the bytes of a broker come from: its agent that answers (exact), one that does not, or none. */
export type VolumeSource = 'agent' | 'agent_down' | 'none';

/** The bytes per second of a broker; `bytes_in` is exact from its agent, else estimated, `bytes_out` is the agent's alone. */
export interface BrokerVolume {
  id: number;
  source: VolumeSource;
  bytes_in?: number;
  bytes_in_estimated?: boolean;
  bytes_in_partial?: boolean;
  msgs_in_partial?: boolean;
  bytes_out?: number;
  /** What the broker usually does at this hour; absent without an agent. */
  usual?: { bytes_in?: BrokerUsualValue; bytes_out?: BrokerUsualValue };
  /** When the agent that does not answer went silent (ms). */
  since?: number;
}

export interface ClusterMap extends Dated {
  racks: MapRack[];
  counts: Counts;
  /** Among `counts.topics`, the technical ones. */
  technical?: number;
  /** Among `counts.groups`, those that nobody reads; absent when none is. */
  groups_stopped?: number;
  /** Messages a second of the whole cluster, known without an agent; `partial` says a floor. Absent before two readings. */
  rates?: { produce: number; produce_partial?: boolean; read?: number; read_partial?: boolean };
  /** The fullest broker: the scale of the bars. */
  max_replicas: number;
  /** Live only. */
  config?: ConfigState;
}

export type LotMeasureId = 'replicas' | 'leaders' | 'disk' | 'bytes_in' | 'bytes_out' | 'copied_in' | 'cpu' | 'ram';

/** One measure of a broker, a rack or a machine against its peers (counts, bytes per second, or parts from 0 to 1); a measure not read has no cell. */
export interface LotCell {
  value: number;
  estimated: boolean;
  /** Messages of unknown size are left out: the value is a floor. */
  partial?: boolean;
  /** Processor of a broker only: the agent of the broker says nothing, `value` is what its machine is busy with. */
  of_machine?: boolean;
  /** Processor of a broker only: what its machine is busy with, when it is read. */
  machine?: number;
  /** Times the median; absent without a median above 0. */
  times?: number;
  out?: 'over' | 'under';
  /** Over by the lot alone, a threshold apart. */
  uneven: boolean;
  level?: 'warn' | 'bad';
  habit?: { value: number; days: number };
}

export interface LotAgent {
  state: 'ok' | 'down' | 'none';
  since?: number;
}

export interface LotBroker {
  id: number;
  rack: string;
  machine: string;
  /** `empty` and `stale` keep their values, out of the median; `lost` and `fenced` have no cell. */
  state: 'ok' | 'empty' | 'stale' | 'lost' | 'fenced';
  lost_since?: number;
  /** An empty broker emptied on purpose, when its drain ended (ms); absent otherwise. */
  drained_at?: number;
  values_at?: number;
  agent?: LotAgent;
  host_agent?: LotAgent;
  cells: Partial<Record<LotMeasureId, LotCell>>;
}

export interface LotGroup {
  name: string;
  rack: string;
  brokers: number[];
  cells: Partial<Record<LotMeasureId, LotCell>>;
  /** By measure, the brokers without a value of now. */
  partial?: Partial<Record<LotMeasureId, number>>;
}

export interface LotMeasure {
  id: LotMeasureId;
  counted: number;
  /** Absent under 3 counted values: nobody stands out. */
  median?: number;
  lo?: number;
  hi?: number;
  max?: number;
  warn?: number;
  bad?: number;
  why?: 'rack_aware' | 'config_unread' | 'no_agent' | 'not_kept';
}

export type LotBy = 'broker' | 'rack' | 'machine';

/** GET /api/v1/clusters/{id}/brokers/lot: `brokers` with `by=broker`, `groups` otherwise. */
export interface BrokerLot extends Dated {
  by: LotBy;
  measures: LotMeasure[];
  brokers?: LotBroker[];
  groups?: LotGroup[];
  worst?: { id?: number; name?: string; measure: LotMeasureId };
  odd: (number | string)[];
}

export type Scope = 'rack' | 'machine' | 'broker';

export interface ExposedTopic {
  name: string;
  family?: string;
  partitions: number;
  offline: number;
  under_min_isr: number;
  /** Those the stop takes offline or under their minimum: not the ones that were before it. */
  offline_added: number;
  under_min_isr_added: number;
  /** Offline before the stop; absent when none. */
  offline_before?: number;
  under_replicated: number;
  leaders_moved: number;
}

export type ExchangeUnit = 'bytes' | 'msgs';
/** The exchanges narrowed to a family, a topic or a consumer group (one of them). */
export interface ExchangeOnly { family?: string; topic?: string; group?: string }

/** Who writes to the cluster, through which racks, and who reads it; rates per second, absent when not measured. A line `others` gathers those not named. */
export interface Exchanges extends Dated {
  unit: ExchangeUnit;
  traffic?: 'not_kept';
  total: { in?: number; read?: number; in_unmeasured?: number; read_unmeasured?: number; leaderless?: number; read_deduced?: boolean };
  families: { name: string; others?: boolean; topics: number; technical?: number; rate?: number; unmeasured?: number }[];
  groups: { name: string; others?: boolean; groups: number; rate?: number; state?: 'late' | 'stopped' | 'ok'; unmeasured?: number }[];
  racks: { name: string; rate?: number; unmeasured?: number; absent?: boolean; brokers: { id: number; rate?: number; unmeasured?: number; absent?: boolean }[] }[];
  to_rack: { family?: string; others?: boolean; rack: string; rate: number }[];
  from_rack: { group?: string; others?: boolean; rack: string; rate: number }[];
  /** `copies` replicas carried by the link, `out_of_sync` of them out of the ISR (absent from an older server). */
  copies: { from: string; to: string; /** Absent when no topic the link carries has a known rate. */ rate?: number; copies?: number; out_of_sync?: number }[];
}

/** What one broker holds of a topic; `bytes` is -1 when a size is not known. */
export interface PlaceTopic {
  name: string;
  family: string;
  led: number;
  copies: number;
  bytes: number;
}

export interface PlaceTopics extends Dated {
  brokers: { id: number; topics_total: number; topics: PlaceTopic[] }[];
}

export type PlaceScope = 'cluster' | Scope;

/** What the loss of a failure domain would do. Nothing is written. */
export interface Exposure extends Dated {
  scope: Scope;
  name: string;
  brokers: number[];
  offline: number;
  under_min_isr: number;
  offline_added: number;
  under_min_isr_added: number;
  /** Offline before the stop; absent when none. */
  offline_before?: number;
  under_replicated: number;
  leaders_moved: number;
  /** Who takes the leaders over, the one that takes most first. */
  takers: { broker: number; leaders: number }[];
  /** What is left of the metadata quorum; absent when it was not read. */
  quorum?: { voters: number; kept: number; need: number; unknown?: number };
  /** Topics with a copy on the domain: those listed, before the cut. */
  topics_hit?: number;
  /** Topics the stop itself takes offline or under their minimum, listed or not. */
  topics_lost?: number;
  /** Among them, those whose minimum of copies is not read. */
  min_unknown?: number;
  /** KRaft quorum not read, and the domain may hold controllers of it. */
  quorum_unread?: boolean;
  /** Topics whose partitions were not read: every count is then a floor. */
  topics_unread?: number;
  topics: ExposedTopic[] | null;
  topics_total: number;
}

/** What the loss of each failure domain would do, without the topics. */
export interface Exposures extends Dated {
  min_unknown?: number;
  racks: DomainExposure[];
  machines: DomainExposure[];
  brokers: DomainExposure[];
}

export type DomainExposure = Omit<Exposure, 'at' | 'live' | 'topics'>;

/** The role of a replica in its partition. */
export type ReplicaRole = 'leader' | 'follower' | 'out_of_isr' | 'adding';

/** One replica held by a broker. */
export interface Replica {
  topic: string;
  partition: number;
  role: ReplicaRole;
  moving?: boolean;
  size?: number;
  family?: string;
  /** The messages per second written to the partition (live only). */
  rate?: number;
}

export interface LogDir {
  broker: number;
  dir: string;
  total: number;
  usable: number;
  err?: string;
  /** What the directory holds (live, when the sizes are read): replicas, those it leads, bytes. */
  replicas?: number;
  led?: number;
  bytes?: number;
  /** Another directory of the broker is, by its figures, on the same disk. */
  same_disk?: boolean;
  offline?: boolean;
}

/** The usual of a broker's measure at this hour (`reason` says why there is none). */
export interface BrokerUsualValue {
  value?: number;
  now?: number;
  days: number;
  reason?: 'short_history' | 'few_days';
  age_days?: number;
}

/** How a broker left: clean or unknown for a departure told by the journal, and by what. */
export type RunHow = 'clean' | 'abrupt' | 'unknown';
export type RunHowBy = 'shutdown' | 'fetch';

/** A departure of a broker and, once it came back, its return (a departure without return has no `back_at` and is not counted). */
export interface RunLine {
  left_at?: number;
  back_at?: number;
  down_ms?: number;
  how?: RunHow;
  how_by?: RunHowBy;
  /** All its copies back in the ISR, and leading again (ms); absent when not measured. */
  synced_at?: number;
  led_at?: number;
  release?: { from: string; to: string };
}

/** Medians of the clean stops, of this broker or of the others when it has none; a duration never measured is absent. */
export interface RunUsual {
  down_ms?: number;
  sync_ms?: number;
  lead_ms?: number;
  runs: number;
  of: 'self' | 'others';
}

/** Where a broker that is not in place stands. */
export interface RunNow {
  phase: 'away' | 'catching';
  left_at?: number;
  back_at?: number;
  in_sync: number;
  partitions: number;
  missing_bytes?: number;
}

/** The life of a broker: `restarts_24h` is absent when the log of the metadata is not read (never 0 then); `at_least`: the count is a floor. */
export interface BrokerRuns extends Dated {
  live: boolean;
  state: 'not_declared' | 'denied' | 'failing' | 'live';
  restarts_24h?: number;
  at_least?: boolean;
  /** The latest stretch of the log of the metadata that was not read in the 24 hours, when its bounds are known (ms). */
  gap_from?: number;
  gap_to?: number;
  /** Where what is known starts (ms): 90 days back, or later when less is kept. */
  from?: number;
  started_at?: number;
  items: RunLine[];
  usual?: RunUsual;
  now?: RunNow;
}

/** The change of log directories at the return of a broker, and what the replicas still out of the ISR cost. */
export interface DirsChange {
  at: number;
  before: number;
  now: number;
  added: number;
  removed: number;
  offline?: boolean;
  replicas: number;
  gap?: number;
  unknown?: number;
  eta_seconds?: number;
}

export interface BrokerDetail extends Dated, MapBroker, Judged {
  rack: string;
  machine: string;
  config?: Record<string, string>;
  log_dirs: LogDir[] | null;
  items: Replica[] | null;
  /** The topics that hold the most bytes on the broker; `share` in percent. Absent when the directories are not read. */
  largest_topics?: { topic: string; share: number }[];
  /** Who the broker is on the network; absent when nothing was read. */
  identity?: BrokerIdentity;
  /** The lag of the groups on the partitions the broker leads (messages) and the messages per second that retention removed from them; live only, absent when not known. */
  led_lag?: number;
  deleted_rate?: number;
}

/** What sets a broker apart from its peers. */
export type BrokerOdd = 'domain' | 'address' | 'port' | 'listeners';

/** An address that a broker announces; `ip` says that `host` is an address, not a name. */
export interface BrokerListener {
  name: string;
  host: string;
  port: number;
  protocol?: string;
  ip?: boolean;
}

/** `source`: `advertised` (advertised.listeners), `listeners` (listeners, the first not set), `collected` (the address of the collection: the keys were not read). */
export interface BrokerIdentity {
  source: 'advertised' | 'listeners' | 'collected';
  listeners: BrokerListener[];
  /** The listener of the replication between brokers, absent when not read. */
  inter?: string;
  odd?: BrokerOdd[];
}

export type InsideMeasure = 'disk' | 'growth' | 'msgs' | 'bytes';
/** What a partition is once the broker is stopped; absent when it stays open. */
export type ReplicaAfter = 'closed' | 'offline';
export type ReplicaMeasure = 'size' | 'produced' | 'growth';

/** One replica that the broker holds. A field that is not measured is absent; dates in ms, sizes in bytes. */
export interface ReplicaRow {
  id: number;
  role?: ReplicaRole;
  leader?: number;
  others: number[];
  left: number;
  after?: ReplicaAfter;
  /** The same state today, before any stop. */
  was?: ReplicaAfter;
  next?: number;
  size?: number;
  /** Production of the partition: messages per second, bytes with `unit`. */
  rate?: number;
  moving?: boolean;
  dir?: string;
  growth?: number;
  change?: 'arrived' | 'led';
  out_since?: number;
  keep?: number[];
  apart?: ReplicaMeasure[];
}

export interface ReplicaTopic {
  /** With a comparison: what it weighed here then and weighs now, both deduced alike (bytes); absent when not measured. */
  bytes_before?: number;
  bytes_now?: number;
  topic: string;
  family: string;
  /** Absent when not read. */
  min_isr?: number;
  retention_ms?: number;
  /** Partitions held at `then` and no longer. */
  gone?: number[];
  replicas: ReplicaRow[];
}

export interface ReplicaPeer {
  id: number;
  rack: string;
  machine: string;
  lost?: boolean;
  /** Absent with `gets` and `late` when the roles of the broker are not known. */
  sends?: number;
  gets?: number;
  late?: number;
  replicas: number;
}

export type ReplicaAxis = 'size' | 'growth' | 'produced';

export interface ReplicaTimeRow {
  /** Topic or family; empty for `others`. */
  key: string;
  kind: 'topic' | 'family' | 'others';
  topics: number;
  replicas: number;
  leaders?: number;
  now?: number;
  max?: number;
  /** A cell is null when nothing was measured; absent from a row of `produced` without a leader here. */
  values?: (number | null)[];
  before?: (number | null)[];
  /** Unix ms. */
  out_from?: number;
}

export interface ReplicaTime {
  at: number;
  by: ReplicaAxis;
  from: number;
  to: number;
  cols: number;
  rows: ReplicaTimeRow[];
}

export interface ReplicaSummary {
  replicas: number;
  topics: number;
  leaders?: number;
  copies?: number;
  late?: number;
  late_since?: number;
  /** Copies out of the ISR that no event dates: `late_since` does not speak of them. */
  late_undated?: number;
  late_source?: number;
  keep?: number[];
  moving: number;
  bytes?: number;
  bytes_unknown: number;
  rate?: number;
  /** Of the replicas held at `then` and still; what came and left since is in the two below. */
  growth?: number;
  arrived_bytes?: number;
  gone_bytes?: number;
  /** Replicas that stay led in topics whose min.insync.replicas is not read: not counted in `stays`. */
  min_unread?: number;
  stays: number;
  closed: number;
  offline: number;
  closed_now: number;
  offline_now: number;
  heavy?: { topic: string; share: number; partition: number; partition_share: number };
  top?: { by: ReplicaMeasure; topic: string; partition: number; value: number }[];
}

/** The replicas of a broker. */
export interface BrokerReplicas {
  at: number;
  live: boolean;
  state: 'up' | 'lost' | 'mute' | 'isolated' | 'returned';
  since?: number;
  disk?: { total: number; used_ratio: number };
  groups?: number;
  then: number;
  then_missing?: boolean;
  oldest_at?: number;
  /** The sizes are deduced, not read in the directories. */
  estimated: boolean;
  /** The broker is gone and what it held before is not found: no roles. */
  before_missing?: boolean;
  summary: ReplicaSummary;
  /** With `dir`: the same sums on the whole broker, which a stop takes. */
  whole?: ReplicaSummary;
  /** Absent with `brief`, as `topics`. */
  brokers?: ReplicaPeer[];
  topics?: ReplicaTopic[];
}

export type InsideCmp = 'hour' | 'day' | 'week';
/** What changed for a topic between two dates. */
export type InsideChange = 'arrived' | 'gone' | 'grew' | 'shrank';

/** A topic of the inside of a broker (disk and growth). */
export interface InsideTopic {
  topic: string;
  replicas: number;
  replicas_before: number;
  led: number;
  led_before: number;
  bytes: number;
  bytes_before: number;
  share: number;
  share_before: number;
  growth?: number;
  growth_share?: number;
  /** Replicas whose size is not read: `bytes` counts the others. */
  unknown?: number;
  estimated?: boolean;
  change?: InsideChange;
  led_arrived?: boolean;
  /** retention.ms of the topic, -1 for no limit, absent when not read. */
  retention_ms?: number;
}

/** A replica of the topic asked for. `role` is empty when the broker no longer holds it. */
export interface InsideRow {
  topic: string;
  partition: number;
  role?: ReplicaRole;
  led: boolean;
  present: boolean;
  present_before: boolean;
  led_before: boolean;
  bytes: number;
  bytes_before: number;
  known: boolean;
  known_before: boolean;
  estimated?: boolean;
}

export interface InsideOthers {
  count: number;
  bytes?: number;
  share: number;
  /** The part of the growth of the broker taken by these topics (measure growth), 0 to 100. */
  growth_share?: number;
  growth?: number;
}

/** A replica out of the ISR: its gap to the leader in bytes, an estimate. `catching`: the gap closes; `stalled`; `measuring`: no earlier reading; `unknown`. */
export type GapState = 'measuring' | 'catching' | 'stalled' | 'unknown';
export interface ReplicaGap {
  topic: string;
  partition: number;
  leader: number;
  state: GapState;
  gap?: number;
  gap_before?: number;
  /** Bytes per second by which the gap closes. */
  rate?: number;
  eta_seconds?: number;
}

export interface BrokerMove {
  topic: string;
  partition: number;
  direction: 'in' | 'out';
  /** -1 when a size is not read. */
  copied: number;
  to_copy: number;
}

export interface InsideJob {
  id: number;
  state: string;
  eta_state?: string;
  end_ms?: number;
  end_low_ms?: number;
  end_high_ms?: number;
}

/** What the reassignments in progress do to the broker (live only). */
export interface InsideMoves {
  in: number;
  out: number;
  copied: number;
  to_copy: number;
  free: number;
  /** Bytes per second that the incoming replicas gained between two readings. */
  rate?: number;
  items?: BrokerMove[];
  /** The rate of the throttle of replication of the broker, bytes per second. */
  throttle?: number;
  job?: InsideJob;
  /** No job of Koncierge brings these replicas: the reassignment was started elsewhere. */
  outside?: boolean;
}

/** The inside of a broker, by disk or growth. */
export interface BrokerInside extends Dated {
  measure: 'disk' | 'growth';
  /** Replicas out of the ISR after a change of directories (under 24 h). */
  dirs_change?: DirsChange;
  cmp?: InsideCmp;
  then?: number;
  then_missing?: boolean;
  /** The oldest capture kept, when none holds the date asked for. */
  oldest_at?: number;
  estimated?: boolean;
  /** The sizes were not read (rights): none is told, none is 0. */
  sizes_unknown?: boolean;
  total: number;
  total_before?: number;
  grown?: number;
  shrunk?: number;
  replicas: number;
  unknown?: number;
  topics: InsideTopic[];
  others?: InsideOthers;
  /** Topics that lost bytes (growth). */
  shrinking?: InsideTopic[];
  partitions?: InsideRow[];
  out_of_isr?: ReplicaGap[];
  moves?: InsideMoves;
}

export interface WriteTopic {
  topic: string;
  led: number;
  led_before: number;
  rate: number;
  rate_before: number;
  share: number;
  share_before: number;
  unknown?: number;
  change?: InsideChange;
  led_arrived?: boolean;
  retention_ms?: number;
}

export interface WriteRow {
  topic: string;
  partition: number;
  rate: number;
  known: boolean;
  share: number;
}

/** The write that a broker receives (messages or bytes per second), by topic. `not_kept`: the series of the ends no longer hold that date. */
export interface BrokerWrite extends Dated {
  measure: 'msgs' | 'bytes';
  cmp?: InsideCmp;
  then?: number;
  then_missing?: boolean;
  oldest_at?: number;
  estimated?: boolean;
  traffic?: 'not_kept';
  traffic_then?: 'not_kept';
  total: number;
  total_before?: number;
  /** Partitions led at either date whose rate is not measured: the totals miss them. */
  unknown?: number;
  led: number;
  topics: WriteTopic[];
  others?: InsideOthers;
  partitions?: WriteRow[];
  /** The keys (`topic/partition`) of the partitions that receive the most: the lines of the view in time. */
  heat_keys?: string[];
}

export type ImpactMode = 'potential' | 'real';
export type ImpactState = 'up' | 'lost' | 'mute' | 'isolated' | 'returned';

export interface BrokerGroup {
  group: string;
  partitions: number;
  leaders: number;
  lag: number;
  lag_known: boolean;
  coordinator: boolean;
}

export interface CoordinatedGroup {
  group: string;
  /** The coordinator now, -1 when the group is no longer known. */
  now: number;
  moved: boolean;
}

export interface ReturnedBroker {
  left_at: number;
  joined_at: number;
  out_of_isr: number;
  leaders_lost: number;
  preferred: number;
}

/** What depends on a broker: what its loss would do (potential) or what its absence did (real). */
export interface BrokerImpact extends Dated {
  state: ImpactState;
  modes: ImpactMode[];
  /** The mode was chosen by the state of the broker. */
  auto?: boolean;
  since?: number;
  /** The date of the cluster it is compared with. */
  before?: number;
  mode: ImpactMode;
  before_missing?: boolean;
  offline: number;
  under_min_isr: number;
  /** Topics of the broker whose minimum of copies is not read: `under_min_isr` is then a floor. */
  min_unknown?: number;
  under_replicated: number;
  leaders_moved: number;
  topics?: ExposedTopic[];
  topics_total: number;
  groups?: BrokerGroup[];
  coordinated?: CoordinatedGroup[];
  returned?: ReturnedBroker;
}

/** What a cluster of the fleet is: ok, or one of the four states that are not problems (nothing is said of the cluster). */
export type FleetState = 'ok' | 'unreachable' | 'never' | 'reading' | 'failed';
export const FLEET_SORTS = ['sick', 'env', 'name', 'activity'] as const;
export type FleetSort = (typeof FLEET_SORTS)[number];

/** The problems of a cluster by level (severe: high, warn: medium, info: low) and the risks to come, which are not counted with them. */
export interface FleetCounts {
  severe: number;
  warn: number;
  info: number;
  upcoming: number;
}

export interface FleetResorption {
  group: string;
  lag: number;
  eta_ms: number;
  topic?: string;
  read?: number;
  produced?: number;
}

/** Work in progress: a reassignment under way, a limit of rate on brokers. Neither counted nor an action. */
export interface FleetOperation {
  kind: 'declared' | 'reassignment' | 'throttle';
  /** For `declared`: the operation (its number and kind), the units followed out of the total, the advice of the moment, the unit it names and the problems it expects. */
  operation?: number;
  op?: string;
  advice?: string;
  advice_unit?: string;
  advice_reserve?: boolean;
  expected?: number;
  partitions?: number;
  topics?: number;
  job?: number;
  done?: number;
  of?: number;
  percent?: number;
  /** The estimate of the end of the job of Koncierge, the figure of its page: an estimate, never a promise. */
  eta_state?: 'measuring' | 'running' | 'paused' | 'stalled' | 'bytes_unknown' | 'interrupted' | 'partial';
  end_ms?: number;
  end_low_ms?: number;
  end_high_ms?: number;
  /** The reassignment was started outside Koncierge: its progress and its end are not known. */
  external?: boolean;
  /** Bytes per second. */
  rate?: number;
  brokers?: number[];
}

export interface FleetSummary {
  racks?: number;
  /** Messages per second written and read, as the overview says them. */
  produce?: number;
  read?: number;
  storage?: { used: number; total: number };
  replication?: number;
  /** The level of `metadata.version`, which only a KRaft cluster has. */
  version?: string;
  /** The versions the brokers run, the newest first: several during a rolling upgrade; absent when none was read. */
  kafka?: string[];
  /** The share of the partitions led away from their preferred replica, in percent (one decimal), while the problem stands. */
  leaders_off?: number;
  /** Three groups at most; resorbing_more counts the others. */
  resorbing?: FleetResorption[];
  resorbing_more?: number;
  connect?: { clusters: number; unread: number; unreachable: number; connectors: number; failed: number };
  registry?: { state: 'ok' | 'unreachable' | 'unusable' | 'unread' | 'not_started'; status?: number; detail?: string };
}

export interface FleetItem {
  id: string;
  name: string;
  sim: boolean;
  environment: ClusterEnvironment | '';
  priority: number;
  role: 'reader' | 'operator';
  state: FleetState;
  partial?: boolean;
  counts: FleetCounts;
  /** Points of attention of an ok cluster: high and medium problems and risks to come, without the low ones. */
  attention: number;
  totals: Counts;
  /** Topics and partitions without the internal ones; absent without a topology in memory (`totals` then counts the internal ones). */
  logical?: { topics: number; technical?: number; partitions: number };
  summary: FleetSummary;
  /** For a cluster that is not ok, the date of the reading that `summary` comes from (Unix ms). */
  summary_at?: number;
  /** Never sent: what `summary` was at `summary_at`, set aside by the screen of the fleet (`currentSummary`). */
  last?: FleetSummary;
  /** The level of the cluster: the worst of its objects; mute while it is read, bad when it cannot be reached. */
  level?: ObjectLevel;
  last_contact?: number;
  attempt_at?: number;
  error?: string;
  /** When the memo that the block is made of was made, and since when the pass that makes it fails (what is shown is then old). */
  memo_at?: number;
  failing_since?: number;
  found?: 'identity' | 'lines';
  /** The strip of the levels over the span asked; absent without a history. */
  levels?: FleetLevels;
}

export type FleetSpan = '24h' | '7d';
export interface FleetLevelSlot {
  level: '' | 'unreachable' | 'high' | 'medium' | 'low';
  no_history?: boolean;
}
export interface FleetLevels {
  span: FleetSpan;
  from_ms: number;
  to_ms: number;
  slots: FleetLevelSlot[];
}

export interface FleetEnv {
  environment: ClusterEnvironment | 'none';
  clusters: number;
  severe: number;
  unreadable: number;
}

export interface FleetTotals extends FleetCounts {
  clusters: number;
  unreachable: number;
  never: number;
  reading: number;
  failed: number;
}

/** A line of a block: a problem or a risk to come. */
export interface FleetLine extends Issue {
  class: 'problem' | 'risk';
}

export interface FleetBlock {
  id: string;
  lines: FleetLine[];
  operations: FleetOperation[];
  summary: FleetSummary;
  summary_at?: number;
  band: Bucket[];
  /** In msg/s over the span asked: 48 points of 30 min over 24 h, 56 of 3 h over 7 d, the last ending now; null where nothing was measured. Absent while being computed. */
  rates?: FleetRates;
  /** Why `rates` is absent. */
  rates_state?: 'computing' | 'unavailable';
  /** Racks, hosts and brokers of the last reading kept in memory; absent before a first reading. */
  topology?: FleetTopology;
}

export interface FleetRates {
  /** The end of the last point (Unix ms). */
  to?: number;
  produced: (number | null)[];
  read: (number | null)[];
  /** The same in bytes/s, estimated from the mean size of the messages; null where no topic of a known size moved. Absent when no size is known (or from an older server). */
  produced_bytes?: (number | null)[];
  read_bytes?: (number | null)[];
  /** Some topics that moved have no known size: the bytes are floors. */
  produced_bytes_partial?: boolean;
  read_bytes_partial?: boolean;
}

export interface FleetTopologyBroker {
  id: number;
  /** False when the collection set the broker aside (it is silent). */
  online: boolean;
  /** Share used (0-100) of its fullest log directory; absent when not known. */
  disk?: number;
}

export interface FleetTopology {
  /** A cluster that declares no rack has one rack whose name is empty. */
  racks: { name: string; hosts: { name: string; brokers: FleetTopologyBroker[] }[] }[];
}

/** A line of the next actions; a cluster that cannot be seen has the kinds cluster_unreachable, cluster_failed and cluster_never. */
export interface FleetAction extends Omit<Issue, 'kind'> {
  kind: IssueKind | 'cluster_unreachable' | 'cluster_failed' | 'cluster_never';
  cluster: string;
  cluster_name: string;
  environment: ClusterEnvironment | '';
  priority: number;
  /** severe: high, upcoming: risk to come, warn: medium, info: low. */
  level: 'severe' | 'upcoming' | 'warn' | 'info';
  unseen?: boolean;
  critical?: boolean;
  last_contact?: number;
}

export interface Fleet {
  items: FleetItem[];
  fleet: FleetTotals;
  environments: FleetEnv[];
  actions: { items: FleetAction[]; total: number };
}

export interface FleetQuery {
  /** Environments to keep; `none` is the clusters that declare none. */
  env?: string[];
  q?: string;
  sort?: FleetSort;
  limit?: number;
  span?: FleetSpan;
}

/** The live reading of the disk of a broker, shared by the screens that ask for it within a few seconds (no signal: each caller checks its own). */
const sharedDisk = new Map<string, { at: number; read: Promise<unknown> }>();
const SHARED_DISK_MS = 3000;

export const homeApi = {
  /** The fleet for the home screen: read from the memo of the server, no cluster is asked. */
  fleet: (p: FleetQuery = {}, s?: AbortSignal) => get<Fleet>('/fleet', { env: p.env, q: p.q, sort: p.sort, limit: p.limit, span: p.span }, s),
  /** The bodies of the blocks in view (60 at most): an identifier without a role is not in the answer. */
  fleetBlocks: (ids: string[], s?: AbortSignal, span?: FleetSpan) => get<{ blocks: FleetBlock[] }>('/fleet/blocks', { ids: ids.join(','), span }, s).then((r) => r.blocks),
  clusters: (s?: AbortSignal) => get<{ items: ClusterSummary[] | null }>('/clusters', {}, s).then((r) => r.items ?? []),
  /** Health timeline of a cluster over [from, to], in `buckets` slices. */
  timeline: (c: string, from: number, to: number, buckets: number, s?: AbortSignal) =>
    get<{ items: Bucket[] | null }>(`/clusters/${enc(c)}/timeline`, { from, to, buckets }, s).then((r) => r.items ?? []),
  /** What changed between two dates. */
  diff: (c: string, from: number, to: number, s?: AbortSignal) => get<TopologyDiff>(`/clusters/${enc(c)}/diff`, { from, to }, s),
  /** The bytes in of the brokers, hour by hour over 72 h. */
  bytesInGrid: (c: string, at?: number, s?: AbortSignal) => get<BytesInGrid>(`/clusters/${enc(c)}/brokers/bytes-in-grid`, { at }, s),
  /** The finalized features of the cluster (summary); `features` is null when they could not be read, and always at a date in the past. */
  features: (c: string, at?: number, s?: AbortSignal) => get<ClusterFeatures>(`/clusters/${enc(c)}/summary`, { at }, s),
  /** The agents of the metrics of the brokers and of the hosts, and whether they answer. */
  agents: (c: string, s?: AbortSignal) => get<Agents>(`/clusters/${enc(c)}/agents`, {}, s),
  /** What is wrong at a date (absent: the latest reading). */
  issues: (c: string, at?: number, s?: AbortSignal) => get<Issues>(`/clusters/${enc(c)}/issues`, { at }, s),
  /** What to do about a problem (`issue` is its id), from the last pass that read the cluster. */
  remedies: (c: string, issue: string, s?: AbortSignal) => get<Remedies>(`/clusters/${enc(c)}/remedies`, { issue }, s),
  /** One gesture of an entry, for one object (empty for a gesture of the whole problem); nothing is written. */
  remedyGesture: (c: string, issue: string, code: string, item: string, s?: AbortSignal) => get<RemedyGesture>(`/clusters/${enc(c)}/remedies`, { issue, code, item }, s),
  /** The catalog of the remedies of a kind of problem (all kinds without `kind`): the text for a view at a past date. */
  remedyCatalog: (kind?: string, s?: AbortSignal) => get<RemedyCatalog>('/remedies/catalog', { kind }, s),
  map: (c: string, at?: number, s?: AbortSignal) => get<ClusterMap>(`/clusters/${enc(c)}/map`, { at }, s),
  /** Simulated loss of a failure domain; nothing is written on the cluster. */
  exposure: (c: string, scope: Scope, name: string, at?: number, s?: AbortSignal) => get<Exposure>(`/clusters/${enc(c)}/exposure`, { at, scope, name }, s),
  exposureAll: (c: string, at?: number, s?: AbortSignal) => get<Exposures>(`/clusters/${enc(c)}/exposure`, { at, scope: 'all' }, s),
  /** The brokers, racks or machines against one another, measure by measure. */
  brokerLot: (c: string, by: LotBy, at?: number, s?: AbortSignal) => get<BrokerLot>(`/clusters/${enc(c)}/brokers/lot`, { at, by }, s),
  brokersVolume: (c: string, s?: AbortSignal) => get<Dated & { volume?: BrokerVolume[] }>(`/clusters/${enc(c)}/brokers`, {}, s),
  /** Without `items`, the list of the replicas is left out (`items` null). */
  broker: (c: string, id: number, at?: number, s?: AbortSignal, items = true) => get<BrokerDetail>(`/clusters/${enc(c)}/brokers/${id}`, { at, items: items ? undefined : 'false' }, s),
  /** The departures and returns of a broker over 15 days, and the count of the last 24 hours. */
  brokerRuns: (c: string, id: number, at?: number, s?: AbortSignal) => get<BrokerRuns>(`/clusters/${enc(c)}/brokers/${id}/runs`, { at }, s),
  /** The metrics of the agent of a broker; the error code no_metrics says that the cluster reads none. */
  brokerMetrics: (c: string, id: number, at?: number, s?: AbortSignal) => get<MetricsAnswer>(`/clusters/${enc(c)}/brokers/${id}/metrics`, { at }, s),
  /** The metrics of the agent of a host (the node_exporter of a machine of the map). */
  hostMetrics: (c: string, host: string, at?: number, s?: AbortSignal) => get<MetricsAnswer>(`/clusters/${enc(c)}/hosts/${enc(host)}/metrics`, { at }, s),
  /** Who exchanges with whom, in bytes per second unless `unit` is `msgs`. */
  exchanges: (c: string, unit?: ExchangeUnit, at?: number, s?: AbortSignal, only?: ExchangeOnly) => get<Exchanges>(`/clusters/${enc(c)}/exchanges`, { at, unit, ...only }, s),
  /** The first topics (3, `top` from 0 to 20) of each broker of a place, sorted by the partitions led unless `by` says otherwise. */
  placeTopics: (c: string, p: { scope?: PlaceScope; name?: string; by?: 'led' | 'bytes' | 'copies'; top?: number; at?: number }, s?: AbortSignal) =>
    get<PlaceTopics>(`/clusters/${enc(c)}/place/topics`, { at: p.at, scope: p.scope, name: p.name, by: p.by, top: p.top }, s),
  /** When the disks will be full, by the trend of the last days; the error code no_projection says that alerts.saturation_days is 0. */
  saturation: (c: string, s?: AbortSignal) => get<Saturation>(`/clusters/${enc(c)}/saturation`, {}, s),
  /** What a broker holds and what it receives, by topic (disk, growth, msgs, bytes), now or against an hour, a day, a week before (`then`: another date, ms, in place of that one); `topic` adds its partitions. */
  brokerInside: <M extends InsideMeasure>(c: string, id: number, p: { measure: M; cmp?: InsideCmp; topic?: string; at?: number; then?: number; dir?: string }, s?: AbortSignal) => {
    const read = (sig?: AbortSignal) =>
      get<M extends 'msgs' | 'bytes' ? BrokerWrite : BrokerInside>(`/clusters/${enc(c)}/brokers/${id}/inside`, { at: p.at, measure: p.measure, cmp: p.cmp, topic: p.topic, then: p.then, dir: p.dir }, sig);
    // The live disk of the broker is wanted by the inside and by the replication under way: one reading serves both for a few seconds.
    if (p.measure !== 'disk' || p.at !== undefined || p.cmp || p.topic || p.then || p.dir) return read(s);
    const key = `${c}/${id}`;
    const hit = sharedDisk.get(key);
    if (hit && Date.now() - hit.at < SHARED_DISK_MS) return hit.read as ReturnType<typeof read>;
    const fresh = { at: Date.now(), read: read() as Promise<unknown> };
    fresh.read.catch(() => sharedDisk.delete(key));
    sharedDisk.set(key, fresh);
    return fresh.read as ReturnType<typeof read>;
  },
  /** What a broker holds, with whom it shares it and what a stop would cost; `then` (ms) replaces the date of `cmp`, `brief` leaves out `brokers` and `topics`. */
  brokerReplicas: (c: string, id: number, p: { at?: number; cmp?: InsideCmp; then?: number; dir?: string; unit?: 'bytes'; brief?: boolean; top?: number; by?: 'rate' | 'size' }, s?: AbortSignal) =>
    get<BrokerReplicas>(`/clusters/${enc(c)}/brokers/${id}/replicas`, { at: p.at, cmp: p.cmp, then: p.then, dir: p.dir, unit: p.unit, brief: p.brief ? 'true' : undefined, top: p.top, by: p.by }, s),
  /** What depends on a broker; without `mode`, the server chooses (the real one for a broker that is lost, mute or isolated). */
  brokerReplicasTime: (c: string, id: number, p: { by: ReplicaAxis; from: number; to: number; cols: number; at?: number; cmp?: InsideCmp; dir?: string; unit?: 'bytes'; family?: string; q?: string }, s?: AbortSignal) =>
    get<ReplicaTime>(`/clusters/${enc(c)}/brokers/${id}/replicas/time`, { ...p }, s),
  brokerImpact: (c: string, id: number, mode?: ImpactMode, at?: number, s?: AbortSignal) => get<BrokerImpact>(`/clusters/${enc(c)}/brokers/${id}/impact`, { at, mode }, s),
  /** Every setting of a broker against the other brokers, from the collection. */
  brokerSettings: (c: string, id: number, at?: number, s?: AbortSignal) => get<BrokerSettings>(`/clusters/${enc(c)}/brokers/${id}/settings`, { at }, s),
  /** Where the brokers differ on the configuration keys the collection follows (read from the collection, never from the cluster). */
  configGaps: (c: string, at?: number, s?: AbortSignal) => get<ConfigGaps>(`/clusters/${enc(c)}/brokers/config-gaps`, { at }, s),
  /** Reads every configuration again. Writes nothing on the cluster. */
  refresh: (c: string) => post<ConfigState>(`/clusters/${enc(c)}/refresh`),
};
