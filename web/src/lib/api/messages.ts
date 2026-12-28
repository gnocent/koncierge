// Types and calls of the domain "messages" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, send } from './http';
import type { Dated } from './common';

/** The server filters, sorts and pages: the whole list, one page at a time. */
export interface LogGroup {
  group: string;
  offset: number;
  /** Absent when the end of the partition is not known. */
  lag?: number;
  active: boolean;
  /** Age (ms) of the oldest message not read: 0 when nothing waits, null when it is not dated or the view is at a date. */
  behind?: number | null;
  /** The five below come only when the partitions are asked by name. `rate`: msg/s read of the partition, absent when not measured. */
  rate?: number;
  /** client.id, machine and client.rack of the member that holds the partition; absent when none does. */
  member?: string;
  host?: string;
  rack?: string;
  /** Time to read what waits at `rate`: 0 when nothing waits, absent when it cannot be told. */
  wait_ms?: number;
}

export interface LogPartition {
  partition: number;
  start?: number;
  end?: number;
  groups: LogGroup[] | null;
}

/** The extent of each partition and where the groups stand. No content. */
export interface TopicLog extends Dated {
  partitions: LogPartition[];
  groups_total: number;
  /** This user may open the messages. */
  readable: boolean;
  enabled: boolean;
  /** When the offsets were read, which `behind` is counted from; absent at a date. */
  offsets_at?: number;
  /** Some consumer groups did not answer: groups may be missing. */
  groups_incomplete?: boolean;
}

export interface ShownValue {
  text: string;
  /** Empty when the message has none. */
  format?: 'json' | 'text' | 'binary';
  size: number;
  /** `text` is cut for the display (at 64 KiB): the whole is `size`. */
  truncated?: boolean;
  /** A JSON nested deeper than 32 levels: `text` is the compact JSON as written, `format` is text. Nothing is cut for that. */
  unindented?: boolean;
  /** Set when the Schema Registry of the cluster decoded it: `text` is then the JSON. */
  schema?: ShownSchema;
  /** Why bytes that have the header of the registry stay in hexadecimal. */
  undecoded?: string;
  /** Whose the failure is, with `undecoded`: `registry` (it did not answer: read again later) or `message` (the message or its schema: reading again changes nothing). */
  undecoded_why?: 'registry' | 'message';
  /** Set when the masking hid the whole value because it cannot be decoded and a rule aims at a field inside it: `text` is the mask alone. */
  reason?: 'undecodable';
  /** Set when a format was asked for (`key_as`, `value_as`) that this key or value does not fit: it is shown as it is. */
  as_failed?: boolean;
}

/** A field that the masking hid in a message: `key`, `value.<path>` (`value` when whole) or `headers.<name>`. */
export interface MaskedField {
  path: string;
  rule: string;
  method: string;
  category: string;
  /** Set on a value hidden whole for want of a way to reach the fields: the fields the rules aim at. */
  targets?: { path: string; rule: string }[];
}

/** One rule of the masking that aims at a topic, for one field. */
export interface MaskingRule {
  field: string;
  method: string;
  category: string;
  rule: string;
  pattern: string;
}

/** GET /clusters/{id}/topics/{name}/masking: the rules of a topic and whether the caller is exempted from them. */
export interface TopicMasking {
  rules: MaskingRule[];
  unmasked: boolean;
  exempt_by: 'user' | 'group' | null;
}

/** The schema a key or a value was decoded with. Subject and version are absent when the registry does not say them. */
export interface ShownSchema {
  subject?: string;
  version?: number;
  id: number;
  type: 'AVRO' | 'PROTOBUF' | 'JSON';
}

export interface Message {
  partition: number;
  offset: number;
  timestamp: number;
  key: ShownValue;
  value: ShownValue;
  headers?: Record<string, string> | null;
  /** The size of the whole message, decompressed (key, value, headers); absent when 0 and on a `bare` reading. */
  size?: number;
  /** No key, or no value (a tombstone): not an empty one. */
  key_null?: boolean;
  value_null?: boolean;
  /** The identifier of the schema that the header of the value names; absent when the value has none or the masking changed it. */
  schema_id?: number;
  /** Where a value that begins like JSON stops being JSON; `char` is absent when the masking changed the value and when it ends too soon. */
  invalid_json?: { line: number; column: number; char?: string };
  /** How the batch of the message was written; absent when the source does not tell it and on a `bare` reading. */
  meta?: MessageMeta;
  /** Absent for a caller who is exempted from the masking, and when no rule hit the message. */
  masked?: MaskedField[];
  /** For the table view: the fields of the decoded value by dotted path; absent when the value is no object or is cut (`value.truncated`). A field the message lacks is not there. */
  cells?: Record<string, TableCell>;
  /** The RAW view: left out of every message while a masking rule aims at the topic for a caller who is not exempted (see `raw_masked` of the page). */
  raw?: RawView;
  /** The index, in `structure.shapes` of the page, of the shape of the value as the caller reads it; absent when the value has no form (not JSON, null, hidden whole). */
  shape?: number;
  /** The sides that the masking hid whole for this caller: `key`, `value`, `headers.<name>`; not compared. */
  shape_masked?: string[];
}

export type ShapeGenre = 'text' | 'number' | 'boolean' | 'null' | 'object' | 'list' | 'masked';

/** A field of a shape: the segments of its path (`[]` stands for the elements of a list, never a dotted path) and its genre. */
export interface ShapeField {
  path: string[];
  genre: ShapeGenre;
}

export interface ShapeChange {
  partition: number;
  offset: number;
  from: number;
  to: number;
  added?: number[];
  removed?: number[];
  retyped?: { path?: string[]; from?: string[]; to?: string[] }[];
}

/** The forms of the messages of a reading, worked out by the server during the reading (no value, no text of one). Absent on a bare reading and on the export. */
export interface Structure {
  fields: ShapeField[];
  /** Each shape is the list of the indexes of its `fields`. */
  shapes: number[][];
  /** The shapes that were cut (200 fields or 32 levels): never equal to another. */
  cut_shapes?: number[];
  changes: ShapeChange[];
  changes_more?: number;
  odd: {
    messages: number;
    median: number;
    big?: { partition: number; offset: number; size: number }[];
    big_count?: number;
    invalid_json?: { partition: number; offset: number }[];
    invalid_json_count?: number;
    key_null?: number;
    value_null?: number;
  };
  too_many?: boolean;
}

/** The summary of the structure of the last reading of the caller, from the memory: `examined: false` says that none was kept. */
export interface MessageAnalysis {
  examined: boolean;
  at?: string;
  messages?: number;
  shapes?: number;
  structure?: Structure;
  /** The numbers of the last count of the keys of the caller; never a key. */
  keys?: { at: string; window: KeysWindow; messages: number; without_key: number; distinct?: number };
}

export type KeysWindow = '1m' | '10m' | '1h' | '24h';

/** The sample of the keys of a window of time, the same window on every partition. */
export interface MessageKeys {
  window: KeysWindow;
  /** The window read, by the clock of the server (Unix ms). */
  from_ms: number;
  to_ms: number;
  /** The one partition counted, when one was asked. */
  partition?: number;
  /** A rule hides the key from the caller: only the messages with and without a key are counted. */
  key_hidden: boolean;
  key_hashed?: boolean;
  stopped?: boolean;
  messages: number;
  without_key: number;
  distinct?: number;
  keys: {
    key: string;
    size?: number;
    messages: number;
    share: number;
    partitions: { partition: number; count?: number; share?: number }[];
    only_on?: number;
  }[];
  rest_share?: number;
  rest_keys?: number;
  partitions: {
    partition: number;
    offsets?: number;
    read?: number;
    with_key?: number;
    without_key?: number;
    state?: 'counted' | 'cut' | 'unread' | 'failed';
  }[];
}

/** A saved reading: the address of a reading, never a message. `filters_withheld`: a rule hides a side that its filters look at, so they are held back whole. */
export interface SavedReading {
  id: number;
  name: string;
  author: string;
  shared: boolean;
  mine: boolean;
  spec: Record<string, unknown>;
  filters_withheld?: boolean;
  created: number;
  updated: number;
}

export interface SavedReadingBody {
  name: string;
  shared?: boolean;
  /** Absent on a `PUT`: the address is kept. */
  spec?: Record<string, unknown>;
}

/** How the batch that holds a message was written. The sequence of the producer is not here: the client does not give it. */
export interface MessageMeta {
  producer_id?: number;
  producer_epoch?: number;
  leader_epoch?: number;
  compression: 'none' | 'gzip' | 'snappy' | 'lz4' | 'zstd';
  timestamp_type?: 'create_time' | 'log_append_time';
}

/** What a reading counts on every message it judged, kept or not. */
export interface ReadStats {
  sizes: {
    count: number;
    total: number;
    max: number;
    mean: number;
    /** Told to the bin of a sketch (about 6 %): write them with a ≈. */
    median: number;
    p99: number;
    /** The messages of each slice: below the first edge, between two edges, from the last edge. */
    buckets: number[];
    edges: number[];
  };
  /** Absent when a rule of the masking aims at the value (`schemas_masked`). */
  schemas?: { ids: { id: number; count: number }[]; none: number; other?: number };
  schemas_masked?: boolean;
}

/** A field of a decoded value as a cell: `array` is a summary (`count`), `object` an empty object; `text` is cut at 512 bytes. */
export interface TableCell {
  kind: 'string' | 'number' | 'bool' | 'null' | 'array' | 'object';
  text?: string;
  count?: number;
  truncated?: boolean;
}

/** A column of the table view: a dotted path, and how many of the messages of the answer have it. */
export interface TableColumn {
  path: string;
  count: number;
}

/** The bytes of a key, a value or a header as Kafka gave them, in base64, cut at 64 KiB. */
export interface RawBytes {
  base64: string;
  size: number;
  truncated?: boolean;
}

/** The RAW view of a message. `value` is absent on a tombstone, `key` on a message with no key. */
export interface RawView {
  key?: RawBytes;
  value?: RawBytes;
  headers?: Record<string, RawBytes>;
}

/** Where the groups stand on the partitions of the messages of a page, read after them. */
export interface ReadBy {
  at: number;
  /** 100 at most, the most behind first. */
  groups: string[];
  /** `commits[i]` is the committed offset of `groups[i]`; null: not known. */
  positions: { partition: number; commits: (number | null)[] }[];
  groups_total: number;
  /** Some groups did not answer: one that reads the topic may be missing. */
  incomplete: boolean;
}

export interface MessagePage {
  items: Message[] | null;
  from: number;
  next: number;
  scanned: number;
  stopped: 'limit' | 'bytes' | 'end' | 'scan' | 'time' | 'idle' | 'disconnected' | 'connecting' | 'until' | 'stopped';
  /** The size, decompressed, of the messages judged (key, value, headers), kept or not: what the reading went through. */
  scanned_bytes?: number;
  /** With `last`: what the reading of the last N offsets went over. */
  last?: LastInfo;
  /** With `readers=1`. Absent: who read is not known, which is not the same as nobody (`groups_total` 0). */
  read_by?: ReadBy;
  /** With `connecting`: the node whose connection was not made yet when the reading handed back. */
  broker?: number;
  /** With a filter on a field or `decoded`: how many of the messages scanned have a value that is not JSON (and so fit no such filter). */
  not_json?: number;
  /** For the table view: the fields of the decoded values, the most frequent first (200 at most, `columns_cut` when there were more). */
  columns?: TableColumn[];
  columns_cut?: boolean;
  /** True when no message carries `raw` because a masking rule aims at the topic for this caller: grey the RAW view. */
  raw_masked?: boolean;
  /** The reading of every partition (the request has no `partition`): how many were read, which could not be (and why), and where to go on. */
  partitions_read?: number;
  partitions_failed?: PartitionFailure[] | null;
  /** The partitions that neither gave a message to judge nor had an empty window, and did not fail. */
  incomplete?: number[];
  /** Opaque: sent back as `cursor` to read what follows. Absent when nothing follows. */
  cursor?: string;
  /** When the server read the page (ms): the ages are counted from it. Absent on a `bare` reading. */
  read_at?: number;
  /** The dates (ms) of the oldest and of the newest message judged, kept or not. */
  scanned_first?: number;
  scanned_last?: number;
  stats?: ReadStats;
  /** The forms of the messages of the page; absent on a bare reading. */
  structure?: Structure;
}

/** What a reading of the last N offsets went over: the offsets of its window against the messages the page holds. */
export interface LastInfo {
  asked: number;
  /** The offsets that the window held: fewer than `asked` when the logs hold fewer; not all are messages (compaction, markers of transactions). */
  offsets: number;
  partitions: number;
  /** Every partition: the partitions that the budget of time left unread. */
  unread?: number;
  /** More partitions hold something than N: each gave its last offset, the N most recent messages are kept. */
  one_per_partition?: boolean;
}

/** A partition that a reading of every partition could not read; the others were. */
export interface PartitionFailure {
  partition: number;
  error: string;
}

/** One block of the filter `where`: what it looks at, the name of the field (a path with dots) or of the header it aims at, the operator and its value. */
export interface WhereBlock {
  on: 'key' | 'value' | 'field' | 'header' | 'message';
  name?: string;
  op: 'eq' | 'ne' | 'contains' | 'null' | 'fields_contain' | 'gt' | 'absent' | 'present' | 'size_ge' | 'schema_id' | 'undecodable' | 'tombstone';
  value?: string;
}

/** The parameter `where`: every block of `and` holds and, when `or` is not empty, one of its blocks. At most 8 and 4 blocks. */
export interface Where {
  and?: WhereBlock[];
  or?: WhereBlock[];
}

/** The ways to ask for a reading, as the estimate names them. */
export type ReadMode = 'last' | 'date' | 'around' | 'from_offset' | 'tail';

/** GET …/messages/estimate: what a reading would cost, told from the collection alone. */
export interface ReadEstimate {
  mode: ReadMode;
  partitions: number;
  /** The brokers that lead those partitions, from the last collection (0 when it knows none). */
  brokers: number;
  held: number;
  /** The offsets the reading goes through; absent when it cannot be told. */
  messages?: number;
  kept?: number;
  /** The size on disk of what it goes through; absent when not known (a compacted topic). */
  bytes?: number;
  mean_size?: number;
  rate?: number;
  /** The bound of the reading (5 s; 10 minutes for a tail), not a measure. */
  duration_ms: number;
  filtered: boolean;
  stops_on?: ('scan' | 'bytes')[];
  /** A code when the request cannot be served as asked: `too_many_partitions`, `partition_needed`. */
  refusal?: string;
  /** The partition of the only exact key asked for (one block `key` `eq`, a key read as text), with the default partitioner of the Java clients (murmur2). */
  key_partition?: number;
  /** The partition of the same key for librdkafka (CRC32 of the key; to be verified), present only when it is not `key_partition`. */
  key_partition_crc32?: number;
  notes?: ('approx_rate' | 'mean_from_disk' | 'holes' | 'one_per_partition' | 'no_broker_filter' | 'rate_unknown' | 'mean_unknown')[];
}

/** GET …/messages/progress: how far a reading of the caller is. Counts and sizes only. */
export interface ReadProgress {
  id: string;
  elapsed_ms: number;
  scanned: number;
  kept: number;
  bytes: number;
  partitions: { partition: number; scanned: number; kept: number; bytes: number; todo?: number; done: boolean }[];
}

/** The filters that a reading, an export, an estimate and a tail take; `where` is the JSON of a `Where`. */
export interface MessageFilters {
  key?: string;
  value?: string;
  header?: string;
  field?: string;
  decoded?: string;
  where?: string;
  /** The format that the key is read in (`auto` is none) and the decoding forced on the value; not filters, but another reading. */
  key_as?: KeyFormat;
  value_as?: ValueFormat;
  schema_context?: string;
}

export type KeyFormat = 'auto' | 'text' | 'long' | 'uuid' | 'hex';
export type ValueFormat = 'json' | 'text' | 'base64' | 'hex' | 'kafka';

/** What the export of a reading answers: a `MessagePage` that can also have stopped at the cap (10,000 messages or 50 MiB). */
export type MessageExportPage = Omit<MessagePage, 'stopped'> & { stopped: MessagePage['stopped'] | 'cap' };

/** What the headers of the batches of one partition tell: numbers only, never a message. */
export interface BatchPart {
  partition: number;
  from: number;
  end: number;
  batches: number;
  records: number;
  bytes: number;
  control?: number;
  codecs: { None: number; Gzip: number; Snappy: number; Lz4: number; Zstd: number; Other: number };
  cut?: boolean;
  unreadable?: boolean;
  denied?: boolean;
  failed?: boolean;
}

/** The last reading of the batches of a topic, kept in memory by the server: `examined` is false when none was made since the start. */
export interface TopicBatches {
  topic: string;
  examined: boolean;
  /** When it was read (ms). */
  at: number;
  /** The partitions of the topic; `partitions` are the (8 at most) that were read. */
  of: number;
  compacted?: boolean;
  /** Median of the messages of a batch, over the partitions read (absent when no batch). */
  median?: number;
  /** Batches holding 1 message, 2 to 9, 10 to 99, 100 and more. */
  spread: { one: number; few: number; many: number; huge: number };
  /** Who examined; given only to who may read the messages. */
  by?: string;
  /** What the uncompressed batches read would weigh compressed, in bytes; absent when none was uncompressed and whole. */
  gain?: { batches: number; sample: number; lz4: number; zstd: number };
  partitions: BatchPart[];
}

export const messagesApi = {
  /** The summary of the structure of the last reading of the caller, from the memory: asks nothing of the cluster. */
  messagesAnalysis: (c: string, name: string, s?: AbortSignal) => get<MessageAnalysis>(`/clusters/${enc(c)}/topics/${enc(name)}/messages/analysis`, {}, s),
  /** The gesture: counts the keys of a window of time on every partition (one entry in the audit trail, one analysis at a time on a cluster). */
  messagesKeys: (c: string, name: string, window: KeysWindow, id?: string, partition?: number) => send<MessageKeys>('POST', `/clusters/${enc(c)}/topics/${enc(name)}/messages/keys`, undefined, { window, id, partition }),
  savedReadings: (c: string, name: string, s?: AbortSignal) => get<{ items: SavedReading[] }>(`/clusters/${enc(c)}/topics/${enc(name)}/messages/readings`, {}, s),
  saveReading: (c: string, name: string, b: SavedReadingBody) => send<SavedReading>('POST', `/clusters/${enc(c)}/topics/${enc(name)}/messages/readings`, b),
  changeReading: (c: string, name: string, id: number, b: SavedReadingBody) => send<SavedReading>('PUT', `/clusters/${enc(c)}/topics/${enc(name)}/messages/readings/${id}`, b),
  deleteReading: (c: string, name: string, id: number) => send<void>('DELETE', `/clusters/${enc(c)}/topics/${enc(name)}/messages/readings/${id}`),
  /** The last result kept: asks nothing of the cluster. */
  topicBatches: (c: string, name: string, s?: AbortSignal) => get<TopicBatches>(`/clusters/${enc(c)}/topics/${enc(name)}/batches`, {}, s),
  /** The gesture: reads the end of the partitions to count the batches (one entry in the audit trail). */
  examineBatches: (c: string, name: string) => send<TopicBatches>('POST', `/clusters/${enc(c)}/topics/${enc(name)}/batches`),
  topicMasking: (c: string, name: string, s?: AbortSignal) => get<TopicMasking>(`/clusters/${enc(c)}/topics/${enc(name)}/masking`, {}, s),
  topicLog: (c: string, name: string, at?: number, s?: AbortSignal) => get<TopicLog>(`/clusters/${enc(c)}/topics/${enc(name)}/log`, { at }, s),
  /** The log of these partitions alone (100 at most), with every group, who reads them and how long the wait is. */
  topicLogOf: (c: string, name: string, partitions: number[], at?: number, s?: AbortSignal) => get<TopicLog>(`/clusters/${enc(c)}/topics/${enc(name)}/log`, { at, partition: partitions.join(',') }, s),
  /** A page of one partition, or (no `partition`, `from` and the date of the end) of every partition merged by date (a `partition` such as `5,8-15`: of these), which goes on with `cursor`. Every reading goes to the audit trail. */
  messages: (c: string, name: string, q: { partition?: number | string; cursor?: string; offset?: number; from?: number; until?: number; until_offset?: number; around?: number; before?: number; after?: number; last?: number; id?: string; key?: string; value?: string; header?: string; field?: string; decoded?: string; where?: string; key_as?: KeyFormat; value_as?: ValueFormat; schema_context?: string; bare?: boolean; readers?: 1; limit: number }, s?: AbortSignal) =>
    get<MessagePage>(`/clusters/${enc(c)}/topics/${enc(name)}/messages`, { ...q }, s),
  /** A reading read to its end by the server, in one request (10,000 messages, 50 MiB or 2 minutes at most): one entry `messages.export` in the audit trail. */
  messagesExport: (c: string, name: string, q: { partition: number; offset?: number; from?: number; until?: number; until_offset?: number; around?: number; before?: number; after?: number; last?: number; key?: string; value?: string; header?: string; field?: string; decoded?: string; where?: string; key_as?: KeyFormat; value_as?: ValueFormat; schema_context?: string }, s?: AbortSignal) =>
    get<MessageExportPage>(`/clusters/${enc(c)}/topics/${enc(name)}/messages/export`, { ...q }, s),
  /** What a reading would cost, from the collection alone: no call to the cluster. */
  messagesEstimate: (c: string, name: string, q: { mode: ReadMode; /** A number, `all`, or a subset such as `5,8-15`. */ partition?: number | string; last?: number; from?: number; until?: number; around?: number; before?: number; after?: number; offset?: number; limit?: number } & MessageFilters, s?: AbortSignal) =>
    get<ReadEstimate>(`/clusters/${enc(c)}/topics/${enc(name)}/messages/estimate`, { ...q }, s),
  /** How far a reading that the caller named (`id` of `messages`) is, by partition; 404 once it is over. */
  messagesProgress: (c: string, name: string, id: string, s?: AbortSignal) =>
    get<ReadProgress>(`/clusters/${enc(c)}/topics/${enc(name)}/messages/progress`, { id }, s),
  /** Stops a reading of the caller: the request that runs it gives back what it found (`stopped: stopped`). */
  messagesStop: (c: string, name: string, id: string) =>
    send<void>('DELETE', `/clusters/${enc(c)}/topics/${enc(name)}/messages/running/${enc(id)}`),
  /** Tells the server that the screen exports these messages (one entry `messages.export` of the audit trail, `selection: true`): the places, never the content. 204; the file is made after. */
  exportSelection: (c: string, name: string, format: 'csv' | 'json', messages: { partition: number; offset: number }[]) =>
    send<void>('POST', `/clusters/${enc(c)}/topics/${enc(name)}/messages/export/selection`, { format, messages }),
  /** The address that saves the whole bytes of a key, of a value or of a header (`name`) of the message at an offset, as Kafka gave them. */
  rawUrl: (c: string, name: string, partition: number, offset: number, part: 'key' | 'value' | 'header', header = '') => {
    const q = new URLSearchParams({ partition: String(partition), offset: String(offset), part });
    if (part === 'header') q.set('name', header);
    return `/api/v1/clusters/${enc(c)}/topics/${enc(name)}/messages/raw?${q.toString()}`;
  },
  /** The address of a live tail, for an EventSource: of one partition when `partition` is given. Every tail goes to the audit trail. */
  tailUrl: (c: string, name: string, key: string, value: string, header = '', field = '', partition?: number, where = '', decoded = '', keyAs = '', valueAs = '', schemaContext = '') => {
    const q = new URLSearchParams();
    if (partition !== undefined) q.set('partition', String(partition));
    if (key) q.set('key', key);
    if (value) q.set('value', value);
    if (header) q.set('header', header);
    if (field) q.set('field', field);
    if (decoded) q.set('decoded', decoded);
    if (where) q.set('where', where);
    if (keyAs && keyAs !== 'auto') q.set('key_as', keyAs);
    if (valueAs) q.set('value_as', valueAs);
    if (schemaContext) q.set('schema_context', schemaContext);
    const s = q.toString();
    return `/api/v1/clusters/${enc(c)}/topics/${enc(name)}/tail${s ? `?${s}` : ''}`;
  },
};
