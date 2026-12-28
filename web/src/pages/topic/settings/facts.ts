// What the Configuration tab of a topic knows, from the topic, its settings and its readers. Pure: no Svelte, no DOM, no clock.
// What is not measured is null, never 0; whether a setting bites is what the server says (`effect`), judged nowhere else.
import type { ConfigAnswer, ConfigEntry, EffectivePartition, TopicDetail, TopicReader } from '../../../lib/api/topics';

/** From this many partitions on, a drawing says each one in a silhouette. */
export const MANY = 30;
const OWN = 'DYNAMIC_TOPIC_CONFIG';
/** The order among settings of the same rank; the others follow by name. */
const KNOWN = ['retention.ms', 'retention.bytes', 'min.insync.replicas', 'cleanup.policy', 'segment.bytes'];
/** Never at fault: the server judges none of them, and each one has its sentence. */
export const HARMLESS: readonly string[] = ['cleanup.policy', 'segment.bytes', 'segment.ms', 'max.message.bytes', 'compression.type', 'message.timestamp.type'];

/** `unknown`: inherited, and Kafka or the collection does not say from where. */
export type Origin = 'topic' | 'brokers' | 'kafka' | 'unknown';

export interface Setting extends ConfigEntry {
  /** Set on this topic. */
  mine: boolean;
  /** Its value is Kafka's default. */
  same: boolean;
  origin: Origin;
  /** Null when not judged. */
  ok: boolean | null;
  level: 'warn' | 'bad' | null;
}

export interface Reader {
  group: string;
  behind_ms: number;
}

/** What keeps a measure of the retention from saying which limit erases; absent when nothing does. */
export type Pending = 'unread' | 'empty' | 'no_rate' | 'not_yet' | 'size_soon';

export interface SettingsFacts {
  state?: Pending;
  /** When a size limit not yet reached will be, and how long it will keep then; with `size_soon` only. */
  soon?: { inMs: number; keptMs: number | null };
  partitions: EffectivePartition[];
  /** Null when not known. */
  replication: number | null;
  minIsr: number | null;
  compact: boolean;
  erase: boolean;
  /** The time set, ms; -1 is none, null not known. */
  setMs: number | null;
  /** The size set for a partition, bytes; -1 is none, null not known. */
  limit: number | null;
  /** The partitions that the size erases before the time set. */
  early: number;
  /** The shortest and the longest time really kept, ms. */
  low: number | null;
  high: number | null;
  /** One copy of every partition, bytes. */
  bytes: number | null;
  /** The size of some partitions was not read: `bytes` is only a floor. */
  bytesFloor: boolean;
  /** Something of what is really kept was measured. */
  measured: boolean;
  /** The partitions of which it was not. */
  unknown: number;
  /** More copies are required than there are: the writes with acks=all are refused. */
  refusing: boolean;
  /** More copies are required than there are, on brokers that bound the minimum to the copies (Kafka 3.7 and later): nothing is refused, the setting cannot be held as it is. */
  unreachable: boolean;
  /** The reader that waits the longest on the topic. */
  reader: Reader | null;
  /** The reader that the retention has caught up with or is about to. */
  eaten: Reader | null;
  /** The retention already deleted messages that a group had not read: the proof, never the mere risk. */
  erased: boolean;
  /** How long before it does, ms; null when not known. */
  erasedInMs: number | null;
  /** The retention.bytes that would keep the time set; null when none is proposed. */
  proposal: number | null;
  /** Nobody reads the topic; false when the readers could not be listed. */
  readerless: boolean;
  /** The worst first, then what differs from the default. */
  settings: Setting[];
  mine: Setting[];
  rest: Setting[];
  /** Kafka refuses the reading of the settings. */
  denied: boolean;
  /** Refused, and the collection kept nothing to show instead. */
  refused: boolean;
  /** When the settings shown were collected (ms), their reading being refused. */
  collected: number | null;
  /** When the settings were collected (ms), if the cluster does not answer. */
  stale: number | null;
  many: boolean;
  /** Tiered storage: what is said of the retention is then not proved. */
  remote: boolean;
  /** Partitions about to reach their size limit while the topic as a whole says something else. */
  soonAlso?: { p: number; inMs: number; n: number };
  /** The median age of the oldest message kept, ms: a check of the durations; null when no partition closes it. */
  oldestMs: number | null;
}

/** The age of the oldest message that a partition keeps, ms, between the two bounds that the marks give. */
export const oldestOf = (p: EffectivePartition): number | null => (p.age_min_ms === undefined || p.age_max_ms === undefined ? null : (p.age_min_ms + p.age_max_ms) / 2);

/** What a partition really keeps, ms: not the time it will keep once something is deleted. */
export const keptOf = (p: EffectivePartition): number | null => (p.verdict === 'not_yet' || p.verdict === 'size_soon' ? null : (p.kept_ms ?? null));

const number = (v: string | number | null | undefined) => (v === undefined || v === null || v === '' || Number.isNaN(Number(v)) ? null : Number(v));

function sameAsDefault(c: ConfigEntry): boolean {
  const d = c.default;
  if (!d) return false;
  // The default may be written in the unit of the broker's setting (hours): the readable form is the common one.
  const form = (r: ConfigEntry['readable']) => (r ? `${r.kind}:${r.value ?? ''}:${r.code ?? ''}:${r.items?.join(',') ?? ''}` : null);
  const [a, b] = [form(c.readable), form(d.readable)];
  return a !== null && b !== null ? a === b : c.value === d.value;
}

/** Compaction is all that removes messages: neither a time nor a size erases them. */
export const onlyCompacts = ({ compact, erase, setMs, limit }: SettingsFacts) => compact && (!erase || (setMs !== null && setMs < 0 && limit !== null && limit < 0));

// Kafka gives no chain for retention.ms: without one, its « default » may be the brokers' hours.
const unsaid = (c: ConfigEntry) => !c.source || (c.key === 'retention.ms' && c.source === 'DEFAULT_CONFIG' && !c.synonyms?.length);

function settingOf(c: ConfigEntry, refusing: boolean, unreachable: boolean): Setting {
  const mine = c.source === OWN;
  const broker = !mine && (c.source.includes('BROKER') || !!c.synonyms?.[0]?.source.includes('BROKER'));
  const ok = c.effect ? c.effect.ok : HARMLESS.includes(c.key) ? true : null;
  const origin: Origin = mine ? 'topic' : broker ? 'brokers' : unsaid(c) ? 'unknown' : 'kafka';
  const set = { ...c, mine, same: sameAsDefault(c), origin, ok, level: ok === false ? (c.effect!.level ?? 'warn') : null };
  if (c.key !== 'min.insync.replicas') return set;
  return refusing ? { ...set, ok: false, level: 'bad' } : unreachable ? { ...set, ok: false, level: 'warn' } : set;
}

const rank = (s: Setting) => (s.ok === false ? 0 : s.mine && !s.same ? 1 : s.key === 'min.insync.replicas' ? 2 : s.mine ? 3 : 4);
const known = (key: string) => (KNOWN.indexOf(key) + 99) % 99;

function ageOf(r: TopicReader): number | null {
  const b = r.behind;
  return b ? (b.age ?? b.hi ?? b.lo) : r.delay === undefined ? null : r.delay * 1000;
}

export function settingsFacts({ topic, config, readers, past = false }: {
  topic: TopicDetail;
  /** Null while the settings are not read. */
  config: ConfigAnswer | null;
  /** Null when they could not be listed. */
  readers: TopicReader[] | null;
  /** A past date knows only what is set on the topic. */
  past?: boolean;
}): SettingsFacts {
  const entries: ConfigEntry[] = past
    ? Object.entries(topic.config ?? {}).map(([key, value]) => ({ key, value, source: OWN }))
    : (config?.items ?? []);
  const of = (key: string) => entries.find((c) => c.key === key)?.value ?? topic.config?.[key];
  const r = past ? undefined : topic.retention;
  const partitions = r?.partitions ?? [];
  const policy = of('cleanup.policy') ?? topic.summary.policy ?? '';
  const compact = policy.includes('compact');
  const kept = partitions.flatMap((p) => (keptOf(p) ? [p.kept_ms!] : []));
  const sizes = partitions.flatMap((p) => (p.verdict === 'unknown' && p.reason === 'no_size' ? [] : [p.size]));

  const late = (readers ?? [])
    .flatMap((x) => {
      const behind_ms = ageOf(x);
      return behind_ms === null ? [] : [{ group: x.group, behind_ms, risk: !!x.retention_risk }];
    })
    .sort((a, b) => b.behind_ms - a.behind_ms);
  const reader = (x: (typeof late)[number] | undefined): Reader | null => (x ? { group: x.group, behind_ms: x.behind_ms } : null);

  const replication = topic.summary.replication || null;
  const minIsr = number(of('min.insync.replicas')) ?? (topic.summary.min_isr || null);
  const above = minIsr !== null && replication !== null && minIsr > replication;
  // From Kafka 3.7 the brokers bound the minimum to the copies: nothing is refused, the setting only cannot be held as it is.
  const unreachable = above && topic.summary.min_unreachable === true;
  const refusing = above && !unreachable;
  const settings = entries.map((c) => settingOf(c, refusing, unreachable)).sort((a, b) => rank(a) - rank(b) || known(a.key) - known(b.key) || a.key.localeCompare(b.key));

  const every = (test: (p: EffectivePartition) => boolean) => partitions.length > 0 && partitions.every(test);
  // Read without the settings, a partition says nothing of the limits: the server then writes -1, which is not « no limit ».
  const unread = every((p) => p.reason === 'no_config');
  const filling = partitions.filter((p) => p.verdict === 'size_soon' && p.reached_in_ms !== undefined).sort((a, b) => a.reached_in_ms! - b.reached_in_ms!);
  const soonest = filling[0];
  const ages = partitions.flatMap((p) => oldestOf(p) ?? []).sort((a, b) => a - b);
  const state: Pending | undefined = unread ? 'unread'
    : every((p) => p.size === 0 && p.verdict !== 'unknown') ? 'empty'
    : every((p) => p.reason === 'no_rate') ? 'no_rate'
    : r?.verdict === 'size_soon' && soonest ? 'size_soon'
    : r?.verdict === 'not_yet' ? 'not_yet'
    : undefined;

  return {
    state,
    ...(state === 'size_soon' ? { soon: { inMs: soonest.reached_in_ms!, keptMs: soonest.kept_ms ?? null } } : {}),
    partitions,
    replication,
    minIsr,
    refusing,
    unreachable,
    compact,
    erase: !compact || policy.includes('delete'),
    setMs: unread ? null : r?.set_ms ?? topic.summary.retention_set_ms ?? number(of('retention.ms')),
    limit: unread ? null : r?.set_bytes ?? number(of('retention.bytes')),
    early: r?.early ?? 0,
    low: kept.length ? Math.min(...kept) : null,
    high: kept.length ? Math.max(...kept) : null,
    bytes: sizes.length ? sizes.reduce((a, v) => a + v, 0) : null,
    bytesFloor: sizes.length < partitions.length,
    measured: partitions.some((p) => p.verdict !== 'unknown'),
    unknown: partitions.filter((p) => p.verdict === 'unknown').length,
    reader: reader(late[0]),
    eaten: past ? null : reader(late.find((x) => x.risk)),
    erased: !past && !!topic.summary.erased,
    erasedInMs: past ? null : (topic.summary.erased_in_ms ?? null),
    proposal: r?.proposal?.retention_bytes ?? null,
    readerless: !past && readers !== null && !readers.length,
    settings,
    mine: settings.filter((s) => s.mine),
    rest: settings.filter((s) => !s.mine),
    denied: config?.reason === 'denied',
    refused: config?.reason === 'denied' && !entries.length,
    // Refused, the cluster does answer: what was collected is dated, not stale.
    stale: config?.reason === 'denied' ? null : (config?.stale_at ?? null),
    collected: config?.reason === 'denied' && entries.length ? (config.stale_at ?? null) : null,
    many: partitions.length > MANY,
    remote: !!r?.remote_storage,
    ...(state !== 'size_soon' && soonest ? { soonAlso: { p: soonest.partition, inMs: soonest.reached_in_ms!, n: filling.length } } : {}),
    oldestMs: ages.length ? ages[ages.length >> 1] : null,
  };
}
