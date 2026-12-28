// What the journal of a cluster calls its events, and where each one leads.
import type { StoredEvent } from './api';
import { dateTime, duration, num, rate } from './format';
import { de, t, tn, type Key } from './i18n';
import { brokerPath, groupPath, topicPath } from './objectPath';

export const eventKinds: Record<string, string[]> = {
  brokers: ['broker_joined', 'broker_left', 'broker_restarted', 'broker_release_changed', 'broker_log_dirs_changed', 'broker_config_changed', 'quorum_leader_changed', 'quorum_voters_changed', 'log_dir_offline', 'log_dir_online'],
  topics: ['topic_created', 'topic_deleted', 'topic_config_changed', 'partitions_added'],
  partitions: ['leader_changed', 'isr_shrunk', 'isr_expanded', 'partition_offline', 'partition_online', 'replicas_changed', 'reassignment_started', 'reassignment_finished'],
  groups: ['group_created', 'group_deleted', 'group_state_changed', 'group_members_changed', 'group_rebalanced', 'group_clients_changed', 'offsets_rewound', 'offsets_removed', 'offset_beyond_end'],
  collection: ['capture_failed', 'capture_partial', 'metadata_log_gap', 'collection_gap'],
  connect: ['connector.failed', 'connector.recovered', 'connector.created', 'connector.deleted', 'connector.config_changed', 'connector.state_changed', 'connect.gap'],
  schema: ['schema.registered', 'schema.deleted', 'schema.level_changed', 'schema.mode_changed'],
  acl: ['acl_added', 'acl_removed'],
};

export const eventLabel = (type: string) => t(`event.${type}` as Key);

/** The object of an event: a path, and what the address adds to it. */
export function eventLink(base: string, type: string, subject: string, details?: Record<string, unknown>): { path: string; extra?: Record<string, string> } {
  if (eventKinds.acl.includes(type)) {
    // The topic or the group that the ACL protects, else the screen of the security, on the principal when the event is about it.
    if (details?.resource_type === 'topic') return { path: topicPath(base, subject) };
    if (details?.resource_type === 'group') return { path: groupPath(base, subject) };
    return { path: `${base}/security`, extra: details?.principal === subject ? { tab: 'principal', principal: subject } : undefined };
  }
  if (eventKinds.brokers.includes(type)) return { path: type.startsWith('broker') || type.startsWith('log_dir') ? brokerPath(base, subject) : base };
  if (eventKinds.topics.includes(type)) return { path: topicPath(base, subject) };
  if (eventKinds.groups.includes(type)) return { path: groupPath(base, subject) };
  if (eventKinds.collection.includes(type)) return { path: base };
  if (eventKinds.schema.includes(type)) {
    // A level or a mode of the registry as a whole has the subject `*`: its screen, with no subject open.
    return subject === '*' ? { path: `${base}/schemas` } : { path: `${base}/schemas`, extra: { subject, view: 'history' } };
  }
  if (eventKinds.connect.includes(type)) {
    const cut = subject.indexOf('/');
    // A stretch where a Connect cluster did not answer has the cluster for subject, and no connector.
    if (cut < 0) return { path: `${base}/connect`, extra: { connect: subject } };
    return { path: `${base}/connect`, extra: { connect: subject.slice(0, cut), connector: subject.slice(cut + 1) } };
  }
  const cut = subject.lastIndexOf('/');
  return { path: topicPath(base, subject.slice(0, cut)), extra: { tab: 'activity', view: 'history', partition: subject.slice(cut + 1) } };
}

/** Dated by the log of the metadata of the controllers, not by a capture: one date, to the millisecond. */
export const isExact = (g: { ts_lo: number; ts_hi: number }) => g.ts_lo !== 0 && g.ts_lo === g.ts_hi;

/** The time of an exact event, to the millisecond. */
export const exactTime = (ms: number) => `${dateTime(ms, true)}.${String(ms % 1000).padStart(3, '0')}`;

/** The kinds whose line, once exact, says what changed (read in the event) in the place of its target. */
export const exactReads = ['isr_shrunk', 'topic_config_changed', 'broker_config_changed'];

/** The kinds whose target is a bare number: the line says where its date comes from. */
export const exactRecorded = ['broker_joined', 'broker_left', 'broker_restarted'];

/** How long a flap of the ISR lasted: 480 ms, 4,1 s, 3 min. */
const flapLength = (ms: number) => (ms < 1000 ? `${ms} ms` : ms < 60_000 ? `${rate(ms / 1000)} s` : duration(ms));

/** The broker that went out of the ISR and came back, for the one kind of event that says so; undefined for the others. */
export function isrFlap(e: { type: string; details?: Record<string, unknown> }): { broker: string; length: string } | undefined {
  if (e.type !== 'isr_shrunk' || typeof e.details?.returned_after_ms !== 'number') return undefined;
  return { broker: list(e.details.removed), length: flapLength(e.details.returned_after_ms) };
}

/** A stretch of the gap of the log: 2 min 32, down to the second. */
export function gapSpan(ms: number): string {
  const s = Math.round(ms / 1000);
  if (s < 60 || s >= 3600) return duration(ms);
  return t('events.gapSpan', { m: Math.floor(s / 60), s: String(s % 60).padStart(2, '0') });
}

/** The date an object is best seen at: a deleted one, just before it went. */
export const eventDate = (e: { type: string; ts_lo: number; ts_hi: number }) => (e.type.endsWith('_deleted') && e.ts_lo ? e.ts_lo : e.ts_hi);

const list = (v: unknown) => ((v ?? []) as unknown[]).join(', ') || '—';

function changes(v: unknown): string {
  return ((v ?? []) as { key: string; from?: string; to?: string }[]).map((c) => `${c.key} : ${c.from ?? '—'} → ${c.to ?? '—'}`).join(' · ');
}

/** What changed, in the numbers of the event. */
export function eventText(e: StoredEvent): string {
  const d = e.details;
  switch (e.type) {
    case 'broker_joined':
    case 'broker_left':
      return `${d.host}:${d.port}${d.rack ? ` · ${d.rack}` : ''}`;
    case 'broker_restarted': {
      const how = d.how as string | undefined;
      const by = d.how_by as string | undefined;
      const parts = [typeof d.down_ms === 'number' && d.down_ms > 0 ? t('events.restarted.after', { d: duration(d.down_ms) }) : ''];
      if (how === 'clean' || how === 'abrupt' || how === 'unknown') parts.push(t(`events.restarted.how.${how}` as Key));
      if (by === 'shutdown' || by === 'fetch') parts.push(t(`events.restarted.by.${by}` as Key));
      return parts.filter(Boolean).join(' · ');
    }
    case 'broker_release_changed': {
      // The line (3.9) and, when the agent gives it, the patch (3.9.2) before and now.
      const [from, to] = [(d.patch_before ?? d.line_before) as string | undefined, (d.patch ?? d.line) as string | undefined];
      return from && to ? t('events.release.change', { from, to }) : '';
    }
    case 'broker_log_dirs_changed': {
      const parts = [t('events.logdirs.change', { before: d.before as number, now: d.now as number })];
      // The event keeps the identifiers of the directories; the line says how many.
      const added = Array.isArray(d.added) ? d.added.length : 0;
      const removed = Array.isArray(d.removed) ? d.removed.length : 0;
      if (added > 0) parts.push(t('events.logdirs.added', { n: added }));
      if (removed > 0) parts.push(t('events.logdirs.removed', { n: removed }));
      return parts.join(' · ');
    }
    case 'broker_config_changed':
    case 'topic_config_changed':
      return changes(d.changes);
    case 'leader_changed':
    case 'quorum_leader_changed':
    case 'partitions_added':
    case 'group_state_changed':
      return `${d.from} → ${d.to}`;
    case 'log_dir_offline':
    case 'log_dir_online':
      return String(d.dir ?? '');
    case 'replicas_changed':
    case 'quorum_voters_changed':
      return `${list(d.from)} → ${list(d.to)}`;
    case 'isr_shrunk':
      return `− ${list(d.removed)} · ISR ${list(d.isr)}`;
    case 'isr_expanded':
      return `+ ${list(d.added)} · ISR ${list(d.isr)}`;
    case 'partition_offline':
      return `ISR ${list(d.isr)}`;
    case 'partition_online':
      return `${d.to}`;
    case 'reassignment_started':
      return `+ ${list(d.adding)} · − ${list(d.removing)}`;
    case 'reassignment_finished':
      return list(d.replicas);
    case 'topic_created':
    case 'topic_deleted':
      return t('events.partitions', { n: d.partitions as number });
    case 'group_members_changed':
      return `+ ${((d.joined ?? []) as unknown[]).length} · − ${((d.left ?? []) as unknown[]).length}`;
    case 'group_clients_changed':
      return `+ ${(d.new_total as number) ?? ((d.new ?? []) as unknown[]).length} · − ${(d.gone_total as number) ?? ((d.gone ?? []) as unknown[]).length}`;
    case 'group_rebalanced': {
      const parts = [t('events.generation', { n: d.generation as number })];
      parts.push(d.baseline ? t('events.rebalanceFirst') : `+ ${((d.joined ?? []) as unknown[]).length} · − ${((d.left ?? []) as unknown[]).length}`);
      if (d.duration_ms) parts.push(t('events.rebalanceTook', { d: duration(d.duration_ms as number) }));
      return parts.join(' · ');
    }
    case 'offsets_removed':
      return `${tn('unit.partitions', (d.partitions_total as number) ?? 0)} · ${t(`events.removed.${d.cause}` as Key)}`;
    // offsets_rewound and offset_beyond_end are told by eventSentence, which every list that holds them uses.
    case 'capture_failed':
      return String(d.error ?? '');
    case 'capture_partial':
      return String(d.first ?? '');
    case 'metadata_log_gap':
      return t('events.gapOffsets', { from: d.from_offset as number, to: d.to_offset as number });
    case 'collection_gap':
      return t('events.gapStopped', { d: duration(d.duration_ms as number) });
    case 'connector.failed':
      return String(d.trace ?? '');
    case 'connector.recovered':
      return String(d.state ?? '');
    case 'connector.config_changed':
      return ((d.changed as { key: string }[] | undefined) ?? []).map((c) => c.key).join(', ');
    case 'connector.created':
    case 'connector.deleted':
    case 'connector.state_changed':
      return '';
    case 'connect.gap':
      return t('events.gapStopped', { d: duration(d.duration_ms as number) });
    case 'schema.registered':
      return t('events.schemaVersion', { v: d.version as number });
    case 'schema.deleted':
      return t(d.permanent ? 'events.schemaDeletedFor' : 'events.schemaDeletedSoft', { v: d.version as number });
    case 'schema.level_changed':
    case 'schema.mode_changed':
      return `${schemaLevel(d.from)} → ${schemaLevel(d.to)}`;
    default:
      return '';
  }
}

/** A level or a mode in an event; an empty level is the subject that follows the global one again. */
const schemaLevel = (v: unknown) => (v ? String(v) : t('events.schemaFollows'));

/** The subject of an event of the registry: `*` is the level or the mode of the registry as a whole. */
export const eventSubject = (type: string, subject: string) => (eventKinds.schema.includes(type) && subject === '*' ? t('events.schemaGlobal') : subject);

/** More of an event than its line says: the members of a rebalance, by name. */
export function eventTitle(e: StoredEvent): string | undefined {
  if (e.type !== 'group_rebalanced' || e.details.baseline) return undefined;
  const d = e.details;
  return ['+', '−']
    .map((sign, i) => ((d[i ? 'left' : 'joined'] ?? []) as string[]).map((m) => `${sign} ${m}`).join('\n'))
    .filter(Boolean)
    .join('\n') || undefined;
}

// --- v16, piste A: the rewinds and the positions past the end, told in a sentence ---

/** The kinds whose line is a sentence read in the event, whatever its date (a capture's or the stream's). */
export const sentenceKinds = ['offsets_rewound', 'offsets_removed', 'offset_beyond_end', 'acl_added', 'acl_removed'];

/** A piece of a sentence: plain text, a topic (in mono), or the link to an entry of the audit trail. */
export type Seg = string | { topic: string } | { audit: number; label: string };

/** A sentence, and whether it stands out: an event that is not `info` (a reset made outside Koncierge, a position past the end). */
export interface Sentence {
  segs: Seg[];
  flag: boolean;
  /** What is said under the sentence, smaller: who made an ACL change (v17, piste D). */
  note?: Seg[];
}

/** A template of the catalogue, its {names} replaced by pieces. */
function expand(template: string, vars: Record<string, Seg[]>): Seg[] {
  return template.split(/\{(\w+)\}/).flatMap((chunk, i) => (i % 2 ? (vars[chunk] ?? []) : chunk ? [chunk] : []));
}

/** « 6 partitions de orders et 2 autres topics »: the first topic named, the others counted (at least, when the event lists only the first partitions). */
function whereOf(parts: { topic: string }[], total: number): Seg[] {
  const [first, ...others] = [...new Set(parts.map((p) => p.topic))];
  const out: Seg[] = [tn('unit.partitions', total)];
  if (first === undefined) return out;
  out.push(' ', de(first).slice(0, -first.length), { topic: first });
  if (others.length) out.push(' ', tn(parts.length < total ? 'events.s.othersAtLeast' : 'events.s.others', others.length));
  return out;
}

/**
 * « 24 partitions de commandes et 1 autre topic »: the topics of an erasure of positions, with the partitions counted (at least, when the count may be short).
 * The cause is always deduced, since Kafka writes the same null value in every case: the sentence says what is proved, and no more.
 */
function removedSentence(e: StoredEvent): Sentence {
  const d = e.details;
  const topics = (d.topics ?? []) as { topic: string; partitions: number }[];
  const total = (d.partitions_total as number) ?? 0;
  const first = topics[0];
  const what: Seg[] = [tn(d.at_least ? 'events.s.partsAtLeast' : 'unit.partitions', total)];
  if (first) what.push(' ', de(first.topic).slice(0, -first.topic.length), { topic: first.topic });
  const others = ((d.topics_total as number) ?? topics.length) - 1;
  if (first && others > 0) what.push(' ', tn('events.s.others', others));
  if (d.whole) what.push(', ', t('events.s.removedWhole'));
  const cause = String(d.cause ?? 'unknown');
  const audit = typeof d.audit_id === 'number' ? d.audit_id : 0;
  let audits: Seg[] = [];
  if (cause === 'koncierge' && audit) {
    const label = typeof d.actor === 'string' && d.actor ? t('events.s.audit', { who: d.actor }) : t('events.s.auditBare', { id: audit });
    audits = [{ audit, label }];
  }
  const key = cause === 'koncierge' && !audit ? 'events.s.removed.konciergeBare' : `events.s.removed.${cause}`;
  return { segs: expand(t(key as Key), { what, audit: audits }), flag: e.severity !== 'info' };
}

/** The sentence of an event of the kinds above; undefined for the others. */
export function eventSentence(e: StoredEvent): Sentence | undefined {
  if (eventKinds.acl.includes(e.type)) return aclSentence(e);
  const d = e.details;
  const parts = (d.partitions ?? []) as { topic: string; partition: number; commit?: number; end?: number }[];
  const total = (d.partitions_total ?? parts.length) as number;
  const flag = e.severity !== 'info';
  if (e.type === 'offsets_rewound') {
    const audit = typeof d.audit_id === 'number' ? d.audit_id : 0;
    const what = [...whereOf(parts, total), ', ', tn('events.s.toRead', (d.messages as number) ?? 0)];
    if (d.by !== 'koncierge') return { segs: expand(t('events.s.rewoundOutside'), { what }), flag };
    if (!audit) return { segs: expand(t('events.s.rewoundKonciergeBare'), { what }), flag };
    const label = typeof d.actor === 'string' && d.actor ? t('events.s.audit', { who: d.actor }) : t('events.s.auditBare', { id: audit });
    return { segs: expand(t('events.s.rewoundKoncierge'), { what, audit: [{ audit, label }] }), flag };
  }
  if (e.type === 'offsets_removed') return removedSentence(e);
  if (e.type === 'offset_beyond_end') {
    const beyond = [num((d.beyond as number) ?? 0)];
    if (total === 1 && parts.length === 1) {
      const p = parts[0];
      return {
        segs: expand(t('events.s.beyondOne'), { topic: [{ topic: p.topic }], p: [String(p.partition)], commit: [num(p.commit ?? 0)], end: [num(p.end ?? 0)], beyond }),
        flag,
      };
    }
    return { segs: expand(t('events.s.beyondMany'), { what: whereOf(parts, total), beyond }), flag };
  }
  return undefined;
}

// --- v17, piste D: the ACLs that appeared or went, told in a sentence ---

const aclResource: Record<string, string> = { topic: 'Topic', group: 'Group', cluster: 'Cluster', transactional_id: 'TransactionalId', delegation_token: 'DelegationToken', user: 'User' };

/** Who made the change: Koncierge (with the link to its entry of the audit trail), or someone else, which stands out. */
function aclOrigin(d: Record<string, unknown>): Seg[] | undefined {
  if (d.by === 'outside') return [t('events.s.aclOutside')];
  if (d.by !== 'koncierge') return undefined;
  const actor = typeof d.actor === 'string' ? d.actor : '';
  const audit = typeof d.audit_id === 'number' ? d.audit_id : 0;
  const who: Seg[] = actor ? expand(t('events.s.aclByWho'), { who: [actor] }) : [t('events.s.aclByKoncierge')];
  if (!audit) return who;
  return [...who, ' · ', { audit, label: actor ? t('events.s.audit', { who: actor }) : t('events.s.auditBare', { id: audit }) }];
}

/** « ACL ajoutée : User:appli-a Allow Read sur Topic prod.paiements », and under it who did it; the event that sums up a burst says how many more. */
function aclSentence(e: StoredEvent): Sentence {
  const d = e.details;
  const added = e.type === 'acl_added';
  const flag = e.severity !== 'info';
  const note = aclOrigin(d);
  if (typeof d.others === 'number') return { segs: [tn(added ? 'events.s.aclMoreAdded' : 'events.s.aclMoreRemoved', d.others)], flag, note };
  const name = String(d.resource_name ?? '');
  const on: Seg[] = [aclResource[String(d.resource_type)] ?? String(d.resource_type ?? ''), ' ', { topic: name }];
  if (d.pattern === 'prefixed') on.push(t('events.s.aclPrefixed'));
  if (d.host && d.host !== '*') on.push(t('events.s.aclHost', { host: String(d.host) }));
  const permission = String(d.permission ?? '');
  const segs = expand(t(added ? 'events.s.aclAdded' : 'events.s.aclRemoved'), {
    who: [{ topic: String(d.principal ?? '') }],
    permission: [permission.charAt(0).toUpperCase() + permission.slice(1)],
    operation: [String(d.operation ?? '')],
    on,
  });
  return { segs, flag, note };
}

/** The object an event is about, as the chronicle knows it: a partition is read on its topic, anything else is the cluster. */
export function objectOfEvent(type: string, subject: string): { kind: 'broker' | 'topic' | 'group' | 'connector' | 'cluster'; name: string } {
  if (eventKinds.brokers.includes(type) && (type.startsWith('broker') || type.startsWith('log_dir'))) return { kind: 'broker', name: subject.split('/')[0] };
  if (eventKinds.topics.includes(type)) return { kind: 'topic', name: subject };
  if (eventKinds.groups.includes(type)) return { kind: 'group', name: subject };
  if (eventKinds.partitions.includes(type) && subject.includes('/')) return { kind: 'topic', name: subject.slice(0, subject.lastIndexOf('/')) };
  if (eventKinds.connect.includes(type) && subject.includes('/')) return { kind: 'connector', name: subject.slice(subject.indexOf('/') + 1) };
  return { kind: 'cluster', name: '' };
}
