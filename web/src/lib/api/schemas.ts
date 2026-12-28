// Types and calls of the domain "schemas" of the koncierge REST API: what the collection of the Schema Registry holds
// (its freshness), the history of a subject, who uses it, and what changed in its content (internal/api/openapi/domains/schemas.yaml).
// The list, the subject and the versions are in ecosystem.ts, which the Connect screens share.
import { enc, get, post } from './http';
import type { TopicReader } from './topics';

/** Why the readings of the registry fail, classed. */
export type SchemaStaleReason = 'unreachable' | 'refused' | 'error';

/** How fresh what a screen of the registry shows is: the registry is read by the collection, not when the screen is drawn. */
export interface SchemaCollected {
  /** The registry was never read; the first pass is under way. */
  reading?: boolean;
  /** When what is shown was read (ms). */
  read_at?: number;
  /** When the readings began to fail (ms); what is shown is the last that was read. */
  stale_since?: number;
  stale_reason?: SchemaStaleReason;
  /** The readings that failed in a row, when the next one is tried (ms) and the addresses asked, without credentials; all absent while the registry answers. */
  failed_tries?: number;
  next_try_at?: number;
  addresses?: string[];
}

/** How well the date of a change is known: the second, between two readings (or before one), or not at all. */
export type SchemaPrecision = 'exact' | 'bounded' | 'unknown';

export type SchemaChangeKind = 'registered' | 'soft_deleted' | 'hard_deleted' | 'level' | 'mode';

/** What changed in the content of a version against the one before it. */
export interface SchemaSummary {
  fields?: number;
  added?: number;
  removed?: number;
  changed?: number;
  added_names?: string[];
  removed_names?: string[];
  changed_names?: string[];
}

/** One fact about a subject (or about the registry as a whole), with its date and who did it. */
export interface SchemaHistoryChange {
  kind: SchemaChangeKind;
  version?: number;
  schema_id?: number;
  /** The level or the mode set; for a level, absent: the subject follows the global one. */
  value?: string;
  /** The date, or its high bound. */
  at_ms?: number;
  lo_ms?: number;
  precision: SchemaPrecision;
  source: 'topic' | 'gesture' | 'registry' | 'seen' | 'before';
  actor?: string;
  approver?: string;
  approval_id?: number;
  /** The target to look for in the journal of the gestures: operators only. */
  journal?: string;
  summary?: SchemaSummary;
}

/** A stretch of time with the level that applied; `known: false` before the first date that is known. */
export interface SchemaLevelSegment {
  from_ms: number;
  to_ms?: number;
  level?: string;
  own?: boolean;
  known: boolean;
}

export type SchemaTopicState = 'off' | 'starting' | 'reading' | 'live' | 'denied' | 'absent' | 'failing';

/** Where the reading of the topic of the registry stands. */
export interface SchemaTopicReading {
  state: SchemaTopicState;
  topic?: string;
  /** The cluster that holds the topic. */
  host?: string;
  /** The date of the last record read (ms). */
  read_to?: number;
  next: number;
  end: number;
  start: number;
  error?: string;
  denied_since?: number;
  /** When the cluster that holds the topic stopped answering (ms), for a reading that is failing. */
  failing_since?: number;
  /** The lines of kafka-acls that grant what it asks. */
  copy?: string[];
  /** The records that match no version of this registry. */
  foreign: number;
  skipped?: Record<string, number>;
  /** The records that wait for the registry to be read about their subject. */
  waiting: number;
}

export interface SchemaHistory extends SchemaCollected {
  subject: string;
  /** When Koncierge began to follow the registry (ms). */
  since_ms?: number;
  changes: SchemaHistoryChange[];
  levels: SchemaLevelSegment[];
  /** The changes of the global level and of the mode. */
  global: SchemaHistoryChange[];
  topic: SchemaTopicReading;
}

export interface SchemaUsageRef {
  subject: string;
  version: number;
  name?: string;
}

export interface SchemaUsageTopic {
  name: string;
  match: 'topic_name' | 'topic_record';
  role?: 'key' | 'value';
  /** What is produced into it, in messages per second. */
  rate?: number;
  /** The mean size of its messages, bytes; absent when it is not known (a compacted topic). */
  mean_size?: number;
  last_write?: number;
  never?: boolean;
  /** ms, -1 without a limit; absent: not read. */
  retention_ms?: number;
  /** Compacted and never deleted: the messages of an old version stay. */
  compacted?: boolean;
  readers: TopicReader[];
}

export interface SchemaUsage extends SchemaCollected {
  subject: string;
  /** The reading of the cluster that the topics and the groups come from (ms). */
  at?: number;
  topics: SchemaUsageTopic[];
  /** Why there is no topic. */
  no_topic?: 'record_name' | 'topic_absent' | 'cluster_not_read';
  references: SchemaUsageRef[];
  referenced_by: SchemaUsageRef[];
  /** Only the last version of each subject is looked at. */
  references_scope: 'latest';
}

export type SchemaDiffKind =
  | 'field_added'
  | 'field_removed'
  | 'type_changed'
  | 'default_added'
  | 'default_removed'
  | 'default_changed'
  | 'constraints_changed'
  | 'symbols_added'
  | 'symbols_removed'
  | 'required_added'
  | 'required_removed'
  | 'name_changed'
  | 'number_reused';

export interface SchemaDiffChange {
  /** The field with its parents. */
  path: string;
  kind: SchemaDiffKind;
  old?: string;
  new?: string;
}

/** What the change breaks, for Avro only (the rules of its specification). */
export interface SchemaVerdict {
  backward?: boolean;
  forward?: boolean;
  full?: boolean;
  partial?: boolean;
  breaks?: { path: string; why: string }[];
}

/** A field of a schema, at its path. */
export interface SchemaField {
  path: string;
  type: string;
  /** A primitive, enum, record, array, map, fixed, union, or a logical type. */
  kind?: string;
  nullable: boolean;
  /** As JSON text; absent: none. */
  default?: string;
}

/** One field in one version, the other or both, with what changed in it and why a direction does not hold. */
export interface SchemaRow {
  state: 'same' | 'added' | 'removed' | 'changed';
  old?: SchemaField;
  new?: SchemaField;
  changes?: SchemaDiffChange[];
  /** Codes "backward:…" or "forward:…". */
  why?: string[];
}

/** Who moves first to the newer version, from what each direction reads. */
export type SchemaOrder = 'consumers_first' | 'producers_first' | 'any' | 'none';

export interface SchemaDiffOut {
  subject: string;
  from: number;
  to: number;
  type: 'AVRO' | 'PROTOBUF' | 'JSON';
  /** False when a text could not be read as a schema of its format. */
  comparable: boolean;
  reason?: 'unreadable' | 'format' | 'reference';
  /** The result carries a verdict by level; only Avro has one. */
  judged: boolean;
  /** A schema taken by reference was not read: nothing is concluded. */
  unjudged?: 'reference';
  format?: string;
  fields_old?: number;
  fields_new?: number;
  changes?: SchemaDiffChange[];
  summary?: SchemaSummary;
  verdict?: SchemaVerdict;
  /** The two versions side by side, in the order of the newer one. */
  fields?: SchemaRow[];
  /** The causes that fall on no field. */
  general?: string[];
  /** Absent: not judged. */
  order?: SchemaOrder;
}

/** What the registry says of an identifier (the search, on the click of "Ask the registry"). */
export interface SchemaByID {
  id: number;
  type: 'AVRO' | 'JSON' | 'PROTOBUF';
  /** Where it is registered; none when the registry is older than the route that says it. */
  subjects: { subject: string; version: number }[];
}

export const schemasApi = {
  schemaByID: (c: string, id: number, s?: AbortSignal) => get<SchemaByID>(`/clusters/${enc(c)}/schema-ids/${id}`, {}, s),
  /** The history of a subject, from the collection and the topic of the registry. */
  schemaHistory: (c: string, subject: string, s?: AbortSignal) => get<SchemaHistory>(`/clusters/${enc(c)}/schemas/${enc(subject)}/history`, {}, s),
  /** Who uses a subject: the topics, the groups that read them, the schemas that refer to it. */
  schemaUsage: (c: string, subject: string, s?: AbortSignal) => get<SchemaUsage>(`/clusters/${enc(c)}/schemas/${enc(subject)}/usage`, {}, s),
  /** What changed in the content between two versions (from the one before, to the one after). */
  schemaDiff: (c: string, subject: string, from: number, to: number, s?: AbortSignal) =>
    get<SchemaDiffOut>(`/clusters/${enc(c)}/schemas/${enc(subject)}/diff`, { from, to }, s),
  /** Read the registry again now (one a pass per ten seconds and per cluster: a 429 says how long to wait, `retry_after_ms`). */
  schemasRefresh: (c: string) => post<SchemaCollected & { done_at: number }>(`/clusters/${enc(c)}/schemas/refresh`),
};
