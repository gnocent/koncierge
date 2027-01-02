// Types and calls of the domain "actions" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, post } from './http';
import type { SchemaReference } from './ecosystem';
import type { AssignmentPart } from './groups';
import type { MaskedField, ShownValue } from './messages';
import type { TopicReader } from './topics';
import type { ACL, ACLCopy, ACLRecipe, QuotaEntity } from './security';

/** The path of the execution of an action, under `/api/v1`. */
export const executePath = (c: string) => `/clusters/${encodeURIComponent(c)}/actions/execute`;

/** The body of the execution of an action: what `api.actionRun` sends, and what the panel shows as the equivalent call, built here once so that the two cannot differ. */
export const executeBody = (body: ActionBody, fingerprint: string, confirm?: string, atRun?: Partial<ActionBody>, reason?: string, executionToken?: string) => ({
  ...body,
  ...atRun,
  fingerprint,
  confirm,
  reason: reason || undefined,
  execution_token: executionToken || undefined,
});

/** The schema a message.produce encodes with: a subject and a version (1 or more) or `latest`; `message` is the qualified name of a Protobuf message (the first one by default). */
export interface ProducedSchema {
  subject: string;
  version?: number;
  latest?: boolean;
  message?: string;
}

/** One message of a message.produce of several. */
export interface ProducedMessage {
  key?: string;
  value?: string;
  headers?: Record<string, string>;
}

/** What became of one message of a gesture: written (acknowledged at `partition` and `offset`), refused (`error`) or unknown (no answer: it may be written). */
export interface ProducedResult {
  index: number;
  state: 'written' | 'refused' | 'unknown';
  partition?: number;
  offset?: number;
  error?: string;
}

/** The result of a message.produce of several messages; `partial` when some were not written (the answer then carries a `partial_write` warning). */
export interface ProducedOutcome {
  status: 'written' | 'partial';
  total: number;
  written: number;
  refused: number;
  unknown: number;
  messages: ProducedResult[];
}

/** What a schema of the registry said of a side of a message to produce, as the preview gives it; `size` is the encoded bytes of that message. */
export interface ProducedSchemaInfo {
  id: number;
  subject: string;
  version: number;
  type: 'AVRO' | 'PROTOBUF' | 'JSON';
  message?: string;
  size?: number;
}

/** One message of the preview of a message.produce of several: where it goes and how, what it weighs, whether it conforms to its schema. */
export interface ProducedPreviewMessage {
  index: number;
  /** As typed; absent from the preview that a request keeps. */
  key?: string;
  /** The value as sent (encoded when a schema encodes it), in bytes. No digest of it is served: it would let a masked field with few values be guessed. Absent, like `key_size` and `header_size`, when the sizes are rounded (see `ProducedPreview.sizes_rounded`). */
  size?: number;
  /** The digest of the value as sent: in the answer to the preview of the person who types the gesture, and in the journal and the preview that a request keeps when no rule of the masking aims at the topic (`content_withheld` says when one does). */
  sha256?: string;
  /** -1 when `partition_by` is `client`: nothing decides, the client picks as it goes. */
  partition: number;
  /** `chosen`: the partition of the gesture; `key`: the key decides, as the Java client hashes it; `client`: no promise. */
  partition_by: 'chosen' | 'key' | 'client';
  key_size?: number;
  header_size?: number;
  /** Key, value and headers together; rounded up to a power of two when the sizes are rounded. */
  bytes: number;
  conformity: 'none' | 'conform' | 'refused';
  value_schema?: ProducedSchemaInfo;
  key_schema?: ProducedSchemaInfo;
  /** Set on the preview of now of a request that waits, for who may read it (see `ProducedContent`). */
  content?: ProducedContent;
}

/** The `after` of the preview of a message.produce of several messages. */
export interface ProducedPreview {
  count: number;
  /** The total of the messages; rounded up to a power of two when `sizes_rounded`. */
  bytes: number;
  /** Set, on the preview of a request read by someone other than its author whom the masking of the topic hides something from: the sizes are rounded up to a power of two and the sizes of the parts (`size`, `key_size`, `header_size`) are not given, for the length of a masked field would follow from them. Shown as `≤`. */
  sizes_rounded?: boolean;
  /** `masking` on what the journal and a request keep of the preview when a rule of the masking aims at the topic: the key and the digests of the messages are not kept. Absent when no rule does (the journal then keeps the key typed and the `sha256` of each message). */
  content_withheld?: string;
  /** Always false: Kafka writes message by message. */
  atomic: boolean;
  /** The partitions of the topic, which the fingerprint holds. */
  partitions: number;
  /** The header added to each message, and what its value will be (`audit_entry`: the number of the entry of the journal). */
  header: string;
  header_value: string;
  max_message_bytes?: number;
  value_schema?: ProducedSchemaInfo;
  key_schema?: ProducedSchemaInfo;
  messages: ProducedPreviewMessage[];
}

/** What to do. Each kind takes its fields. */
export interface ActionBody {
  /** The action must wait for a second operator: refused with 409 `approval_not_required` (nothing runs) when the cluster would run it at once. Sent with the execution. */
  require_approval?: boolean;
  /** The action: topic.delete, offsets.reset, group.delete (a group with no member), group.remove_member (a static member)... */
  kind: string;
  /** A preview that tries nothing on the cluster: the panel asks one without a click. */
  no_try?: boolean;
  /** A message.produce still being typed: previewed on the last reading, with no execution_token, and neither run nor submitted. */
  draft?: boolean;
  topic?: string;
  topics?: string[];
  group?: string;
  /** The groups an alignment or a deletion of offsets changes at once on `topics`, in place of `group`. */
  groups?: string[];
  /** On a creation, the count; on topic.partitions, the new total; on a topic.copy, the count of the copy (that of its source when absent). */
  partitions?: number;
  replication?: number;
  /** Keys to set; null removes a key. */
  config?: Record<string, string | null>;
  partition?: number;
  /** Limits a reset, a deletion of offsets, a purge or a move to these partitions. */
  only?: number[];
  /** On a placement.move, the partitions of several topics that move in one job, in place of `topic` and `only`; on a placement.undo, the partitions of the job that go back; on an offsets.reset or offsets.skip, the partitions of the group that the plan takes and no others. */
  parts?: { topic: string; partitions: number[] }[];
  /** On a placement.cancel, the reassignments outside Koncierge to cancel, each partition with the target the operator saw. */
  reassigned?: { topic: string; parts: { partition: number; to: number[] }[] }[];
  key?: string;
  value?: string;
  headers?: Record<string, string>;
  /** A message.produce of 1 to 100 messages (and 1 MiB encoded in all), in place of `key`, `value` and `headers`; `partition`, `value_schema` and `key_schema` hold for all. */
  messages?: ProducedMessage[];
  /** A message.produce whose `value` (and `key`) is JSON that a schema of the registry encodes. */
  value_schema?: ProducedSchema;
  key_schema?: ProducedSchema;
  /** earliest, latest, an offset, date:<ms>, `shift:<±n>` (each position moves by n offsets) or `positions` (only the positions given move); on a purge, date:<ms>, keep:<n>, an offset or `positions` (up to the positions of `group` on the topic). On an offsets.skip: `shift:+n` or `positions`. */
  to?: string;
  /** On an offsets.reset or an offsets.skip, positions given by partition: with `to: 'positions'` only they move, with another target they replace its lines (a plan modified by hand); on a jump, each is the message up to which the group jumps, included. */
  positions?: { topic: string; partition: number; offset: number }[];
  /** On a reset or a jump of a Kafka Streams application: the warning was read (the blocker `streams_app` stops the plan without it). */
  streams?: boolean;
  /** A group, oldest or newest; on a copy, the topic copied; on an offsets.reset with `fresh`, only the label of the group the positions were taken from. */
  source?: string;
  /** On an offsets.reset: makes a group that does not exist yet, positioned by `positions` (`to: 'positions'`; `date:<ms>` only resolves them, it is never run). `topics` is required; `parts` and `only` are not taken. */
  fresh?: boolean;
  /** On a group.remove_member, the member to remove: its identifier and its static identity (`group.instance.id`), both as the preview read them. */
  member?: string;
  instance?: string;
  keep?: string;
  force?: boolean;
  /** On a transfer, deletes the offsets of the source once copied. */
  erase?: boolean;
  /** On an election of the leaders, reorders the replicas first so that the leaders spread. */
  balance?: boolean;
  /** placement.leaders: the brokers whose leaders are taken away (reordering, then election; nothing is copied). */
  away?: number[];
  /** placement.undo of a removal: give back only what is ready. */
  ready_only?: boolean;
  audit_id?: number;
  /** The brokers that the replicas of a move leave; the others stay. */
  from?: number[];
  /** Where the replicas of a move may go. */
  brokers?: number[];
  /** The broker that a drain empties. */
  broker?: number;
  /** The job that an undo takes back. */
  job?: number;
  /** The throttle of a job of moves, in bytes per second; on a replay, the most messages per second (0 or absent: no brake). */
  rate?: number;
  /** What a plan of moves evens out, in order, each within its tolerance (a share of the mean); none keeps disk, replicas, leaders. */
  criteria?: PlanCriterion[];
  /** A rebalance or a drain: a broker whose recent CPU is over `cap_cpu` (a share from 0 to 1) or whose host moves more than `cap_net` bytes per second receives no copy; absent, no ceiling. */
  cap_cpu?: number;
  cap_net?: number;
  /** A rebalance only: limited to a family, a team or some topics (one of them, the internal topics of Kafka left out unless `internal`). */
  within?: RebalanceScope;
  /** A rebalance only: brokers that receive no copy. */
  avoid?: number[];
  /** What only the execution takes, and nothing keeps: the password of a scram.upsert, when typed. */
  password?: string;
  /** The exact ACLs of an acl.create or an acl.delete. */
  acls?: ACL[];
  /** The ACLs of a producer or a consumer, for an acl.create. */
  recipe?: ACLRecipe;
  /** The rights of an account given to another, for an acl.create: only one of `acls`, `recipe` and `copy`. */
  copy?: ACLCopy;
  /** The SCRAM account, its credential and its iterations (8192 by default). */
  user?: string;
  mechanism?: string;
  iterations?: number;
  /** What a quota applies to, its limits (quota.set), the limits removed (quota.delete, all by default). */
  entity?: QuotaEntity[];
  limits?: Record<string, number>;
  keys?: string[];
  /** The subject whose compatibility level a schema.compat changes; the level of the whole registry when absent. */
  subject?: string;
  /** The compatibility level a schema.compat sets. */
  level?: string;
  /** A schema.compat removes the level of the subject, which then follows the global one. */
  reset?: boolean;
  /** The schema a schema.register registers, its type (AVRO when absent) and the schemas it imports. */
  schema?: string;
  schema_type?: 'AVRO' | 'PROTOBUF' | 'JSON';
  references?: SchemaReference[];
  /** A schema.delete deletes one version (scope 'version', with version) or the whole subject (scope 'subject'); permanent removes what was deleted first. */
  scope?: 'version' | 'subject';
  version?: number;
  permanent?: boolean;
  /** The Kafka Connect cluster and the connector that a connector.pause, connector.resume, connector.stop, connector.restart, connector.offsets or task.restart acts on (connector.bulk: `connect` and `connectors`). */
  connect?: string;
  connector?: string;
  /** A connector.log: the logger (class or package), its level and, to open a temporary level, the minutes (5, 15, 30, 60); without `minutes` it puts back the level of origin. */
  logger?: string;
  log_level?: string;
  minutes?: number;
  /** The number of the task, from 0, that a task.restart restarts. */
  task?: number;
  /** A connector.restart takes the tasks of the connector too; with only_failed, the tasks that failed only (and the connector if it failed). */
  include_tasks?: boolean;
  only_failed?: boolean;
  /** A connector.bulk does this to each of its `connectors` (1 to 200 names of the Connect cluster `connect`). */
  op?: 'restart_failed' | 'pause' | 'resume' | 'stop';
  connectors?: string[];
  /** A connector.offsets of a stopped source: erase all its offsets, or change these partitions (an `offset` null erases the partition). */
  reset_offsets?: boolean;
  source_offsets?: { partition: Record<string, unknown>; offset: Record<string, unknown> | null }[];
  /** The class of the connector that a connector.create makes. */
  plugin?: string;
  /** The settings of a connector.create, or the whole configuration of a connector.config (a value read masked and sent back keeps its value); secrets in the clear, masked in every answer; not `config`, which is the one of a topic. */
  settings?: Record<string, string>;
  /** A topic.replay produces again the messages of `topic` on `target`, a topic of the cluster, itself included. */
  target?: string;
  /** A topic.replay onto another cluster: the cluster that `target` is on (an operator of both, both open to actions); absent or the cluster of the source, the same cluster. */
  target_cluster?: string;
  /** Where the range starts and ends, in every partition: none, an offset, or date:<ms>; the filters are `key` and `value`, as the reading of messages has them. */
  start?: string;
  end?: string;
}

export type CriterionName = 'disk' | 'replicas' | 'produced' | 'read' | 'leaders';

export interface PlanCriterion {
  name: CriterionName;
  tolerance: number;
}

export interface ActionNote {
  code: string;
  detail?: string;
  /** schema_ids_untranslated with only one registry among the two clusters: the side that has none. */
  side?: 'source' | 'target';
  /** On a message.produce of several messages, the message (from 0) the note is about. */
  index?: number;
  /** On `offsets_refused` and `offsets_warning`: the cause (`no_offsets`), and `names` what it names (`['billing']`); `detail` is the English sentence. */
  reason?: string;
  names?: string[];
  /** On a note about the schema of the key or of the value of a message.produce: which of the two. */
  part?: 'key' | 'value';
  /** On `encode_failed`: the fields refused (50 at most), of the side `part`. Absent: a refusal of no field. */
  fields?: ActionNoteField[];
  /** How many more fields are refused than `fields` lists. */
  fields_more?: number;
}

export interface ActionNoteField {
  /** Where the field is in the JSON (`lines[1].sku`); empty for the value itself, and for Protobuf. */
  path: string;
  code: 'missing' | 'unknown' | 'value';
  /** A type (`int`), or the values taken, each written as JSON (`"EUR", "GBP"`). Absent when not known. */
  expected?: string;
  /** In English; cites what was written. For an approver who is not the author, it and `path` say `(value hidden)` in place of what was written. */
  detail: string;
}

export interface OffsetChange {
  group: string;
  topic: string;
  partition: number;
  /** -1 when the group has no offset there. */
  old: number;
  /** -1 when the offset is deleted. */
  new: number;
}

/**
 * One message of a message.produce as the preview of now of a request that waits gives it to its author (as typed) and to
 * an operator of the cluster who decides it (through the masking of their own rights on the topic, as a reading shows it).
 * It sits in `after.content` (first form) or in `after.messages[i].content` (a list); `key` is then no longer in the
 * summary of the message. `reason` is set on a value hidden whole (`undecodable`), and `masked` says which fields the masking hid.
 */
export interface ProducedContent {
  key: ShownValue;
  value: ShownValue;
  headers?: Record<string, string>;
  masked?: MaskedField[];
}

/** What an action would do; computing it writes nothing. */
export interface PlanValidatedView {
  at: string;
  throttle?: { brokers: number; topics: number };
  alter?: boolean;
  /** The write that the cluster accepted without making it: config, quota, create or partitions. */
  what?: string;
  not?: string[];
  // What the cluster could not judge (alter, throttle): then the plan is not shown as validated.
  unjudged?: string[];
}

export interface ActionPlan {
  kind: string;
  target: string;
  destructive: boolean;
  /** The name to type again on a destructive action. */
  confirm?: string;
  reversible: boolean;
  blockers: ActionNote[];
  warnings: ActionNote[];
  /** What the cluster accepted of the plan without writing it (ValidateOnly), and what Kafka does not validate. */
  validated?: PlanValidatedView;
  before?: unknown;
  after?: unknown;
  changes?: OffsetChange[] | null;
  /** All the changes, when `changes` shows only the first ones. */
  changes_total?: number;
  /** For a message.produce read by someone other than its author (the preview of now of a request that waits, and the preview that it kept), a ticket made for that reader and that request instead of the fingerprint: it moves when the plan does, and is sent back to approve as it is. */
  fingerprint: string;
  /** Only on the preview of a message.produce: the gesture runs once, and its execution sends this token back with the fingerprint. A second call with the same token never writes: it gives back what the first recorded (see `produce_result_unknown`). */
  execution_token?: string;
  /** Only on a schema.compat or a schema.register: who reads the subject and which side to update first (information, outside the fingerprint). */
  schema_readers?: SchemaReaders;
  /** Only on the preview of an ACL, an account or a quota, and never while it is blocked: the command of the tools of Kafka that does the same (a copy, outside the fingerprint; `file` is the content of the file an account reads, with <password>). `traced`: the Journal would see the change made that way. */
  kafka?: { command: string; file?: string; traced: boolean };
}

/** Who reads a subject, from the collection (SCH-12). */
export interface SchemaReaders {
  order: 'consumers_first' | 'producers_first' | 'any' | 'none';
  level: string;
  /** The reading of the cluster that the groups come from (ms). */
  read_at?: number;
  topics?: { name: string; rate?: number; readers: TopicReader[] }[];
  /** For the global level: how many subjects follow it. */
  followers?: number;
  /** For the global level: how many subjects were never detailed (not counted in followers). */
  unknown?: number;
  unavailable?: 'cluster_not_read' | 'registry_not_collected';
}

/** One broker before and after a plan of moves. */
export interface BrokerBalance {
  id: number;
  replicas: number;
  replicas_after: number;
  leaders: number;
  leaders_after: number;
  bytes: number;
  bytes_after: number;
  /** Replicas that arrive, and replicas that leave. */
  in: number;
  out: number;
  bytes_in: number;
  /** -1 when unknown. */
  disk_percent_after: number;
}

/** One partition that a plan moves. */
export interface ReplicaMove {
  topic: string;
  partition: number;
  from: number[];
  to: number[];
  bytes: number;
}

/** What the preview of a group.delete says besides the positions it erases (`changes`): the topics, what each of the three issues would cost, the setting that makes Kafka erase them. */
export interface GroupDeleteView {
  group: string;
  state: string;
  topics: { topic: string; partitions: number; earliest_messages: number; latest_messages: number }[];
  positions: number;
  /** The last commit and the last reading with a member that Koncierge saw, ms. */
  last_commit?: number;
  last_member?: number;
  /** offsets.retention.minutes as a broker says it, and the date (ms) from which Kafka would erase the positions of the group if it stayed empty, estimated from the last reading with a member. */
  offsets_retention_minutes?: number;
  expires_at?: number;
  /** What an application of the group that starts again would meet, by its auto.offset.reset (which Kafka does not say). */
  earliest_messages: number;
  latest_messages: number;
  none_partitions: number;
}

/** What the preview of a group.remove_member says: the member, the partitions it frees, the members that stay, the session timeout it declared (a fact, no countdown). */
export interface MemberRemoveView {
  group: string;
  member: { id: string; instance_id: string; client_id?: string; client_host: string; parts: AssignmentPart[]; partitions: number };
  stays: { id: string; instance_id?: string; client_host: string; partitions: number }[];
  /** The member is the last one: the group becomes empty, its positions stay. */
  empty: boolean;
  session_timeout_ms?: number;
  /** Unix ms of the last advance of a partition of the member, when none has advanced since (the stream of commits saw it); absent when not known. */
  stalled_since?: number;
}

/** What a transfer of reading does, partition by partition: the offset of the source, of the target now and after; null without one. */
export interface TransferView {
  source: string;
  target: string;
  topic: string;
  erase: boolean;
  partitions: { partition: number; source: number | null; target: number | null; after: number | null }[];
}

/** One partition of a purge: where its log starts now, where it will start, where it ends; `clamped` says that the offset asked lay outside the log. */
export interface PurgeRow {
  partition: number;
  start: number;
  to: number;
  end: number;
  removed: number;
  clamped?: 'start' | 'end' | 'deleted';
  /** A purge up to the positions of a group: where the group stands on the partition; -1 when it has none (the partition is not purged). */
  position?: number;
}

/** What a purge does, partition by partition: the messages of the partitions chosen now, and those that go. */
export interface PurgeView {
  partitions: PurgeRow[];
  messages: number;
  removed: number;
  /** A purge up to the positions of a group: the group followed, and the other groups the purge catches up (most lost first). */
  group?: string;
  caught?: { group: string; lost: number }[];
}

/** What a copy of a topic creates: the settings it takes, null for none. */
export interface CopyView {
  source: string;
  partitions: number;
  replication: number;
  config: Record<string, string | null> | null;
}

/** One partition that an election gives back to its first replica. */
export interface Election {
  topic: string;
  partition: number;
  /** -1 without a leader. */
  from: number;
  to: number;
}

/** What a plan of moves changes. `moves` and `elections` stop at 200, `partitions` counts them all. */
/** The partitions that a plan could not place for one reason (`brokers_without_rack:13,14` carries its detail): how many, and the first ones named. */
export interface RefusedGroup {
  reason: string;
  n: number;
  partitions: { topic: string; partition: number }[];
}

export interface PlacementView {
  /** What the plan could not place, grouped by reason. */
  refused?: RefusedGroup[];
  partitions: number;
  bytes: number;
  /** The share of `bytes` copied from a leader in another rack. */
  bytes_between_racks?: number;
  rate?: number;
  /** A floor: the broker that receives the most, at the throttle. */
  seconds?: number;
  /** The brokers the plan touches (they receive or lose copies, or change leaders), all of them on a small cluster, and in a plan of the journal from before. */
  brokers: BrokerBalance[];
  /** The brokers `brokers` leaves out, by rack. */
  untouched?: { rack: string; brokers: number }[];
  moves: ReplicaMove[];
  /** An undo of picked partitions: those that changed since their job, with the placement the job had left them. */
  since?: { topic: string; partition: number; left: number[] }[];
  elections?: Election[];
  /** A balance of the leaders: `partitions` are reordered, `elected` more keep their order. */
  elected?: number;
  /** The gap between the brokers alive that lead the most and the fewest, in percent of their mean. */
  leader_spread?: { before: number; after: number };
  /** Each criterion of a rebalance, or of a plan given criteria: its spread before and after, and its tolerance, in percent. */
  criteria?: { name: CriterionName; tolerance: number; before: number; after: number }[];
  /** A rebalance only: what the first criterion of copies would move at twice its tolerance (in percent), said when it spares a fifth of the bytes or more. Not the plan that runs. */
  looser?: { criterion: CriterionName; tolerance: number; partitions: number; bytes: number };
  /** The brokers a ceiling of CPU or network left out of the destinations, with what was measured; a broker over both ceilings is listed twice. */
  capped?: CappedBroker[];
  /** How long the plan should take: a floor, and a high bound when a past job gives one. */
  estimate?: PlanEstimate;
  /** A rebalance that stopped at the ceiling of partitions of a plan. */
  partial?: { limit: number; budget?: boolean };
  /** A rebalance limited to a part of the cluster: which, and how much of the cluster it is. */
  scope?: ScopeView;
  /** The brokers a rebalance was asked to send nothing to. */
  avoid?: number[];
}

export interface PlanEstimate {
  low_s: number;
  high_s?: number;
  /** What fixes the floor: a broker that receives (in), a leader that sends (out), the lots. */
  broker: number;
  direction: 'in' | 'out' | 'lots';
  lots_s: number;
  /** The part of the throttle that the last comparable job of the cluster held (same kind, partitions of a close size). */
  share?: number;
  /** Why there is no high bound: no comparable job, or the lots fix the floor and the throttle says nothing of them. */
  no_high?: 'no_job' | 'lots';
}

export interface ScopeView {
  kind: 'family' | 'team' | 'topics';
  name?: string;
  /** For a scope of topics, those it covers, sorted; the internal topics that were named and left out are not there. */
  topics?: string[];
  internal?: boolean;
  /** The internal topics that the scope covers and leaves out. */
  internal_left?: string[];
  topic_count: number;
  partitions: number;
  bytes: number;
  cluster_partitions: number;
  cluster_bytes: number;
  /** The partitions outside the part that break the rule of the racks, which this plan leaves be. */
  outside_rule?: number;
}

export interface CappedBroker {
  broker: number;
  /** process_cpu, host.cpu_busy (a share from 0 to 1) or host.net_bytes (bytes per second). */
  metric: string;
  value: number;
  cap: number;
  age_ms: number;
}

/** One measure of a broker, as the ceilings read it; absent when it is older than `fresh_ms`. */
export interface LoadMeasure {
  value: number;
  metric: string;
  age_ms: number;
}

export interface BrokerLoad {
  broker: number;
  host?: string;
  cpu?: LoadMeasure;
  net?: LoadMeasure;
}

export type MoveState = 'running' | 'paused' | 'cancelling' | 'finishing' | 'done' | 'cancelled';

export type MoveItemState = 'pending' | 'moving' | 'done' | 'failed' | 'cancelled';

/** A set of partitions moved in lots. */
export interface MoveJob {
  id: number;
  cluster: string;
  kind: string;
  target: string;
  actor: string;
  state: MoveState;
  /** In pause, why; running or finishing, the last error. */
  reason?: string;
  rate: number;
  /** The brokers there at its start or its last resume. */
  brokers: number[];
  created: number;
  updated: number;
  ended?: number;
  /** The partitions by state, and the bytes to copy by state. */
  counts: Partial<Record<MoveItemState, number>>;
  /** The elections alone of a job (the order kept, only the lead given), by state (done, failed), apart: `counts` holds the failed ones only. */
  elections?: Partial<Record<'done' | 'failed', number>>;
  bytes: Partial<Record<MoveItemState, number>>;
  /** A rebalance: what it was asked (part of the cluster, brokers set aside, criteria, throttle), to prepare the next plan. */
  request?: MoveRequest;
  /** The plan stopped at the ceiling of partitions of a plan: more is left to do. */
  partial?: boolean;
  /** The duration its preview estimated, in seconds. */
  estimate_low_s?: number;
  estimate_high_s?: number;
  /** The estimate of the end, for a job that is not over (the list only). */
  eta?: MoveETA;
  /** How many moves a broker takes at once, in each direction (5 unless changed; a job of before reads 5, an older answer none). */
  per_broker?: number;
  /** What caused the pause in force, kept by the job; the page reads `progress.pause`. */
  pause_detail?: Record<string, unknown>;
}

/** The numbers of moves at once that a job may be set to. */
export const PER_BROKER_CHOICES = [1, 2, 3, 5, 10] as const;

export type MoveETAState = 'measuring' | 'running' | 'paused' | 'stalled' | 'bytes_unknown' | 'interrupted' | 'partial';

/** An estimate of the end of a job: never a promise. */
export interface MoveETA {
  state: MoveETAState;
  /** Bytes per second in all, and for each broker that receives. */
  rate: number;
  rate_per_receiver: number;
  receivers: number;
  /** The running time the speed was taken on, in seconds. */
  window_s: number;
  /** The lowest and the highest speed for each receiving broker among the slices of 5 minutes of the last hour; absent when it never varied. */
  hour_low?: number;
  hour_high?: number;
  /** The date of the last reading of the sizes that the estimate stands on (ms). */
  sizes_at?: number;
  /** The receivers that the collection has set aside, whose sizes are kept: the measure is then partial. */
  muted?: number[];
  end_ms?: number;
  end_low_ms?: number;
  end_high_ms?: number;
  /** A receiver with work left has no end: `end_ms` is the earliest one. */
  at_least?: boolean;
}

/** A reading of a job, one for each reading of the sizes of the replicas. */
export interface MoveSample {
  at: number;
  copied: number;
  running: boolean;
  receivers: number;
  /** Of the receivers, how many the collection had set aside (their sizes were kept, not read). */
  muted?: number;
  rate: number;
}

export interface MoveProgress {
  copied: number;
  to_copy: number;
  /** False when no size of replica was read: `copied` counts only the done partitions. */
  bytes_known: boolean;
  /** A partition in progress is not read: `copied` is a minimum. */
  copied_at_least?: boolean;
  capture_at?: number;
  sizes_at?: number;
  throttle: number;
  eta?: MoveETA;
  samples: MoveSample[];
  /** What a job that is not over still asks of each broker (absent for a balance of the leaders and for a job that is over). */
  brokers?: MoveBrokerLoad[];
  /** Bytes to send whose leader the last capture does not say. */
  send_unknown_bytes?: number;
  /** What a pause for the health of the cluster says; absent for any other job or pause. */
  pause?: MovePause;
  /** Each broker that replicas of the job arrive on, and each one they leave. */
  receivers?: MoveReceiver[];
  givers?: MoveGiver[];
  /** Every slow broker is on this machine, and a receiver of another one is at the throttle. */
  slow_host?: { host: string; brokers: number[]; rate: number };
  /** The next notch of the throttle, and the earliest end it would give. */
  faster?: { rate: number; broker: number; end_ms: number };
  /** Bytes copied by each receiving broker at each date; only when asked with `series`. */
  series?: { at: number[]; brokers: Record<string, number[]> };
  /** A job of leaders: the leaders of each broker before and after it. */
  leaders?: { broker: number; before: number; after: number }[];
}

/** The disks of a broker, in bytes; `after` once the job is done. */
export interface MoveDisk {
  used: number;
  total: number;
  after: number;
}

export interface MoveReceiver {
  broker: number;
  host: string;
  rack: string;
  partitions: number;
  moving: number;
  pending: number;
  done: number;
  failed: number;
  total_bytes: number;
  copied_bytes: number;
  /** The sizes of this broker are not read: `copied_bytes` is a minimum. */
  copied_at_least?: boolean;
  /** It holds no replica outside this job. */
  fresh: boolean;
  /** Absent from the last capture. */
  lost: boolean;
  rate?: number;
  state?: MoveETAState | 'waiting';
  end_ms?: number;
  /** When it had nothing more to receive (ms). */
  ended_ms?: number;
  /** Face to the throttle: at it, well under it, or between. */
  pace?: 'capped' | 'slow' | 'free';
  disk?: MoveDisk;
}

export interface MoveGiver {
  broker: number;
  host: string;
  rack: string;
  partitions: number;
  done: number;
  bytes: number;
  /** What it serves as the leader, which is not what leaves it. */
  serve_bytes: number;
  disk?: MoveDisk;
}

/** A line of a job asked with `rows=short`: the replicas in full and in order. */
export interface MoveRow {
  t: string;
  p: number;
  before: number[];
  after: number[];
  bytes: number;
  copied?: number;
  state: MoveItemState;
  error?: string;
}

/** What a job still asks of one broker. */
/** Replicas that leave `from` and arrive on `to` in a job; `from` is -1 (a new copy) when the factor was raised. */
export interface MovePair {
  from: number;
  to: number;
  partitions: number;
  counts: Record<string, number>;
  bytes: number;
  copied: number;
  left: number;
  done: boolean;
}

export interface MoveBrokerLoad {
  broker: number;
  /** Still to receive, and still to send as the leader of the partitions that arrive elsewhere. */
  receive_bytes: number;
  send_bytes: number;
  /** The moves sent and not ended that bring a replica to the broker, or take one from it. */
  receiving: number;
  giving: number;
}

/** A partition that a pause names, as the last capture reads it. */
export interface PausedPartition {
  topic: string;
  partition: number;
  /** False when the capture no longer has it (its topic is gone). */
  known: boolean;
  replicas?: number[];
  isr?: number[];
  min?: number;
  /** Fewer in-sync replicas than the minimum, now. */
  under?: boolean;
}

/** What caused the pause of a job for the health of the cluster: the partitions (50 at most), what they have in common, since when it is over. */
export interface MovePause {
  partitions?: PausedPartition[];
  /** How many caused it (or, for a lost broker, name it in the job). */
  total?: number;
  still_under?: number;
  /** The brokers out of the ISR of every partition still under its minimum. */
  common?: number[];
  /** For a lost broker, the partitions of the job that name it by state. */
  named?: Partial<Record<MoveItemState, number>>;
  read_at?: number;
  /** Nothing holds the job any more since this date (ms); said once it has lasted 10 minutes. */
  healthy_since?: number;
  /** What holds the job at the last observation of its health: `under_min_isr`, `broker_lost`, `health_unknown`; absent when nothing does. */
  now?: string;
}

/** What a rebalance asked. */
export interface MoveRequest {
  /** A removal of leaders: the brokers they leave. */
  away?: number[];
  within?: RebalanceScope;
  avoid?: number[];
  criteria?: { name: CriterionName; tolerance: number }[];
  cap_cpu?: number;
  cap_net?: number;
  rate?: number;
}

/** The part of the cluster that a rebalance covers: one of family, team and topics. */
export interface RebalanceScope {
  family?: string;
  team?: string;
  topics?: string[];
  /** Take in the topics that Kafka declares internal. */
  internal?: boolean;
}

/** What a rebalance of a part of the cluster covers today: how many topics the part holds, or that it is gone. */
export interface MoveScope {
  topics: number;
  gone?: 'family' | 'team' | 'topics';
}

/** How a job that ended went (the page of the job only). */
export interface MoveSummary {
  /** Milliseconds from its start to its end, and the running time of it (the pauses left out). */
  duration_ms: number;
  running_ms: number;
  /** Bytes per second for each broker that received, on average; absent without readings. */
  rate_per_receiver?: number;
  /** The part of the throttle held, between 0.2 and 1; absent when it cannot be said. */
  held_share?: number;
  /** A rebalance: the spread of each criterion on the last capture, face to its tolerance, in percent. */
  criteria?: { name: CriterionName; tolerance: number; spread: number; /** The spread had the job been undone. */ before?: number }[];
  /** When the spreads were measured (ms): at the end of the job. With `criteria_today`, the last capture's. */
  criteria_at?: number;
  /** The spreads are those of the last capture, not of the end of the job (the job kept none). */
  criteria_today?: boolean;
  /** What the job covered and the cluster no longer has: nothing is measured in its place. */
  gone?: 'family' | 'team' | 'topics';
  /** The next plan is not offered: what the job covered is gone, or another job has run since. */
  no_next?: boolean;
}

/** One partition of a replay: the range it reads, as the plan counted it. */
export interface ReplayRow {
  partition: number;
  /** The first offset of the range, the offset it stops before, the end of the log when it was read. */
  from: number;
  until: number;
  end: number;
  messages: number;
  bytes: number;
}

/** What a replay does. */
export interface ReplayView {
  source: string;
  target: string;
  /** The cluster that `target` is on, when it is not the one of the source; absent for a replay on the same cluster. */
  target_cluster?: string;
  /** Each message goes to the partition it came from. */
  keep_partitions: boolean;
  source_partitions: number;
  target_partitions: number;
  key?: string;
  value?: string;
  partitions: ReplayRow[];
  messages: number;
  bytes: number;
  limit: number;
  /** The most messages per second the replay produces; absent for no brake. */
  rate?: number;
  /** The groups that read the target. */
  groups: string[];
}

export type ReplayState = 'running' | 'paused' | 'done' | 'cancelled';

/** A range of messages produced again, in the background. */
export interface ReplayJob {
  id: number;
  cluster: string;
  actor: string;
  source: string;
  target: string;
  /** The cluster that `target` is on, when it is not `cluster`; absent for a replay on the same cluster. */
  target_cluster?: string;
  spec: { key?: string; value?: string; keep_partitions: boolean; limit?: number; rate?: number; since?: number; until?: number };
  state: ReplayState;
  /** In pause, why (operator, restart, error:<text>); running, the last error. */
  reason?: string;
  created: number;
  updated: number;
  ended?: number;
  partitions: number;
  partitions_done: number;
  messages: number;
  bytes: number;
  done_messages: number;
  done_bytes: number;
  /** Offsets that the retention of the topic took before they were read, all partitions. */
  lost: number;
  /** The key or the value filters, also for a reader who does not see them. */
  filtered?: boolean;
  /** What the partitions still to finish have not produced. */
  left_messages?: number;
  /** Until when (Unix ms) the retention keeps what is left to replay, -1 with no limit; absent when not known. */
  kept_until?: number;
  /** Messages per second over the last minute; absent when not known. */
  rate_now?: number;
  /** When what is left would be produced (Unix ms); absent when not known. */
  ends_at?: number;
}

export interface ReplayRows {
  partitions: number;
  messages: number;
  done: number;
}

export interface ReplayDetail {
  job: ReplayJob;
  items: ReplayItem[];
  /** Past 14 partitions: those before the one being read, that one, those after. */
  progress?: { before: ReplayRows; current: ReplayRows; after: ReplayRows };
  /** Absent when not known. */
  target_partitions?: number;
  target_readers?: string[];
}

/** One partition of a replay. */
export interface ReplayItem {
  partition: number;
  from: number;
  until: number;
  /** The first offset not acknowledged yet: the job resumes there. */
  next: number;
  messages: number;
  bytes: number;
  done_messages: number;
  done_bytes: number;
  /** Offsets of the range that the retention of the topic took before the job read them: the position was below the start of the log. */
  lost?: number;
}

/** One partition of a job. */
export interface MoveItem {
  topic: string;
  partition: number;
  before: number[];
  after: number[];
  bytes: number;
  state: MoveItemState;
  error?: string;
  /** In progress: the bytes copied on its new replicas, at most `bytes`. */
  copied?: number;
}

/** What an execution gives back: the job of a move, a message, the password made for an account. */
export type ActionResult = Record<string, number | string>;

/** A request for approval: the action as it was asked, kept for a second operator. */
export interface ApprovalRequest {
  id: number;
  cluster: string;
  /** The kind of the action: topic.delete, acl.create... */
  kind: string;
  target: string;
  destructive: boolean;
  /** The name to type again to approve a destructive action. */
  confirm?: string;
  author: string;
  reason?: string;
  state: 'pending' | 'running' | 'executed' | 'failed' | 'refused' | 'withdrawn' | 'expired';
  /** Unix ms. */
  created: number;
  /** Unix ms, 24 hours after the request. */
  expires: number;
  decided_by?: string;
  decided?: number;
  decision_reason?: string;
  /** A short JSON, or the message of the error, of an approved execution. */
  result?: string;
  /** The answer of the plan when the request was made: the detail only. */
  preview?: ActionPlan;
  can_decide: boolean;
  /** Why `can_decide` is false for a request that waits. */
  cannot?: 'own' | 'target_role';
  cannot_cluster?: string;
  /** What the preview kept with the request says it does. */
  summary?: { code: string; before?: unknown; after?: unknown; n?: number }[];
  /** A removal of leaders: the brokers it takes them from. */
  away?: number[];
  /** A balance of the leaders: the replicas are reordered before the election. */
  balance?: boolean;
}

/** How a waiting request stands now (`check=1`). */
export type ApprovalCheck = 'ok' | 'moved' | 'blocked';

/** The requests that a second operator decided over the last days. */
export interface ApprovalStats {
  days: number;
  decided: number;
  /** Absent under 5 decisions. */
  median_ms?: number;
  /** Failed over the `days` of the window, not since ever. */
  failed: number;
}

/** A request with its preview of now (the one that is approved), for a request that waits. */
export interface ApprovalDetail extends ApprovalRequest {
  /** The preview computed again, or `error` (its `code` and its message) when it could not be. For a message.produce that waits, the messages are in it (see `ProducedContent`). */
  preview_now?: Partial<ActionPlan> & { error?: { code: string; error: string } };
  /** The request waits, the caller may decide it, and the preview of now has no blocker. */
  can_approve: boolean;
  /** A message.produce that waits: whether its gesture changed since it was asked, said by the server (the same for every reader; the content is no change). Absent for the others. */
  plan_moved?: boolean;
  /** A replay onto another cluster: the cluster it writes to, and which families of which cluster (the request's, then that one) make it wait. */
  target_cluster?: string;
  /** The displayed name of that cluster: the one who operates the source alone does not have it in the store of the clusters. */
  target_cluster_name?: string;
  required_by?: { cluster: string; families: string[] }[];
}

/** What `execute` answers: 200 with the result of what ran, or 202 with the request when the cluster submits the action to approval. */
export interface ActionRun {
  result?: ActionResult;
  /** A message.produce of several messages that Kafka took in part: `partial_write`, neither a success nor an error (`result` says which message is where). */
  warning?: { code: string; detail?: string };
  approval?: ApprovalRequest;
  /** On the answer to a message.produce whose token was consumed (the same two fields are on its errors): the plan is over, only a new preview goes on. */
  plan_finished?: boolean;
  /** With `plan_finished`: the entry of the journal of the gesture. */
  audit_id?: number;
  /** `true`: the answer is the result of the first call, read again (nothing was sent to Kafka this time); `false`: it is the result of this call. */
  replayed?: boolean;
  /** A scram.upsert submitted with no password given: the one made for it, shown once. */
  generated_password?: string;
}

export const actionsApi = {
  /** Says what an action would do, and writes nothing. */
  /** The recent load of the brokers, what the sliders of the ceilings start from: empty without agents. */
  load: (c: string, s?: AbortSignal) => get<{ fresh_ms: number; items: BrokerLoad[] }>(`/clusters/${enc(c)}/load`, {}, s),
  actionPlan: (c: string, body: ActionBody) => post<ActionPlan>(`/clusters/${enc(c)}/actions/plan`, body),
  /** Runs what the preview showed. The answer comes after a new reading of the cluster. */
  /** The requests for approval of a cluster in a state, the latest first, and how many there are in each state. */
  approvals: (c: string, state: string, s?: AbortSignal, before?: number) => get<{ items: ApprovalRequest[] | null; counts: Record<string, number> | null; stats?: ApprovalStats }>(`/clusters/${enc(c)}/approvals`, { state, limit: 200, before }, s),
  /** How the waiting requests that the caller may decide stand now: a slower reading, apart from the list. */
  approvalsCheck: (c: string) => get<{ items: { id: number; check: ApprovalCheck }[] | null }>(`/clusters/${enc(c)}/approvals`, { check: 1 }),
  approval: (c: string, id: number, s?: AbortSignal, stored?: boolean) => get<ApprovalDetail>(`/clusters/${enc(c)}/approvals/${id}`, stored ? { stored: 1 } : {}, s),
  /** Runs the action under the name of the caller, on the preview of now. */
  approve: (c: string, id: number, fingerprint: string, confirm?: string) => post<{ approval: ApprovalRequest }>(`/clusters/${enc(c)}/approvals/${id}/approve`, { fingerprint, confirm }),
  refuse: (c: string, id: number, reason: string) => post<{ approval: ApprovalRequest }>(`/clusters/${enc(c)}/approvals/${id}/refuse`, { reason }),
  /** A body is needed: a POST without one is refused. */
  withdraw: (c: string, id: number) => post<{ approval: ApprovalRequest }>(`/clusters/${enc(c)}/approvals/${id}/withdraw`, {}),
  actionRun: (c: string, body: ActionBody, fingerprint: string, confirm?: string, atRun?: Partial<ActionBody>, reason?: string, executionToken?: string) =>
    post<ActionRun>(executePath(c), executeBody(body, fingerprint, confirm, atRun, reason, executionToken)),
  /** The jobs of moves of a cluster, the latest first, 50 at most. */
  moves: (c: string, s?: AbortSignal) => get<{ items: MoveJob[] }>(`/clusters/${enc(c)}/moves`, {}, s).then((r) => r.items),
  /** A job and one page of its partitions. */
  moveJob: (c: string, id: number, q: { state?: string; error?: string; limit: number; offset: number; broker?: number; series?: 1 }, s?: AbortSignal) => get<{ job: MoveJob; items: MoveItem[]; failures?: { error: string; n: number }[]; progress?: MoveProgress; summary?: MoveSummary; scope?: MoveScope }>(`/clusters/${enc(c)}/moves/${id}`, { ...q }, s),
  /** What an undo can take back of a job, by topic, and which of those partitions moved since. */
  moveRows: (c: string, id: number, q: { limit: number; offset?: number; broker?: number }, s?: AbortSignal) =>
    get<{ job: MoveJob; items: MoveRow[]; progress?: MoveProgress }>(`/clusters/${enc(c)}/moves/${id}`, { ...q, rows: 'short' }, s),
  undoable: (c: string, id: number, s?: AbortSignal) => get<{ topics: { topic: string; partitions: number[]; moved?: number[] }[] }>(`/clusters/${enc(c)}/moves/${id}/undoable`, undefined, s),
  /** What a job moves from one broker to another, from its partitions and the last capture: no call to the cluster. */
  movePairs: (c: string, id: number, s?: AbortSignal) => get<{ pairs: MovePair[]; dropped: number }>(`/clusters/${enc(c)}/moves/${id}/pairs`, undefined, s),
  moveCommand: (c: string, id: number, what: 'pause' | 'resume' | 'cancel') => post<void>(`/clusters/${enc(c)}/moves/${id}/${what}`),
  moveRate: (c: string, id: number, rate: number) => post<void>(`/clusters/${enc(c)}/moves/${id}/rate`, { rate }),
  moveConcurrency: (c: string, id: number, perBroker: number) => post<void>(`/clusters/${enc(c)}/moves/${id}/concurrency`, { per_broker: perBroker }),
  /** The replays of messages of a cluster, the latest first, 50 at most. */
  replays: (c: string, s?: AbortSignal) => get<{ items: ReplayJob[] }>(`/clusters/${enc(c)}/replays`, {}, s).then((r) => r.items),
  /** A replay and one page of its partitions. */
  replayJob: (c: string, id: number, q: { limit: number; offset: number }, s?: AbortSignal) => get<ReplayDetail>(`/clusters/${enc(c)}/replays/${id}`, { ...q }, s),
  replayCommand: (c: string, id: number, what: 'pause' | 'resume' | 'cancel') => post<void>(`/clusters/${enc(c)}/replays/${id}/${what}`),
};
