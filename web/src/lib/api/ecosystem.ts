// Types and calls of the domain "ecosystem" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, post } from './http';
import type { SchemaChangeKind, SchemaCollected, SchemaDiffOut, SchemaField, SchemaUsage } from './schemas';
import type { TopicReader } from './topics';

/** How a connector stands as one word: FAILED when it or one of its tasks failed. */
export type ConnectHealth = 'FAILED' | 'PAUSED' | 'RUNNING' | 'OTHER';

/** A Kafka Connect cluster of the cluster, and whether it answered the last time. */
export interface ConnectCluster {
  name: string;
  version?: string;
  reachable: boolean;
  /** Why it did not answer; what is shown of it is then the last state known. */
  err?: string;
  connectors: number;
  failed: number;
  /** When it was last read with success, Unix ms. */
  at: number;
  /** It was never read: the first reading is under way. */
  reading?: boolean;
  /** Why it did not answer, as a class. */
  reason?: 'unreachable' | 'rebalancing' | 'error' | 'not_started';
  /** Who drives its connectors, as its configuration says: a repository, or nobody; absent when it does not say. */
  managed?: ConnectManaged;
  /** The gestures that this version of Connect has; all true when the version is not known. */
  version_gates?: ConnectGates;
}

/** What /health of an address said: healthy, starting, unhealthy, none (before Connect 3.9), silent, other. */
export interface ConnectWorkerOut {
  /** host:port, the worker_id of Connect. */
  id: string;
  tasks: Record<string, number>;
  connectors: number;
  /** The connectors it holds, by name (the first 20), with their tasks on this worker by state; held_more counts the rest. */
  held?: { name: string; tasks?: Record<string, number>; instance?: boolean }[];
  held_more?: number;
  leader?: boolean;
  health?: string;
  /** Why it seems unusable, as observed: never a cause. */
  suspect?: { reason: 'all_failed' | 'unhealthy' | 'config_behind'; cause?: string; tasks?: number; since: number };
}

/** The workers of a Connect cluster, from the last readings (the route never asks Connect). */
export interface ConnectHealthCluster {
  name: string;
  reachable: boolean;
  /** How the last reading went: reading (none yet), ok, mute (the last failed, an earlier one succeeded), never_read (every reading failed). */
  state?: 'reading' | 'ok' | 'mute' | 'never_read';
  /** When the last reading that succeeded was made (ms); absent when none did. */
  at?: number;
  workers: ConnectWorkerOut[];
  unassigned_tasks: number;
  unassigned_since?: number;
  at_least?: boolean;
  delay_ms: number;
  blocked: boolean;
  addresses: { url: string; state: string; at: number }[];
  group: { name: string; leader?: string; assign_error?: number; delay_ms?: number } | null;
  group_ambiguous?: boolean;
  /** Absent without a group; `read` false says "not read", never "none". */
  rebalances?: { read: boolean; last?: number; n_24h: number; at_least?: boolean };
  /** The temporary log levels not rendered yet, and those abandoned in the last 24 h (store only). */
  levels: ConnectLogLevel[];
  /** False when the store could not be read: `levels` is then empty because it is not known, not because there is none. */
  levels_read: boolean;
  /** The config, offsets and status topics by their name; null while the topology is not read. */
  internal_topics?: ConnectInternalTopics | null;
}

export type ConnectInternalDefect = 'config_unread' | 'not_compacted' | 'config_partitions' | 'replication' | 'min_isr' | 'under_replicated' | 'no_leader' | 'absent';

export interface ConnectInternalTopics {
  /** One triplet and one Connect cluster, so the topics are attached. */
  found: boolean;
  /** The administrator named the three topics: a declared topic that does not exist has the defect `absent`. */
  declared?: boolean;
  reason?: 'none' | 'ambiguous';
  items: { role: 'config' | 'offsets' | 'status'; topic: string; defects: { code: ConnectInternalDefect; value?: number }[] }[];
}

export type ConnectRiskCode = 'silent_loss' | 'tasks_over_partitions' | 'dlq_absent' | 'dlq_short' | 'dlq_replication' | 'shared_group' | 'converter_mismatch';

/** A configuration that loses data or does nothing without saying so (last readings; what is not read is never a risk). */
export interface ConnectRisk {
  connect: string;
  connector: string;
  code: ConnectRiskCode;
  values?: Record<string, unknown>;
}

/** A temporary log level: `level` put on `logger` until `due_ms`; `before` is what the return puts back. */
export interface ConnectLogLevel {
  id: number;
  logger: string;
  level: string;
  before: string;
  due_ms: number;
  /** Said to an operator only: absent for a reader. */
  author?: string;
  state: 'preparing' | 'running' | 'changed' | 'failed' | 'abandoned';
  /** Why a line that is due is not put back yet. */
  wait?: 'closed' | 'moved' | 'mute' | 'journal' | 'partial';
  error?: string;
  /** The levels already put back (the logger and its descendants), of `total`. */
  rendered: number;
  total: number;
  /** Why a line ended failed or abandoned, to be translated; absent for a line that did not fail. */
  failure_code?: 'time_over' | 'cluster_gone' | 'children_unreadable' | 'closed' | 'moved' | 'mute' | 'journal' | 'refused';
}

export type ConnectManaged = 'repository' | 'none';

export interface ConnectGates {
  /** connector.stop, from Connect 3.5. */
  stop: boolean;
  /** The offsets of a source, from 3.5. */
  offsets_read: boolean;
  /** Changing or resetting the offsets of a stopped connector, from 3.6. */
  offsets_write: boolean;
}

/** What is at the other end of a connector, told by its class and settings; `place` absent when the configuration does not say it. */
export interface ConnectOutside {
  system: 's3' | 'elasticsearch' | 'database' | 'other';
  place?: string;
}

/** A task of a connector in a list. */
export interface ConnectItemTask {
  id: number;
  state: string;
  worker?: string;
  /** Unix ms; absent when the task is not failed, or its failure was never kept. */
  failed_since?: number;
  /** It was failed already at the first reading. */
  failed_since_at_least?: boolean;
}

/** A connector in a list. */
export interface ConnectorItem {
  connect: string;
  name: string;
  type: 'source' | 'sink';
  class: string;
  /** The state of the connector itself. */
  state: string;
  health: ConnectHealth;
  /** Its tasks counted by state. */
  task_states: Record<string, number>;
  topics: string[];
  topics_total: number;
  /** The consumer group of a sink, when the cluster has it. */
  group?: string;
  /** How many times it failed in the 7 days before now, by the journal. */
  failures_7d: number;
  /** The lag of the group of a sink, as the list of the groups gives it. */
  lag?: number;
  /** The code of its probable cause, when its trace shows one. */
  cause?: ConnectCauseCode;
  /** What the deepest `Caused by` of the trace says, secrets masked; absent without a trace. */
  cause_text?: string;
  /** The key of the configuration that the cause is about, never its value. */
  setting?: string;
  /** Its tasks, without their traces. */
  tasks: ConnectItemTask[];
  /** When the oldest of what is failed now was seen to fail, Unix ms; absent when nothing is failed, or it was never kept. */
  failed_since?: number;
  failed_since_at_least?: boolean;
  /** Absent for a connector never read. */
  outside?: ConnectOutside;
  /** A sink: the estimated age of the oldest message not read, in ms, 0 when nothing waits; absent when not dated, never 0. */
  behind_ms?: number;
  /** The last 7 days, oldest first; only when asked (`week`) and wholly read. */
  week?: Pick<ConnectSegment, 'from' | 'to' | 'kind' | 'state'>[];
  /** The dead letter queue of a sink that names one: its hours, for the list. */
  dlq?: ConnectorDLQ;
}

/** The causes that Koncierge recognises in a trace. */
export type ConnectCauseCode =
  | 'unreadable_message' | 'schema_incompatible' | 'message_too_large' | 'plugin_missing' | 'topic_missing' | 'kafka_acl'
  | 'timeout' | 'target_unreachable' | 'target_auth' | 'target_rejected' | 'invalid_config' | 'data_conversion' | 'target_missing';

export type ConnectGesture = 'restart_task' | 'edit_config' | 'read_message' | 'open_acls' | 'open_topic';

/** A pattern of the table found in the trace of a task (-1: the connector itself): a lead to check, not a certainty. `line` is for the screen only. */
export interface ConnectCause {
  task: number;
  code: ConnectCauseCode;
  /** The class of the exception of the line. */
  exception: string;
  /** 1 is the deepest recognised. */
  rank: number;
  line: string;
  /** The key of the configuration that the line is about, never its value. */
  setting?: string;
  gestures: ConnectGesture[];
}

/** One offset of a source, shaped by its plugin (a file name, a table, a slot). */
export interface ConnectOffsetEntry {
  partition: Record<string, unknown>;
  offset: Record<string, unknown>;
}

/** The offsets of a source as the last reading of the background has them (a sink has none: its positions are those of its group). */
export interface ConnectorOffsets {
  kind: 'source';
  /** When they were read with success, Unix ms; 0: never. */
  at: number;
  items: ConnectOffsetEntry[];
  /** This Connect does not have them. */
  unsupported?: boolean;
  /** Why the last reading failed, as a class, with its HTTP status and date. */
  error?: 'unreachable' | 'rebalancing' | 'error';
  error_status?: number;
  error_at?: number;
}

/** One partition read by a sink, and the task that holds it. */
export interface SinkPartition {
  topic: string;
  partition: number;
  /** The commit of the group. */
  position: number;
  end: number;
  lag: number;
  /** Absent when no member of the last assignment holds it: never guessed. */
  task?: number;
}

/** The consumer group of a sink as the collection last read it. */
export interface ConnectorSink {
  group: string;
  /** The collection has read the group; without it the positions are not known, which is not a lag of 0. */
  read: boolean;
  at: number;
  lag?: number;
  partitions: SinkPartition[];
  /** How many members the consumer group has (0: it is empty); absent when the group is not read. */
  members?: number;
  /** As `behind_ms` of the connector. */
  behind_ms?: number;
  /** value.converter as the connector sets it; absent when it takes the one of the workers. */
  converter?: string;
  subjects: { topic: string; subject: string; version?: number; type?: string }[];
}

/** The dead letter queue of a sink, counted in the background from the series of its topic (steps of 5 minutes). */
export interface ConnectorDLQ {
  /** The topic the settings name; empty for a sink that sets none. */
  topic: string;
  /** The entries were counted. */
  read: boolean;
  /** Left out when the topology was not read: unknown, not absent. */
  exists?: boolean;
  retention_ms?: number;
  in_1h: number;
  in_24h: number;
  /** The entries of each of the last 24 hours, the oldest first. */
  hourly: number[];
  /** Set when the series does not cover the 24 hours: the counts are from then (Unix ms). */
  since?: number;
  /** The end of the step of the last entry (Unix ms): it came before, not at a known minute. */
  last_by?: number;
  /** The last point of the series (Unix ms); absent for a series with none. */
  last_point?: number;
  /** The last point is older than three steps, or there is none: the counts are not read (0 is not none). */
  stale: boolean;
  /** The other sinks (`<connect>/<connector>`) that name the same topic. */
  shared_with: string[];
  /** How many sinks share the queue: the list keeps the first names only. */
  shared_total?: number;
}

/** The sorts of the list of the connectors. */
export type ConnectSort = 'health' | 'failed_tasks' | 'failures' | 'lag' | 'name';

export interface ConnectList {
  /** None of the Connect clusters was ever read: the first reading is under way. */
  reading?: boolean;
  /** The connectors by type, under every filter but the type. */
  types: Record<string, number>;
  /** The 7 most common classes, under every filter but the class, and how many are of the others. */
  classes: { class: string; n: number }[] | null;
  other_classes: number;
  total: number;
  offset: number;
  items: ConnectorItem[];
  clusters: ConnectCluster[];
  /** The connectors by health under every filter but the state, and ALL. */
  counts: Record<string, number>;
  /** Over every connector of every Connect cluster, before any filter, sort or page. */
  totals: ConnectTotals;
}

export interface ConnectTotals {
  connectors: number;
  tasks: number;
  tasks_running: number;
  paused: number;
  /** Those of health RUNNING: a stopped one is neither paused nor running. */
  running: number;
  /** Neither failed, paused nor stopped: those that wait for a worker (themselves or a task), and those that restart. */
  unassigned?: number;
  restarting?: number;
  tasks_unassigned?: number;
  tasks_restarting?: number;
  /** Connectors said running that have no task. */
  no_task?: number;
  /** The worst age over the dated sinks, ms. */
  behind_ms?: number;
  /** Those of the group that run nothing included. */
  workers: number;
  /** Those that carry a task that failed. */
  workers_failed: number;
  /** Messages, over the sinks whose lag is known; absent when none is. */
  lag?: number;
  /** The sinks whose lag is not known. */
  lag_unread: number;
  /** The sink with the largest lag. */
  worst?: { connect: string; name: string; lag: number; behind_ms?: number };
  /** How many connectors failed, and the one that has for the longest. */
  failed?: { n: number; connect: string; name: string; since?: number; since_at_least?: boolean; cause_text?: string; task?: number };
}

export interface ConnectorTask extends ConnectItemTask {
  trace?: string;
  /** What the trace says in its own words, for a task that failed. */
  cause_text?: string;
}

/** What the collection knows of one topic of a connector: the series of the topic, and for a sink those of its group. Rates in msg/s, absent under 2 points. */
export interface ConnectorFlow {
  topic: string;
  /** The collection holds a series for the topic. */
  read: boolean;
  rate?: number;
  at?: number;
  /** A sink: the consumption of the group on that topic. */
  sink?: { read: boolean; read_rate?: number; lag?: number; at: number };
  /** A source, `true` only: nobody reads the topic. Absent is read, empty or not known: never « it has a reader ». */
  no_reader?: boolean;
  /** Who reads the topic, the worst first, 20 at most (with `readers=1`, as what follows). */
  readers?: ConnectorReader[];
  readers_total?: number;
  /** Consumer groups may be missing: the list and its count are lower bounds. */
  readers_partial?: boolean;
  /** Messages kept, roughly. */
  kept?: number;
  partitions?: number;
  /** Bytes; absent when not known. */
  mean_size?: number;
  /** -1: no limit of age. */
  retention_ms?: number;
  compacted?: boolean;
}

/** The time left before the retention reaches what waits to be read; absent: nothing waits. */
export interface ConnectorLoss {
  ms?: number;
  /** `ms` is at most that. */
  open?: boolean;
  lost?: boolean;
  topic?: string;
  retention_ms?: number;
  /** Why there is no date. */
  reason?: 'compacted' | 'age_unknown' | 'no_retention' | 'unread';
  /** A limit of size may erase earlier, at a date that cannot be known. */
  bytes_too?: boolean;
}

export interface ConnectorReader extends Omit<TopicReader, 'rate'> {
  /** Msg/s; absent: not measured, which is not 0. */
  rate?: number;
  /** The consumer group of this connector. */
  own?: boolean;
  loss?: ConnectorLoss;
}

/** One connector, read from its Connect cluster; the secrets of its configuration are masked. */
export interface Connector extends ConnectorItem {
  worker?: string;
  trace?: string;
  tasks: ConnectorTask[];
  config: Record<string, string>;
  all_topics: string[];
  /** One element per topic, empty without any topic. */
  flows?: ConnectorFlow[];
  at: number;
  /** Connect was never read: the first reading is under way, and the rest is empty. */
  reading?: boolean;
  /** That of its Connect cluster; absent when not known. */
  managed?: ConnectManaged;
  offsets?: ConnectorOffsets;
  sink?: ConnectorSink;
  /** Absent for a source. */
  dlq?: ConnectorDLQ;
  /** The deepest recognised first. */
  causes?: ConnectCause[];
  /** A sink, over all its topics (with `readers=1`, as what follows). */
  first_loss?: ConnectorLoss;
  /** The consumer groups that read its topics, without its own; absent is not known. */
  others?: { total: number; late: number };
  /** Distinct producers over all its topics; absent is not known, never 0. */
  producers?: number;
  /** Topics left without their readers. */
  readers_cut?: number;
}

/** Who made a change of a connector. */
export type ConnectBy = 'koncierge' | 'koncierge_unsure' | 'outside' | 'none_seen' | 'unknown';

/** How a restart ended. */
export interface RestartResult {
  kind: 'held' | 'relapse' | 'observing' | 'gesture_failed' | 'gesture_lost';
  after_ms?: number;
}

/** A line of the history of a connector: an event of the journal, or a gesture of the audit trail that explains none. */
export interface ConnectHistoryItem {
  kind: 'event' | 'gesture';
  /** The type of the event (connector.failed...) or the action of the gesture. */
  type: string;
  severity: string;
  at: number;
  read_lo?: number;
  read_hi?: number;
  task?: number;
  by?: ConnectBy;
  actor?: string;
  /** The entry of the audit trail; operators only. */
  audit_id?: number;
  action?: string;
  failed?: boolean;
  result?: RestartResult;
  details?: Record<string, unknown>;
}

export interface ConnectTaskAfter {
  id: number;
  state: string;
  worker?: string;
}

/** A stretch of the frise of a connector. */
export interface ConnectSegment {
  from: number;
  to: number;
  kind: 'state' | 'unknown' | 'partial' | 'not_loaded' | 'gap' | 'absent';
  state?: string;
  worker?: string;
  tasks?: ConnectTaskAfter[];
  reason?: string;
}

/** One cell of the map of recurrences: the failures of a day of the week (1 Monday to 7 Sunday) at an hour, in the zone of the server. */
export interface ConnectRecurrenceCell {
  day: number;
  hour: number;
  n: number;
  /** How many different weeks. */
  weeks: number;
  /** The 20 newest dates, newest first; `more` counts the others. */
  at: number[];
  more: number;
}

/** The failures of a connector over 13 weeks by day of the week and hour, from the journal. */
export interface ConnectRecurrence {
  connect: string;
  connector: string;
  weeks: number;
  from: number;
  to: number;
  cells: ConnectRecurrenceCell[];
  days: { day: number; n: number }[];
  /** The failures counted by date in the zone (oldest first, the dates with none left out): the calendar counts on this, not on `at`. */
  dates: { date: string; n: number }[];
  /** The oldest event of the journal (ms) and its date in the zone: the days before were not seen. Absent when the journal holds nothing. */
  journal_from?: number;
  journal_from_date?: string;
  /** Days the journal covers, 91 at most. */
  kept_days: number;
  /** Periods with no reading: never "no failure". */
  gaps: { from: number; to: number; duration_ms: number; reason: string }[];
  strongest: { day: number; hour: number } | null;
  zone: string;
  truncated: boolean;
  loaded_from?: number;
}

export interface ConnectHistory {
  connect: string;
  connector: string;
  from: number;
  to: number;
  audit_readable: boolean;
  items: ConnectHistoryItem[];
  gaps: { from: number; to: number; duration_ms: number; reason: string }[];
  journal_from: number;
  complete_from: number;
  observed_since: number;
  created_seen: boolean;
  /** The connector is gone: when, who did it (`by`, `actor`, and the entry of the audit trail for an operator), and until when its history is readable. */
  deleted?: { at: number; first_ms?: number; type?: string; group?: string; by?: ConnectBy; actor?: string; audit_id?: number; readable_until?: number };
  truncated: boolean;
  loaded_from?: number;
  segments: ConnectSegment[];
}

/** A connector that a Connect cluster can create. */
export interface ConnectPlugin {
  class: string;
  type: 'source' | 'sink';
  version?: string;
}

/** A Connect cluster and what it says of one plugin (no version: the plugin does not say it). */
export interface ConnectPluginAt {
  cluster: string;
  connect: string;
  version?: string;
}

/** A Connect cluster of the comparison of the plugins: `at` is the date of the reading of its plugins (0: none read, it is left out), `reachable` whether it answered at its last reading. */
export interface ConnectPluginsConnect {
  cluster: string;
  connect: string;
  at: number;
  reachable: boolean;
  plugins: number;
}

/** A plugin whose versions differ (`versions`: the Connect clusters that say theirs), or that a Connect cluster lacks (`missing`). */
export interface ConnectPluginDiff {
  class: string;
  type: 'source' | 'sink';
  versions: ConnectPluginAt[];
  missing: ConnectPluginAt[];
}

/** `GET /connect-plugins`: operators only (403 otherwise). `same` counts the plugins at one version everywhere; `unversioned` names those that some Connect cluster gives without one. */
export interface ConnectPluginsCompare {
  connects: ConnectPluginsConnect[];
  differing: ConnectPluginDiff[];
  same: number;
  unversioned: string[];
}

/** A setting of a plugin, as it defines it. */
export interface ConnectField {
  name: string;
  /** The type of Connect: STRING, INT, BOOLEAN, LIST, CLASS, PASSWORD and the like. */
  type: string;
  required: boolean;
  default?: string;
  doc?: string;
  group?: string;
  /** The server says that its value is a secret: its type is PASSWORD, its name says so, or the configuration of the cluster names it (`secret_settings`). */
  secret: boolean;
}

export type SchemaType = 'AVRO' | 'PROTOBUF' | 'JSON';

/** A subject in a list: its last version and the compatibility level that applies to it. */
export interface SchemaItem {
  subject: string;
  type?: SchemaType;
  /** The last version. */
  version?: number;
  /** The identifier of its schema, the one a message carries. */
  id?: number;
  level?: string;
  /** Every version was deleted without being removed (a soft deletion); the fields above are those of the last one. */
  deleted?: boolean;
  /** Why the details are missing: it left the registry since the list was made. */
  err?: string;
  /** Listed, and the collection has not read its detail yet: the fields above are absent. */
  unread?: boolean;
  /** When its detail was read (ms). */
  read_at?: number;
  /** How many topics of the cluster the name ties it to; absent when the cluster was not read. */
  topics?: number;
  /** The level set on the subject itself (BACKWARD, FULL...); absent when it follows the global level. */
  own?: string;
  /** How many versions the registry holds, the live ones and those deleted without being removed. */
  versions?: number;
  /** When its last change was made (ms); absent when it is not known. */
  changed_at?: number;
  /** That change has no author: it was seen, not made by a gesture of Koncierge. Absent otherwise. */
  unsigned?: boolean;
  /** What that change was. */
  change?: SchemaChangeKind;
  /** The version that change touched; absent for a level or a mode, or when not known. */
  change_version?: number;
  /** When the last version was registered (ms); absent: before the registry was followed. */
  version_at?: number;
  /** Its last versions, the oldest first, when `log` asks for them. */
  log?: SchemaShape[];
  /** The direction its level asks that the last version does not hold; absent: readable, or not judged. */
  broken?: 'backward' | 'forward' | 'both';
  /** Why no topic is tied to the name. */
  no_topic?: SchemaUsage['no_topic'];
  /** How many last versions of other subjects refer to it; absent: none. */
  referenced_by?: number;
}

/** A version in numbers of fields. Without `fields` it is not counted yet; without `backward` and `forward` it is not judged. */
export interface SchemaShape {
  version: number;
  fields?: number;
  added?: number;
  removed?: number;
  changed?: number;
  backward?: boolean;
  forward?: boolean;
  deleted?: boolean;
}

/** The whole registry of a cluster, whatever the filters; the period is the one of changed_since. */
export interface SchemaListSummary {
  versions: number;
  inherited: number;
  no_control: number;
  /** changed, unsigned, registered and broken are absent when the history of changes could not be read. */
  changed?: number;
  unsigned?: number;
  registered?: number;
  new: number;
  /** Subjects whose name designates a topic the cluster does not have. */
  topic_absent?: number;
  /** Among those changed on the period, those whose last version does not hold what their level asks. */
  broken?: number;
  /** Among those changed on the period, those not judged: `broken` is then a lower bound, absent rather than 0. */
  unjudged?: number;
}

/** A page of the subjects of the registry of a cluster. */
export interface SchemaPage extends SchemaCollected {
  /** How many subjects the registry has, and how many of them the collection has read the detail of. */
  listed?: number;
  detail_known?: number;
  /** The whole registry, whatever the filters. */
  summary?: SchemaListSummary;
  /** The listed subjects by family of level; the ones whose detail is not read are not counted. */
  levels?: Record<string, number>;
  total: number;
  offset: number;
  items: SchemaItem[];
  global_level?: string;
  /** READWRITE, READONLY or IMPORT, when the registry says it. */
  mode?: string;
  /** The contexts of the registry, the default one "." first; absent for a registry without (Karapace). */
  contexts?: string[];
  /** The start of the period (ms) that `changed`, `unsigned`, `registered` and `new` count. */
  changed_since?: number;
}

/** A schema that another one imports. */
export interface SchemaReference {
  name: string;
  subject: string;
  version: number;
}

/** A subject: its versions (the oldest first), its last one in short, and its levels. */
export interface SchemaSubject extends SchemaCollected {
  /** Listed, and the collection has not read its detail yet: the other fields are empty. */
  unread?: boolean;
  subject: string;
  type: SchemaType;
  /** The versions that were not deleted. */
  versions: number[];
  /** The versions deleted without being removed, which the registry still holds. */
  deleted_versions?: number[];
  /** Every version was deleted without being removed: the fields below are those of the last one. */
  deleted?: boolean;
  version: number;
  id: number;
  references?: SchemaReference[];
  level: {
    /** The level set on the subject itself; absent when it follows the global one. */
    subject?: string;
    global: string;
    effective: string;
  };
  /** Its versions in numbers of fields, the oldest first. */
  log?: SchemaShape[];
}

/** One version of a subject: the schema as the registry holds it, and laid out for reading. */
export interface SchemaVersion {
  subject: string;
  type: SchemaType;
  version: number;
  id: number;
  references?: SchemaReference[];
  schema: string;
  formatted: string;
  /** The version was deleted without being removed: the registry still holds it. */
  deleted?: boolean;
  /** For a Protobuf schema, its messages by their qualified names, the first of the file first. */
  messages?: string[];
  /** In the order of the schema; absent: the text cannot be read. */
  fields?: SchemaField[];
}

/** The subject of the key or of the value of a topic. */
export interface TopicSchema extends SchemaItem {
  role: 'key' | 'value';
}

/** What the registry says of a schema tested against a subject; nothing was registered. */
export interface SchemaCompat {
  compatible: boolean;
  /** Its reasons when the schema is not compatible. */
  messages: string[];
  /** The compatibility level that applied. */
  level: string;
  /** new_subject: the registry has no such subject, so nothing was compared. */
  note?: 'new_subject';
  /** The version tested against beside the text given (`to` is 0); absent: a new subject, another type, or a text that cannot be read. */
  diff?: SchemaDiffOut;
}

/** A connector and the tasks an action concerns, as a plan of Kafka Connect shows them, before and after. */
export interface ConnectView {
  connect: string;
  connector: string;
  state: string;
  tasks: { id: number; state: string }[];
}

/** A connector.offsets plan, before and after: the offsets of the source. */
export interface OffsetsView {
  connect: string;
  connector: string;
  state: string;
  offsets: ConnectOffsetEntry[];
}

/** What a connector.offsets answers: the offsets read again; `framework_only`, Connect said it changed only the offsets it keeps itself. */
export interface OffsetsResult extends OffsetsView {
  framework_only?: boolean;
}

export type BulkOp = 'restart_failed' | 'pause' | 'resume' | 'stop';

export type BulkSkipReason = 'not_failed' | 'already_paused' | 'not_paused' | 'already_stopped' | 'stopped' | 'unknown_connector' | 'interrupted';

/** A connector.bulk plan, before and after: the connectors the operation acts on, and those it skips with their reason. */
export interface BulkView {
  connect: string;
  op: BulkOp;
  items: { connector: string; class?: string; view: ConnectView }[];
  skipped: { connector: string; reason: BulkSkipReason }[];
}

export type BulkOutcome = 'done' | 'refused' | 'unknown' | 'skipped';

/** What a connector.bulk answers. */
export interface BulkResult {
  connect: string;
  op: BulkOp;
  items: { connector: string; outcome: BulkOutcome; reason?: string; status?: number; state?: string }[];
  done: number;
  refused: number;
  unknown: number;
  skipped: number;
}

/** The compatibility level as a plan of schema.compat shows it, before and after. */
export interface CompatView {
  subject?: string;
  /** The level set on the subject; absent when it follows the global one. */
  own?: string;
  global: string;
  /** The level that applies. */
  effective: string;
}

/** A subject as a plan of schema.register shows it: its last version (0 for none) and the level and mode that apply. `id` is known before the write only for a schema the registry holds already. */
export interface RegisterView {
  subject: string;
  type?: SchemaType;
  version: number;
  id?: number;
  level?: string;
  mode?: string;
}

/** The versions of a subject as a plan of schema.delete shows them; `deleted`: deleted softly, still held by the registry. */
/** When each instance of a Streams application was in its group over 7 days (ms); outside its spans, after `since`, it was absent. `too_short`: the history starts more than 12 h after `from`, nothing is said of what comes before `since`. */
export interface StreamPresence {
  from: number;
  to: number;
  since: number;
  too_short: boolean;
  instances: { id: string; /** The last machine seen; empty when not known. */ host: string; spans: { from: number; to: number }[] }[];
  /** `arrival` or `departure` when instances only came or only left, `rebalance` otherwise. */
  rebalances: { at: number; kind: 'arrival' | 'departure' | 'rebalance' }[];
  /** Dates (ms) of the rebalances the journal of the group counts, the number to write; absent: `rebalances` are changes seen. */
  counted_at?: number[];
}

export interface DeletionView {
  subject: string;
  versions: { version: number; deleted?: boolean }[];
}

export type StreamConfidence = 'certain' | 'probable';

export type StreamBasis = 'assignor' | 'commits' | 'names';

/** What is not seen of an application, as the server says it. */
export type StreamBlind = 'stateless_nodes' | 'stores_without_changelog' | 'subtopologies_minimum' | 'written_unseen' | 'structure_unknown' | 'links_unproven' | 'chain_order';

/** A repartition topic of an application that another group reads. */
export interface StreamAnomaly {
  topic: string;
  group: string;
  lag: number;
}

/** Figures of a period in columns, `from` in ms and `step` in seconds; a null cell was not collected. `lag` in messages, `behind` in seconds. */
export interface StreamSeries {
  from: number;
  step: number;
  lag: (number | null)[];
  behind: (number | null)[];
}

/** What is wrong with an application, as the server judges it, bad before warn. Fields without object are absent; `since` and the age in `value` are in ms. */
export interface StreamFinding {
  code: 'stopped' | 'behind' | 'rising' | 'one_copy' | 'instances_left' | 'foreign_reader' | 'repart_stuck' | 'not_compacted';
  level: 'bad' | 'warn';
  topic?: string;
  group?: string;
  step?: number;
  count?: number;
  before?: number;
  since?: number;
  value?: number;
}

/** A sub-topology of the list: `reads` is its repartition topic, empty for the first. A size or a number of copies is null where not known. */
export interface StreamStep {
  index: number;
  partitions: number;
  reads: string;
  lag: number;
  lag_known: boolean;
  behind_ms: number | null;
  stores: { name: string; bytes: number | null; copies: number | null; approx: boolean }[];
}

/** An application in the list. */
export interface StreamItem {
  name: string;
  confidence: StreamConfidence;
  basis: StreamBasis;
  state: string;
  members: number;
  /** At least that many. */
  subtopologies: number;
  stores: number;
  sources: string[];
  written: string[];
  written_seen: boolean;
  lag: number;
  lag_known: boolean;
  /** Messages behind on its abandoned internal topics, which `lag` leaves out (the consumer group counts them); 0 when none. */
  lag_left_out: number;
  /** How many abandoned topics hold `lag_left_out`. */
  lag_left_out_topics: number;
  /** Age of the oldest message not read, ms; null when not dated. */
  behind_ms: number | null;
  /** False: the delay is not known, which does not say the application is on time. */
  behind_judged?: boolean;
  /** Messages per second of the sources; null when one of them is not measured. */
  read: number | null;
  produced: number | null;
  steps: StreamStep[];
  /** Absent from an older server: then not judged. */
  findings?: StreamFinding[];
  /** The last 24 h and the last 15 days; null at a date and before the first pass. */
  day?: StreamSeries | null;
  hours?: StreamSeries | null;
  anomalies: StreamAnomaly[];
  /** The instances of the last pass, and the count of before; absent before the first pass. */
  instances?: { known: boolean; items: { id: string; host: string }[] | null; before: StreamBefore; /** Why `known` is false: describe_denied, coordinator_silent, describe_failed, unknown. */ why?: string };
  /** The state the application keeps, in bytes; absent when unknown. */
  kept_total?: number | null;
  /** The pass judged that the lag rises; null when it did not judge every step. */
  lag_rising?: boolean | null;
  /** Why `kept_total` is null: broker_silent, describe_denied, unknown. */
  kept_total_why?: string;
  checks?: StreamCheck[];
  /** The range of the return of an instance (ms); null when no estimate is known, and at a date. */
  back?: { lo_ms: number; hi_ms: number } | null;
}

/** The count of instances of before: `dropped` (red) when one left, with the dates of the drop (ms). */
export interface StreamBefore {
  state: string;
  now: number;
  count: number;
  drop_from: number;
  drop_to: number;
  /** How long the readings of the members are missing where the drop is undated (ms); 0 when none. */
  hole_ms?: number;
  red: boolean;
  /** Why the count of before is unknown (state `unknown`): short_history, too_many, unreadable, unknown. */
  why?: string;
}

/** A problem of an internal topic (single copy, not compacted, repartition not purged); `since` and `value` only for the last. */
export interface StreamCheck {
  check: string;
  topic: string;
  since?: number;
  value?: number;
  gesture: boolean;
  /** The brokers that hold the only copy of a topic of one copy; absent when the pass does not know. */
  brokers?: number[];
  /** The number of copies the gesture proposes, min(3, brokers); 0 or absent where it is not ready. */
  copies?: number;
}

/** The internal topics left behind (null at a date and while the first pass is under way). `reason` says why nothing is judged. */
export interface StreamOrphans {
  judged: boolean;
  reason: 'short_history' | 'partial' | 'no_describe' | null;
  /** Whole days of captures read. */
  history_days: number;
  items: { topic: string; app: string; repartition: boolean; last_write: number; abandoned: boolean; partitions: number | null; bytes: number | null }[];
}

export interface StreamList {
  at: number;
  live: boolean;
  /** The date of the server and of the pass that holds this page (ms): the age of a reading is told against them, never the clock of the screen. */
  now_ms?: number;
  pass_at?: number;
  /** The pass that holds the history is still under way. */
  computing?: boolean;
  items: StreamItem[];
  /** What the applications left behind; not judged: nothing could be told (history under 7 days, coordinator mute). */
  orphans?: StreamOrphans | null;
}

/** One application with its whole topology, deduced. */
export interface StreamApp {
  at: number;
  live: boolean;
  name: string;
  confidence: StreamConfidence;
  basis: StreamBasis;
  state: string;
  members: number;
  subtopologies: { index: number; partitions: number; reads?: string; stores: string[] }[];
  repartitions: { topic: string; name: string; partitions: number; from: number; to: number; certain: boolean; lag: number; lag_known: boolean; behind_ms: number | null }[];
  stores: { name: string; changelog: string; partitions: number; subtopology: number; approx: boolean }[];
  sources: { topic: string; partitions: number; lag: number; lag_known: boolean; behind_ms: number | null; read: number | null; produced: number | null }[];
  written: string[];
  written_seen: boolean;
  lag: number;
  lag_known: boolean;
  behind_ms: number | null;
  /** False: the delay is not known, which does not say the application is on time. */
  behind_judged?: boolean;
  read: number | null;
  produced: number | null;
  findings?: StreamFinding[];
  day?: StreamSeries | null;
  hours?: StreamSeries | null;
  anomalies: StreamAnomaly[];
  blind: StreamBlind[];
  computing?: boolean;
  lags?: { index: number; known: boolean; now_known?: boolean; first: number; now: number; rising: boolean; day?: StreamSeries | null; hours?: StreamSeries | null }[];
  instances?: {
    known: boolean;
    /** Why `known` is false: describe_denied, coordinator_silent, describe_failed, unknown. */
    why?: string;
    /** The instances of a past date: no habit, absence or duration is judged. */
    past?: boolean;
    /** Null where `known` is false (members refused or unread): never an empty list. */
    items: {
      id: string;
      host: string;
      no_suffix: boolean;
      at_least: boolean;
      partitions: number;
      threads: { name: string; member_id: string; partitions: number }[];
      assigned: { topic: string; partitions: number[] }[];
      /** Held now and not before the departure; null where the history does not say. */
      received: { read: number; rep: number } | null;
    }[] | null;
    before: StreamBefore;
    /** What each instance gone carried before the departure; null where the history does not say. */
    carried: { id: string; host: string; read: number; rep: number }[] | null;
  };
  changes?: { at: number; lo: number; appeared: string[]; disappeared: string[] }[];
  /** Null: not read; an empty list: none seen. */
  restores?: { receiver: string; from: number; bytes: number; partitions: number; verdict: string }[] | null;
  /** The time an instance needs to come back (id empty: the application). `known` false: `reason` says why (no_restore, all_approx, state_unknown, stateless, no_instance), no number. The whole list is null when it was not read, an empty list when no restoration was seen. `rate` is bytes a second; `min_ms` and `max_ms` the span. */
  estimates?: { id: string; host: string; known: boolean; reason?: string; rate?: number; min_ms?: number; max_ms?: number; range: boolean; others: number[]; excluded: Record<string, number> }[] | null;
  kept_state?: { complete: boolean; all_approx: boolean; total: number | null; copies_min?: number; copies_max?: number; why?: string; stores: { name: string; changelog: string; bytes: number | null; why?: string; approx: boolean; subtopology: number; copies: number | null }[]; by_instance: { id: string; host: string; floor: number; ceil: number }[] | null };
  lives?: { topic: string; repartition: boolean; status: string; appeared?: number; last_write?: number; open_since?: number }[];
  checks?: StreamCheck[];
  /** The date (ms) from which the history of the internal topics is told; 0 when not known. */
  history_start?: number;
  /** The instances over the 7 days that end at the view, from the intervals of the group in the history; null when the history cannot say (`presence_why`). */
  presence?: StreamPresence | null;
  presence_why?: string;
  /** The date of the server and of the pass that holds this page (ms). */
  now_ms?: number;
  pass_at?: number;
}

export const ecosystemApi = {
  /** The workers of the Connect clusters of a cluster, as the readings kept them. */
  connectHealth: (c: string, s?: AbortSignal) => get<{ clusters: ConnectHealthCluster[]; risks?: ConnectRisk[]; risks_judged?: boolean }>(`/clusters/${enc(c)}/connect-health`, {}, s),
  /** The subjects of the Schema Registry of a cluster, filtered by name. */
  schemas: (c: string, q: { q?: string; limit: number; offset: number; type?: SchemaType[]; level?: string[]; only?: string[]; sort?: 'name' | 'versions' | 'changed'; changed_since?: number; log?: number }, s?: AbortSignal) => get<SchemaPage>(`/clusters/${enc(c)}/schemas`, { ...q }, s),
  schemaSubject: (c: string, subject: string, s?: AbortSignal) => get<SchemaSubject>(`/clusters/${enc(c)}/schemas/${enc(subject)}`, {}, s),
  schemaVersion: (c: string, subject: string, version: number | 'latest', s?: AbortSignal) =>
    get<SchemaVersion>(`/clusters/${enc(c)}/schemas/${enc(subject)}/versions/${version}`, {}, s),
  /** The subjects of the key and of the value of a topic, those that exist. */
  /** Tests a schema against a subject, at the level that applies to it; the registry registers nothing. */
  schemaCompat: (c: string, subject: string, body: { schema: string; type: SchemaType }) =>
    post<SchemaCompat>(`/clusters/${enc(c)}/schemas/${enc(subject)}/compatibility`, body),
  /** The subjects of the key and of the value of a topic, and whether the registry was read at all yet (`reading`: no subject is known). */
  topicSchemas: (c: string, topic: string, s?: AbortSignal) =>
    get<{ items: TopicSchema[] | null; reading?: boolean }>(`/clusters/${enc(c)}/topics/${enc(topic)}/schemas`, {}, s).then((r) => ({ items: r.items ?? [], reading: !!r.reading })),
  /** The Kafka Connect clusters of a cluster and a page of their connectors, as Koncierge last read them. */
  connect: (c: string, q: { q?: string; state?: string; connect?: string; topic?: string; group?: string; type?: string; class?: string; sort?: ConnectSort; week?: 1; limit: number; offset: number }, s?: AbortSignal) =>
    get<ConnectList>(`/clusters/${enc(c)}/connect`, { ...q }, s),
  /** One connector, as the last reading of Connect holds it; with settle (an operator's, after a gesture) it is read from Connect now. */
  connector: (c: string, connect: string, name: string, s?: AbortSignal, settle = false, readers = false) =>
    get<Connector>(`/clusters/${enc(c)}/connect/${enc(connect)}/${enc(name)}`, { ...(settle ? { settle: '1' } : {}), ...(readers ? { readers: '1' } : {}) }, s),
  /** The history of a connector over a window (7 days by default, 15 at most), from the journal and the audit trail. */
  connectorHistory: (c: string, connect: string, name: string, q: { from?: number; to?: number } = {}, s?: AbortSignal) =>
    get<ConnectHistory>(`/clusters/${enc(c)}/connect/${enc(connect)}/${enc(name)}/history`, { ...q }, s),
  /** The recurrence of the failures of a connector over 13 weeks, from the journal alone. */
  connectorRecurrence: (c: string, connect: string, name: string, s?: AbortSignal) =>
    get<ConnectRecurrence>(`/clusters/${enc(c)}/connect/${enc(connect)}/${enc(name)}/recurrence`, {}, s),
  /** The plugins of a Connect cluster that can be created, for the form of a new connector; operators of a cluster open to actions. */
  connectPlugins: (c: string, connect: string, s?: AbortSignal) => get<{ items: ConnectPlugin[] }>(`/clusters/${enc(c)}/connect-plugins/${enc(connect)}`, {}, s).then((r) => r.items),
  /** The plugins of the Connect clusters of the clusters the caller operates, side by side, from the background readings; 403 for a reader. */
  connectPluginsCompare: (s?: AbortSignal) => get<ConnectPluginsCompare>('/connect-plugins', {}, s),
  /** The settings that a plugin defines: definitions, never values. */
  connectFields: (c: string, connect: string, plugin: string, s?: AbortSignal) =>
    get<{ items: ConnectField[] }>(`/clusters/${enc(c)}/connect-plugins/${enc(connect)}/${enc(plugin)}/fields`, {}, s).then((r) => r.items),
  /** The Kafka Streams applications deduced from the groups, at a date or live. */
  streams: (c: string, at?: number, s?: AbortSignal) => get<StreamList>(`/clusters/${enc(c)}/streams`, { at }, s),
  /** The topology of one application. */
  streamApp: (c: string, app: string, at?: number, s?: AbortSignal) => get<StreamApp>(`/clusters/${enc(c)}/streams/${enc(app)}`, { at }, s),
};
