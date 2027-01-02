// What the actions say: when they are offered, the codes of the API in words,
// the errors, what a move of offsets amounts to, what a job of moves is doing.
// Every code goes through here; the words themselves are in the catalogues. An
// unknown code shows its detail.
import { ApiError, type ActionNote, type BrokerLoad, type ActionPlan, type ActionResult, type AuditEntry, type GroupDeleteView, type Guardrails, type MemberRemoveView, type MoveJob, type OffsetChange, type ReplayJob, type ReplayView } from './api';
import { clusters } from './clusters.svelte';
import { bytes, duration, num, timeOfDay } from './format';
import { de, t, tk, tn, tnk, type Key } from './i18n';
import { prefs } from './prefs.svelte';
import { codedOf, groupPhrase, inline, refusalPhrase } from './refusals';
import type { Notice } from './notice.svelte';
import { enc, href } from './router.svelte';
import { electSaid, type ElectResult, type ElectWords } from './electSaid';
import { closedBy } from './writeRule';

/** Why no action is offered here, if none is. */
export type Closed = 'reader' | 'readonly' | 'past';
/** Why a replay is not started from the replays: the reasons of `closed`, and a source that no longer answers. */
export type StartShut = Closed | 'mute';

export function closed(cluster: string, at: number | undefined): Closed | null {
  return closedBy(clusters.operates(cluster), !!clusters.byId(cluster)?.actions, at);
}

/** The reason a closed gesture gives, said in words (undefined when it is open). */
export const closedWhy = (c: Closed | null) => (c === null ? undefined : c === 'reader' ? t('action.reader') : c === 'readonly' ? t('operation.shut.readonly') : t('action.past'));

/**
 * The cause of an offsets plan that is refused or to check, in words: `no_offsets` and the names `['billing']`.
 * Empty for a cause that this version does not know, the English of the server then stands.
 */
function offsetsWhy(why: string, names: string[]): string {
  const vars = ((): Record<string, string> => {
    switch (why) {
      case 'outside_log':
      case 'shift_beyond_end':
        return { offset: names[0] ?? '', where: names.slice(1).join(', ') };
      case 'positions_outside_log':
      case 'position_below_start':
        return { where: names.join(', ') };
      case 'no_offsets':
      case 'same_group':
      case 'keep_no_offsets':
        return { group: names[0] ?? '' };
      case 'clean_keep_absent':
        return { topic: names[0] ?? '', group: names[1] ?? '' };
      case 'clean_no_leader':
        return { topic: names[0] ?? '', detail: names[1] ?? '' };
      case 'clean_identical':
        return { topic: names[0] ?? '', groups: names.slice(1).join(', ') };
      case 'partitions_gone':
        return { list: names.join(', ') };
      case 'active_behind':
        return { group: names[0] ?? '', topic: names[1] ?? '', detail: names[2] ?? '' };
      default:
        return {};
    }
  })();
  return tk(`offsets.why.${why}`, vars, '');
}

/** The codes of a message.produce whose detail starts with the side it is about, value or key. */
const SIDED = new Set(['schema_unknown', 'schema_unavailable', 'encode_failed']);

/**
 * `cluster` is the cluster the note is read under (the source of a replay), `targetName` the name that the server gave for the
 * cluster a replay writes to: whoever operates the source alone does not have the target among the clusters.
 */
export function noteBody(side: 'blocker' | 'warning', n: ActionNote, ctx?: { cluster: string; targetName?: string; placement?: boolean }): string {
  // `3: orders/2 no_broker_keeps_the_rule`: how many, the first of them, why.
  const refused = n.code === 'plan_refused' ? /^(\d+): (.+) (\S+)$/.exec(n.detail ?? '') : null;
  if (refused) {
    // A reason may carry its detail: brokers_without_rack:13,14.
    const [why, detail = ''] = refused[3].split(/:(.*)/s);
    return tn('action.blocker.plan_refused', Number(refused[1]), { partition: refused[2], why: tk(`action.refused.${why}`, { detail }, refused[3]) });
  }
  // A move that changes the number of copies: how many partitions, the way out in the sentence.
  if (n.code === 'rf_change' && /^\d+$/.test(n.detail ?? '')) return tn('refusal.rf_change', Number(n.detail), {});
  // What the cluster would refuse of a plan (ValidateOnly), and what could not be judged: sentences of the plan, the text of Kafka in the fold.
  if (n.code === 'cluster_would_refuse') {
    if (n.reason === 'alter') return t('refusal.would.alter');
    // The creation policy is named only when the cluster named it.
    if (n.reason === 'create' && codedOf(n.detail ?? '')?.code !== 'POLICY_VIOLATION') return t('refusal.would.createOther');
    if (n.reason && ['config', 'create', 'partitions', 'quota'].includes(n.reason)) return t(`refusal.would.${n.reason}` as 'refusal.would.alter');
    const k = (n.reason === 'throttle_topics' && /^POLICY_VIOLATION\b/.test(n.detail ?? '') ? 'policy_topics' : n.reason) ?? '';
    if (['policy_topics', 'throttle_topics', 'throttle_brokers'].includes(k)) return tn(`refusal.would.${k}` as 'refusal.rf_change', n.names?.length ?? 1, {});
  }
  if (n.code === 'not_validated') return n.reason && ['mutation_quota', 'quotas_unread', 'throttled'].includes(n.reason) ? t(`refusal.notValidated.${n.reason}` as 'refusal.notValidated.throttled') : t('refusal.notValidated');
  // An offsets plan refused or to check: the cause in words, the English of the server in the bubble of the note.
  const offsetsReason = n.reason && (n.code === 'offsets_refused' || n.code === 'offsets_warning') ? offsetsWhy(n.reason, n.names ?? []) : '';
  if (offsetsReason) return tk(`action.${side}.${n.code}`, { detail: offsetsReason }, n.detail || n.code);
  // What a schema of the registry says of the value or of the key: `value: customer.birth: …`, said with its side.
  const sided = SIDED.has(n.code) ? /^(value|key): (.*)$/s.exec(n.detail ?? '') : null;
  if (sided) return tk(`action.${side}.${n.code}`, { side: tk(`messages.${sided[1]}`), detail: sided[2] }, n.detail || n.code);
  // A message over the limit of the topic: `5000 bytes, max.message.bytes of the topic 2000`.
  const large = n.code === 'message_too_large' ? /^(\d+) bytes, max\.message\.bytes of the topic (\d+)$/.exec(n.detail ?? '') : null;
  if (large) return t('action.blocker.message_too_large', { size: bytes(Number(large[1])), max: bytes(Number(large[2])) });
  // The state of a connector in a note, in words; the group of a sink of Connect: `names` is the group, the Connect cluster, the connector and its state.
  if (n.code === 'not_stopped') return tk(`action.${side}.not_stopped`, { detail: tk(`connect.state.${n.detail}`, {}, n.detail ?? '').toLowerCase() });
  if (n.code === 'connector_group') {
    const [, connectName = '', connector = '', state = ''] = n.names ?? [];
    return tk(`action.warning.connector_group${state === 'STOPPED' ? '.stopped' : ''}`, { connect: connectName, connector, state: tk(`connect.state.${state}`, {}, state).toLowerCase() }, n.code);
  }
  // A reference to a schema that does not exist: `names` are the reference, its subject, the version asked for and the last one ("": none).
  if (n.code === 'reference_unknown') {
    const [name = '', subject = '', version = '', last = ''] = n.names ?? [];
    const why = last ? t('sref.why.noVersion', { subject, version, last }) : t('sref.why.noSubject', { subject });
    return t('action.blocker.reference_unknown', { name, why });
  }
  // A copy from a super user that no ACL names says so.
  if (n.code === 'copy_nothing' && (n.detail === 'super_user' || n.detail === 'super_unknown')) return t(`action.blocker.copy_nothing.${n.detail}`);
  // A copy that would create more ACLs than one action may: how many.
  if (n.code === 'copy_too_many' && /^\d+$/.test(n.detail ?? '')) return tn('action.blocker.copy_too_many', Number(n.detail));
  // The registry gives its reasons as they are; it may give none.
  if (n.code === 'incompatible' && !n.detail) return t('action.blocker.incompatible.none');
  // A schema the registry holds already, "version 3, id 100231"; a version that others refer to, "v2 by orders-value v4, x v1".
  const known = n.code === 'already_registered' ? /^version (\d+), id (\d+)$/.exec(n.detail ?? '') : null;
  if (known) return t('action.warning.already_registered', { version: known[1], id: known[2] });
  const referred = n.code === 'referenced' ? /^v(\d+) by (.+)$/s.exec(n.detail ?? '') : null;
  if (referred) return t('action.blocker.referenced', { version: referred[1], by: referred[2] });
  // The ids of schema not translated: the two registries are not the same, or only one of the two clusters has one (`relais:one_side`,
  // and `side` the one that has none), said with the names of the two clusters.
  const oneSide = n.code === 'schema_ids_untranslated' ? /^(.+):one_side$/s.exec(n.detail ?? '') : null;
  if (oneSide) {
    const source = ctx ? (clusters.byId(ctx.cluster)?.name ?? ctx.cluster) : '';
    const target = ctx?.targetName ?? clusters.byId(oneSide[1])?.name ?? oneSide[1];
    return t(`action.warning.schema_ids_untranslated.one_side.${n.side === 'source' ? 'source' : 'target'}`, { source, target, de: de(source) });
  }
  // The notes of a removal of leaders and of its return (`job:count` for an overlap); a code that no sentence says is told by a generic one.
  const [pJob = '', pN = ''] = (n.detail ?? '').split(':');
  const count = Number(pN || pJob);
  const counted = COUNTED_NOTES.has(n.code) && Number.isFinite(count);
  const placed = (counted ? tnk(`placement.note.${n.code}`, count, { detail: n.detail ?? '', job: pJob }) : '') || tk(`placement.note.${n.code}`, { detail: n.detail ?? '', job: pJob, n: pN }, '');
  if (placed) return placed;
  if (ctx?.placement && !tk(`action.${side}.${n.code}`, {}, '') && !(counted && tnk(`action.${side}.${n.code}`, count, {}))) return t('placement.note.unknown', { code: n.code });
  // A disk that a plan leaves over the objective: `9:83:80`, the broker, its share after, the objective.
  const over = n.code === 'disk_over_target' ? /^(\d+):(\d+):(\d+)$/.exec(n.detail ?? '') : null;
  if (over) return t('action.warning.disk_over_target', { broker: over[1], after: over[2], target: over[3] });
  // The ceilings that could not be read: cap_cpu,cap_net, said as the CPU, the network.
  const detail = n.code === 'cap_inactive' ? (n.detail ?? '').split(',').map((c) => tk(`placement.cap.of.${c}`, {}, c)).join(', ') : (n.detail ?? '');
  const said = counted ? tnk(`action.${side}.${n.code}`, count, { detail, de: de(detail), names: (n.names ?? []).join(', ') }) : '';
  return said || tk(`action.${side}.${n.code}`, { detail, de: de(detail), names: (n.names ?? []).join(', ') }, n.detail || n.code);
}

/** A note, in words; the one of a message of a gesture of several says which one: `Message 3 : …`. */
/** The notes whose detail is a count of partitions, or of ACLs: their sentence has a singular and a plural (`<key>.one`, `<key>.other`). */
const COUNTED_NOTES = new Set([
  'demote_left',
  'demoted_not_back',
  'undo_first_held',
  'undo_not_ready',
  'demotion_overlaps',
  'undo_claimed',
  'acl_exists',
  'acl_missing',
  'acl_deny',
  'acl_wildcard_resource',
  'acl_wildcard_principal',
  'acl_all_operations',
]);

export function noteText(side: 'blocker' | 'warning', n: ActionNote, ctx?: { cluster: string; targetName?: string; placement?: boolean }): string {
  const text = noteBody(side, n, ctx);
  return n.index === undefined ? text : t('action.note.message', { n: n.index + 1, text });
}

// --- the approval of a second operator -------------------------------------------------

/**
 * Whether an action waits for a second operator on a cluster whose `approval` lists these families: the table of
 * `Actions.NeedsApproval` of the server, which decides in the end. `destructive` is the plan's.
 */
export function needsApproval(families: string[] | undefined, kind: string, destructive: boolean): boolean {
  return (families ?? []).some((f) => {
    switch (f) {
      case 'all':
        return true;
      case 'destructive':
        return destructive;
      case 'topics':
        return kind.startsWith('topic.') && kind !== 'topic.replay';
      case 'messages':
        return kind === 'message.produce' || kind === 'topic.replay';
      case 'offsets':
        // The gestures on a group itself (deleting it, removing a member) are of this family too.
        return kind.startsWith('offsets.') || kind.startsWith('group.');
      case 'placement':
        return kind.startsWith('placement.');
      case 'security':
        return /^(acl|scram|quota)\./.test(kind);
      case 'ecosystem':
        return /^(schema|connector|task)\./.test(kind);
      default:
        return false;
    }
  });
}

/** Which actions a cluster submits, in a sentence: "destructive and security actions", or all of them. */
export function approvalSentence(cluster: string, families: string[]): string {
  if (families.includes('all')) return t('approval.panel.all', { cluster });
  const words = families.map((f) => tk(`approval.family.${f}`, {}, f));
  return t('approval.panel', { cluster, families: new Intl.ListFormat(prefs.lang, { type: 'conjunction' }).format(words) });
}

/** `kind`: which system refused the action, Kafka, the registry or Connect. */
export function errorText(e: unknown, kind = ''): string {
  if (!(e instanceof ApiError)) return (e as Error).message;
  if (e.code === 'replay_target_cluster') return resumeRefusal(e.message) ?? t('action.error.replay_target_cluster', { msg: e.message });
  // A purge up to a group that the cluster no longer lets follow: the code opens the message (see checkGroupStillThere).
  if (e.code === 'action_failed' || e.code.startsWith('purge_')) {
    const unread = /^purge_group_unread, (\w+)/.exec(e.message);
    if (unread) return tk(`action.error.purge_group_unread.${unread[1]}`, {}, t('action.error.purge_group_unread'));
    if (e.message.startsWith('purge_past_group') || e.code === 'purge_past_group') return t('action.error.purge_past_group');
    if (e.code === 'purge_group_unread') return t('action.error.purge_group_unread');
  }
  // A cancel that sent nothing: the code opens the message (see cancelRun).
  const sentNothing = /^(cancel_unread|cancel_nothing)\b/.exec(e.message);
  if (sentNothing) return t(`action.error.${sentNothing[1]}` as Key);
  const by = e.code !== 'action_failed' ? '' : kind === 'connector.offsets' ? '_offsets' : kind.startsWith('schema.') ? '_registry' : /^(connector|task)\./.test(kind) ? '_connect' : '';
  return tk(`action.error.${e.code}${by}`, { msg: e.message }, e.status === 403 ? t('action.error.forbidden') : e.message);
}

/** The refusals of Kafka to a commit of offsets that a gesture on a group can run into, by the code Kafka gives. */
const COMMIT_REFUSALS = ['UNKNOWN_MEMBER_ID', 'ILLEGAL_GENERATION', 'REBALANCE_IN_PROGRESS', 'STALE_MEMBER_EPOCH', 'NON_EMPTY_GROUP', 'GROUP_AUTHORIZATION_FAILED', 'GROUP_ID_NOT_FOUND', 'COORDINATOR_NOT_AVAILABLE', 'NOT_COORDINATOR'];

/**
 * The refusals of Kafka to a gesture on a group itself (group.delete, group.remove_member). The words are those of the gesture, not of a commit:
 * `action.refused.group.<code>`, or the generic ones for the coordinator.
 */
const GROUP_REFUSALS = ['NON_EMPTY_GROUP', 'FENCED_INSTANCE_ID', 'UNKNOWN_MEMBER_ID', 'GROUP_ID_NOT_FOUND', 'GROUP_AUTHORIZATION_FAILED', 'COORDINATOR_NOT_AVAILABLE', 'NOT_COORDINATOR'];

/**
 * A gesture on a group that Kafka refused after the launch: the code as Kafka gives it, the words for it, what the refusal leaves (`nothing`: what
 * is unchanged), and what was written (the count of partitions that went through when some did, 0 when none; a gesture on the group itself writes
 * none). Null for anything else. The rare case: the usual refusal is Koncierge's own, which reads the cluster again before writing and sends nothing
 * (409 plan_stale, plan_blocked).
 */
export function kafkaRefusal(e: unknown, kind: string): { code: string; text: string; nothing: string; written: number; total: number } | null {
  if (!(e instanceof ApiError) || e.code !== 'action_failed') return null;
  const ofGroup = kind.startsWith('group.');
  if (!ofGroup && !kind.startsWith('offsets.')) return null;
  const code = (ofGroup ? GROUP_REFUSALS : COMMIT_REFUSALS).find((c) => e.message.includes(c));
  if (!code) return null;
  const part = /(\d+) of (\d+) partitions written/.exec(e.message);
  return {
    code,
    text: ofGroup ? tk(`action.refused.group.${code}`, {}, t(`action.refused.${code}` as Key)) : t(`action.refused.${code}` as Key),
    nothing: t(ofGroup ? (`action.refused.nothing.${kind}` as Key) : 'action.refused.nothing'),
    written: part ? Number(part[1]) : 0,
    total: part ? Number(part[2]) : 0,
  };
}

/** A name cut in the middle to fit, its end kept: the end is what tells the groups of a family apart. The whole name is for a bubble. */
export function middleCut(name: string, max = 56): string {
  if (name.length <= max) return name;
  const head = Math.ceil((max - 1) / 2);
  return `${name.slice(0, head)}…${name.slice(name.length - (max - 1 - head))}`;
}

/**
 * What differs between a name typed again and the name asked for, in words the screen can say exactly: the characters that are missing at the
 * end (the typed text is the beginning of the name), the characters that are too many, or the first place where they part. Null when they are
 * the same or nothing is typed yet.
 */
export function retypeGap(typed: string, wanted: string): { kind: 'missing' | 'extra' | 'differs'; n: number; at: number; typedEnd: string; wantedEnd: string } | null {
  if (!typed || typed === wanted) return null;
  // Both ends are cut at the same place, so that the one that differs shows against the other: `…2026-1` and `…2026-11`.
  const from = Math.max(0, Math.max(typed.length, wanted.length) - 12);
  const end = (x: string) => (from > 0 ? '…' : '') + x.slice(from);
  const typedEnd = end(typed);
  const wantedEnd = end(wanted);
  if (wanted.startsWith(typed)) return { kind: 'missing', n: wanted.length - typed.length, at: typed.length, typedEnd, wantedEnd };
  if (typed.startsWith(wanted)) return { kind: 'extra', n: typed.length - wanted.length, at: wanted.length, typedEnd, wantedEnd };
  let i = 0;
  while (i < typed.length && i < wanted.length && typed[i] === wanted[i]) i++;
  return { kind: 'differs', n: 0, at: i + 1, typedEnd, wantedEnd };
}

/** The two ids of a refusal 409 `cluster_changed`, read in the sentence of the server (empty when it says none); null for any other error. */
export function clusterChange(e: unknown): { expected: string; received: string } | null {
  if (!(e instanceof ApiError) || e.code !== 'cluster_changed') return null;
  const m = /Kafka cluster "([^"]*)" while its history keeps "([^"]*)"/.exec(e.message);
  return { expected: m?.[2] ?? '', received: m?.[1] ?? '' };
}

/** -1 in `old` or `new`: no offset there. */
export const NONE = -1;

/** The key of the context where a form of offsets says that its preview goes on an axis of time. */
export const MOVE_AXIS = Symbol('move-axis');
/** The axis a reset to a date is drawn on: the range of the axis (1h, 6h, 24h, 72h) and the date of the reset, Unix ms. */
export interface MoveAxis {
  range: string;
  at: number;
  /** A click on the axis of the preview: the date under the pointer, which the form takes as its own. */
  pick?: (ms: number) => void;
}

export interface MoveTotals {
  partitions: number;
  /** Messages the group will never read. */
  skipped: number;
  /** Messages the group will read again. */
  replayed: number;
  created: number;
  removed: number;
}

export function totals(changes: OffsetChange[]): MoveTotals {
  const out: MoveTotals = { partitions: changes.length, skipped: 0, replayed: 0, created: 0, removed: 0 };
  for (const c of changes) {
    if (c.old === NONE) out.created++;
    else if (c.new === NONE) out.removed++;
    else if (c.new > c.old) out.skipped += c.new - c.old;
    else out.replayed += c.old - c.new;
  }
  return out;
}

/** What a set of moves does to the messages, in words: skipped, replayed, created, removed. */
export function movesWords(rows: OffsetChange[]): string {
  const s = totals(rows);
  return [
    s.skipped ? tn('action.moves.skipped', s.skipped) : '',
    s.replayed ? tn('action.moves.replayed', s.replayed) : '',
    s.created ? tn('action.moves.created', s.created) : '',
    s.removed ? tn('action.moves.removed', s.removed) : '',
  ]
    .filter(Boolean)
    .join(' · ');
}

/** How far a partition moves: an offset that appears or goes is always worth showing. */
export const distance = (c: OffsetChange) => (c.old === NONE || c.new === NONE ? Number.MAX_SAFE_INTEGER : Math.abs(c.new - c.old));

/** `name=value` lines; null when one of them is not. */
export function parsePairs(text: string): Record<string, string> | null {
  const out: Record<string, string> = {};
  for (const line of text.split('\n')) {
    const s = line.trim();
    if (!s) continue;
    const i = s.indexOf('=');
    if (i < 1) return null;
    out[s.slice(0, i).trim()] = s.slice(i + 1).trim();
  }
  return out;
}

/** Partitions typed as numbers and ranges, `0-5, 9`, sorted: [] when empty, null when it is not that or names one outside ids. */
export function parseRanges(text: string, ids: number[]): number[] | null {
  const known = new Set(ids);
  const out = new Set<number>();
  for (const part of text.split(',').map((s) => s.trim()).filter(Boolean)) {
    const m = /^(\d+)(?:\s*-\s*(\d+))?$/.exec(part);
    if (!m) return null;
    const [from, to] = [Number(m[1]), Number(m[2] ?? m[1])];
    if (to < from || !known.has(from) || !known.has(to)) return null;
    for (let id = from; id <= to; id++) if (known.has(id)) out.add(id);
  }
  return [...out].sort((a, b) => a - b);
}

/** Partitions written short, in runs: `0-5, 9`. */
export function compactRanges(ids: number[]): string {
  const sorted = [...ids].sort((a, b) => a - b);
  const runs: string[] = [];
  for (let i = 0; i < sorted.length; ) {
    let j = i;
    while (j + 1 < sorted.length && sorted[j + 1] === sorted[j] + 1) j++;
    runs.push(j === i ? String(sorted[i]) : `${sorted[i]}-${sorted[j]}`);
    i = j + 1;
  }
  return runs.join(', ');
}

// --- the guardrails --------------------------------------------------------------------

/** The guardrails of a cluster open to actions; the defaults of the server otherwise. */
export function guardrails(cluster: string): Guardrails {
  return clusters.byId(cluster)?.guardrails ?? { max_partitions: 1000, max_replication: 5, min_throttle_mib: 10, max_throttle_mib: 500, max_replay_messages: 100_000, strict: false };
}

// The usual throttles, in MiB/s, and the usual counts of partitions of a new topic.
const THROTTLES = [1, 2, 5, 10, 25, 50, 100, 200, 500, 1000, 2000, 5000];
const NEW_PARTITIONS = [1, 2, 3, 6, 12, 24, 48, 100, 200, 500, 1000, 2000, 5000];

const within = (list: number[], low: number, high: number) => [...new Set([low, ...list.filter((v) => v > low && v < high), high])];

/** The notches of a throttle, from the lowest the guardrails allow to the highest. */
export const throttleMarks = (g: Guardrails) => within(THROTTLES, g.min_throttle_mib, g.max_throttle_mib);

/** The notches of the partitions of a new topic, up to the guardrail. */
export const newPartitionMarks = (g: Guardrails) => within(NEW_PARTITIONS, 1, g.max_partitions);

/**
 * The notches of a topic of n partitions that grows: from the bottom, at a round
 * step, up to four times as many or the guardrail, so that the share added shows.
 * Those up to n cannot be taken; past a guardrail already reached, they are beyond it.
 */
export function growMarks(n: number, most: number): number[] {
  const high = Math.max(n + 1, most > n ? Math.min(4 * n, most) : 4 * n);
  const step = [1, 2, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000, 2500, 5000].find((s) => high / s <= 24) ?? 10_000;
  const marks = [n, high];
  for (let v = step; v < high; v += step) marks.push(v);
  return [...new Set(marks)].sort((a, b) => a - b);
}

/**
 * The notches of the messages a purge keeps in each partition: round counts
 * below the fullest partition, and its own count; 0 deletes everything.
 */
export function keepMarks(most: number): number[] {
  const rounds = [10, 100, 1000, 10_000, 100_000, 1_000_000, 10_000_000, 100_000_000, 1_000_000_000];
  return [...new Set([0, ...rounds.filter((v) => v < most), Math.max(most, 1)])];
}

/** The notches of a retention, in hours: 0 leaves the default of the cluster. */
export const RETENTION_MARKS = [0, 1, 24, 168, 720];

/** The words of an election told: the sentences of the catalogue, the sentence of a code for the gesture. */
export const electWords: ElectWords = {
  elected: (n) => tn('action.done.elected', n),
  refusedOld: (n) => tn('action.done.refused', n),
  refused: (n, names, code) => tn('action.done.refusedWhy', n, { names, phrase: groupPhrase('elect', code) }),
  unknown: (n) => tn('action.done.electUnknown', n),
  notSent: (n) => tn('action.done.notSent', n),
  notStarted: (n) => tn('action.done.notStarted', n),
  more: (n) => tn('refusal.more', n),
};

/** `fresh`: the plan made a group that did not exist (the body had `fresh`). */
export function doneNotice(cluster: string, plan: ActionPlan, given: ActionResult | undefined, opts: { fresh?: boolean } = {}): Notice {
  const result = given as Record<string, number> | undefined;
  const base = `/c/${enc(cluster)}`;
  const topic = `${base}/t/${enc(plan.target)}`;
  if (result?.job !== undefined) {
    const job = t('action.done.job', { what: jobTitle(plan.kind, plan.target) });
    const said = plan.kind === 'placement.leaders' ? electSaid(given as ElectResult, electWords) : null;
    // An even-out that started: the job first, then what its election did not do.
    return said?.more ? { text: `${job} ${said.text}`, href: href(`${base}/journal`), link: t('action.unknown.journal') } : { text: job };
  }
  if (result?.replay !== undefined) {
    const v = plan.after as ReplayView | undefined;
    return { text: t('action.done.replay', { source: v?.source ?? plan.target, target: replayTarget(v?.target ?? '', v?.target_cluster) }) };
  }
  if (plan.kind === 'placement.leaders') {
    const said = electSaid(given as ElectResult, electWords);
    return said.more ? { text: said.text, href: href(`${base}/journal`), link: t('action.unknown.journal') } : { text: said.text };
  }
  if (plan.kind === 'message.produce') {
    const { partition = 0, offset = 0 } = result ?? {};
    return {
      text: t('action.done.message.produce', { target: plan.target, partition, offset: num(offset) }),
      href: href(topic, { tab: 'messages', partition, offset }),
      link: t('action.link.read'),
    };
  }
  if (plan.kind === 'schema.register') {
    const r = given as Record<string, number | string> | undefined;
    return { text: t('action.done.schema.register', { subject: plan.target, version: r?.version ?? '?', id: r?.id ?? '?' }) };
  }
  if (plan.kind === 'schema.delete') {
    const r = given as Record<string, unknown> | undefined;
    return { text: t(r?.permanent ? 'action.done.schema.delete.permanent' : 'action.done.schema.delete.soft', { target: plan.target.replace('#', ' v') }) };
  }
  if (plan.kind === 'offsets.skip' && plan.changes?.length) {
    const rows = plan.changes;
    const n = totals(rows).skipped;
    const where = new Set(rows.map((c) => c.topic));
    const topicName = rows[0].topic;
    const time = timeOfDay(Date.now(), true);
    if (rows.length === 1) {
      const c = rows[0];
      return {
        text: tn('action.done.skip.one', n, { topic: c.topic, partition: c.partition, from: num(c.old), to: num(c.new), time }),
        href: `${base}/journal`,
        link: t('action.link.journal'),
        more: { href: href(`${base}/messages`, { topic: c.topic, partition: String(c.partition), around: String(c.new) }), link: t('action.link.around', { offset: num(c.new) }) },
      };
    }
    return { text: tn('action.done.skip.many', n, { k: rows.length, topic: where.size === 1 ? topicName : tn('unit.topics', where.size), time }), href: `${base}/journal`, link: t('action.link.journal') };
  }
  if (plan.kind === 'group.delete') {
    const v = plan.after as GroupDeleteView | undefined;
    return { text: tn('action.done.group.delete', v?.positions ?? plan.changes?.length ?? 0, { target: plan.target }), href: `${base}/journal`, link: t('action.link.journal') };
  }
  if (plan.kind === 'group.remove_member') {
    const v = plan.after as MemberRemoveView | undefined;
    return { text: t('action.done.group.remove_member', { instance: v?.member.instance_id ?? plan.target, group: v?.group ?? plan.target }), href: `${base}/g/${enc(v?.group ?? plan.target)}`, link: t('action.link.group') };
  }
  if (plan.kind === 'offsets.reset' && opts.fresh) {
    return { text: tn('action.done.offsets.fresh', plan.changes_total ?? plan.changes?.length ?? 0, { target: plan.target }), href: `${base}/g/${enc(plan.target)}`, link: t('action.link.group') };
  }
  if (plan.kind === 'connector.offsets' && (given as { framework_only?: boolean } | undefined)?.framework_only) {
    return { text: [t('action.done.connector.offsets', { target: plan.target }), t('action.done.connector.offsets.framework')].join(' ') };
  }
  const text = tk(`action.done.${plan.kind}`, { target: plan.target }, t('action.done.other'));
  if (plan.kind === 'topic.create' || plan.kind === 'topic.copy') return { text, href: topic, link: t('action.link.topic') };
  if (plan.kind.startsWith('offsets.')) return { text, href: `${base}/journal`, link: t('action.link.journal') };
  // The security: back to the part of the screen it changed.
  const part: Record<string, string | undefined> = { acl: undefined, scram: 'users', quota: 'quotas' };
  const area = plan.kind.split('.')[0];
  if (area in part) return { text, href: href(`${base}/security`, { tab: part[area] }), link: t('action.link.security') };
  return { text };
}

// --- the jobs of moves -----------------------------------------------------------------

const MIB = 1024 * 1024;

/** A throttle typed in MiB/s, in bytes per second. */
export const toRate = (mib: number) => Math.round(mib * MIB);
export const toMib = (rate: number) => Math.round((rate / MIB) * 1000) / 1000;
export const throttle = (rate: number | undefined) => t('move.rate', { n: num(toMib(rate ?? 0)) });

// --- the ceilings of a rebalance and of a drain -------------------------------------------

/** The notches of the ceilings, 0 meaning none: the CPU in percent, the network of the host in MiB/s. */
export const CPU_CAPS = [0, 50, 60, 70, 80, 90, 100];
export const NET_CAPS = [0, 100, 250, 400, 600, 800, 1000, 1500, 2500];
/** The ceiling of CPU a form starts from when no broker is busier. */
const CPU_START = 80;

/**
 * Where the sliders of the ceilings start, in percent and in MiB/s, from what the agents measure:
 * the first notch at or above the busiest broker, the CPU at 80 % at least, or none (0) when the
 * busiest is over the last notch. No broker is over it, so the preview is the one without ceiling
 * until the operator lowers one. A kind of measure no broker has is null: its ceiling would be inactive.
 */
export function startingCaps(items: BrokerLoad[]): { cpu: number | null; net: number | null } {
  // Over the last notch, none: starting on it would leave out the brokers measured over it before anyone lowered a slider.
  const above = (notches: number[], v: number) => notches.find((n) => n > 0 && n >= v) ?? 0;
  const cpus = items.flatMap((l) => (l.cpu ? [l.cpu.value * 100] : []));
  const nets = items.flatMap((l) => (l.net ? [l.net.value / MIB] : []));
  return {
    cpu: cpus.length ? above(CPU_CAPS, Math.max(CPU_START, ...cpus)) : null,
    net: nets.length ? above(NET_CAPS, Math.max(...nets)) : null,
  };
}

/** Whether a job still has something to do. */
export const jobActive = (j: MoveJob) => j.state !== 'done' && j.state !== 'cancelled';

/** The broker of a target `broker:5`. */
export const brokerOf = (target: string) => /^broker:(\d+)$/.exec(target)?.[1];

/** A removal of leaders is a placement.leaders that names the brokers (the audit says them, the chronicle only that there are some). */
export function leadersAway(kind: string | null | undefined, details: { away?: unknown } | null | undefined): boolean {
  const a = details?.away;
  return kind === 'placement.leaders' && (Array.isArray(a) ? a.length > 0 : a === true);
}

/** A balance of the leaders is a placement.leaders that reorders the replicas first (`balance` in the request). */
export const leadersBalance = (kind: string | null | undefined, details: { balance?: unknown } | null | undefined): boolean => kind === 'placement.leaders' && details?.balance === true;

/** The words of a gesture of an approval ("Supprimer un topic"): a removal or a balance of the leaders has its own, a code that has none is shown as it is. */
export function approvalGesture(kind: string, request: { away?: unknown; balance?: unknown } | null | undefined, tk: (key: string, vars?: Record<string, string | number>, fallback?: string) => string): string {
  const key = leadersAway(kind, request) ? 'placement.leadersAway' : leadersBalance(kind, request) ? 'placement.leadersBalance' : kind;
  return tk(`approval.kind.${key}`, {}, kind);
}

export function jobTitle(kind: string, target: string, request?: { away?: number[] }): string {
  if (leadersAway(kind, request)) return t('move.title.placement.leadersAway', { target: request!.away!.join(', ') });
  const broker = brokerOf(target);
  if (kind === 'placement.move' && broker) return t('move.title.moveBroker', { id: broker });
  // Several brokers left at once: broker:1,5,9.
  const several = /^broker:(\d+(?:,\d+)+)$/.exec(target)?.[1];
  if (kind === 'placement.move' && several) return t('move.title.moveBrokers', { ids: several.split(',').join(', ') });
  // The partitions of several topics: orders/0-2 payments/1.
  if (kind === 'placement.move' && /^\S+\/\S+( \S+\/\S+)+$/.test(target)) return t('move.title.moveParts', { n: target.split(' ').length });
  // The partitions of a job taken back one by one: job:48 orders/0,3 payments/1.
  const part = /^job:(\d+) \S/.exec(target)?.[1];
  if (kind === 'placement.undo' && part) return t('move.title.placement.undoPart', { target: part });
  // A rebalance of a part of the cluster: family:payments, team:billing, topics:3.
  const scoped = kind === 'placement.rebalance' ? /^(family|team|topics):(.+)$/.exec(target) : null;
  if (scoped?.[1] === 'family') return t('move.title.rebalanceFamily', { name: scoped[2] });
  if (scoped?.[1] === 'team') return t('move.title.rebalanceTeam', { name: scoped[2] });
  if (scoped?.[1] === 'topics') return tn('move.title.rebalanceTopics', Number(scoped[2]));
  return tk(`move.title.${kind}`, { target: broker ??/^job:(\d+)$/.exec(target)?.[1] ?? target }, `${kind} ${target}`);
}

/** Why a job is in pause: `operator`, `restart`, `broker_lost:5`, `under_min_isr:12`. */
export function pauseReason(reason: string): string {
  const coded = codedOf(reason);
  if (coded) return inline(refusalPhrase(coded.code));
  const [code, detail = ''] = reason.split(':');
  if (code === 'under_min_isr' && /^\d+$/.test(detail)) return tn('move.reason.under_min_isr', Number(detail));
  return tk(`move.reason.${code}`, { detail }, reason);
}

// --- the replays of messages -------------------------------------------------------------

/** Whether a replay still has something to do. */
export const replayActive = (j: ReplayJob) => j.state === 'running' || j.state === 'paused';

/** The target of a replay as said: its topic, behind its cluster when it is another one (`<cluster>/<topic>`). */
export const replayTarget = (topic: string, cluster?: string) => (cluster ? `${cluster}/${topic}` : topic);

/** What a replay of that many messages takes at least at a rate (messages per second): the seconds up to a minute, then the minutes, rounded. */
export function replayEta(messages: number, rate: number): string {
  const s = Math.max(1, Math.ceil(messages / rate));
  return duration((s < 60 ? s : Math.round(s / 60) * 60) * 1000);
}

/** Why a resume is refused when the replay writes to another cluster, from the words of the server: who is to blame, the cluster, or none (the server's own sentence). */
function resumeRefusal(msg: string): string | null {
  const operator = /^resuming needs the operator role on (\S+), /.exec(msg);
  if (operator) return t('action.error.replay_target_cluster.operator', { cluster: operator[1] });
  const gone = /^the cluster (\S+), which the replay writes to, (is no longer in the configuration|is not started|is closed to actions)$/.exec(msg);
  if (!gone) return null;
  const why = { 'is no longer in the configuration': 'gone', 'is not started': 'stopped', 'is closed to actions': 'closed' }[gone[2]];
  return t(`action.error.replay_target_cluster.${why}` as Key, { cluster: gone[1] });
}

/** Why a replay is in pause: `operator`, `restart`, `limit:<n>`, `error:<text>`. */
export function replayReason(reason: string): string {
  if (reason.startsWith('error:')) return t('replay.reason.error', { detail: reason.slice(6) });
  if (reason.startsWith('limit:')) return t('replay.reason.limit', { detail: num(Number(reason.slice(6))) });
  return tk(`replay.reason.${reason}`, {}, reason);
}

// --- the journal -----------------------------------------------------------------------

/** What the journal keeps of an action. */
export interface Details {
  before?: unknown;
  after?: unknown;
  changes?: OffsetChange[] | null;
  result?: Record<string, number> | null;
  error?: string;
  [key: string]: unknown;
}

export interface JournalLine {
  /** The action, without its prefix; null for what is not an action. */
  kind: string | null;
  failed: boolean;
  /** The entry of a gesture that Kafka took in part: refused in part, or with no answer for some. */
  partial: boolean;
  /** The entry written before the writing, which nothing completed (the process stopped between the two): what it holds is what was meant. */
  started: boolean;
  what: string;
  target: string;
  details: Details;
  restorable: boolean;
}

export function journalLine(cluster: string, e: AuditEntry): JournalLine {
  const m = /^action\.(failed\.|started\.|partial\.)?(.+)$/.exec(e.action);
  const kind = m ? m[2] : null;
  const details = (e.details ?? {}) as Details;
  const prefix = `${cluster}/`;
  // A balance of the leaders is an election that reordered first.
  const balanced = kind === 'placement.leaders' && !!(details.after as { leader_spread?: unknown } | undefined)?.leader_spread;
  // A removal of leaders carries the brokers that they leave.
  const away = leadersAway(kind, details as { away?: unknown });
  return {
    kind,
    failed: m?.[1] === 'failed.',
    partial: m?.[1] === 'partial.',
    started: m?.[1] === 'started.',
    what: away ? t('journal.action.placement.leadersAway') : balanced ? t('journal.action.placement.leadersBalance') : tk(`journal.action.${kind ?? e.action}`, {}, kind ?? e.action),
    target: e.target?.startsWith(prefix) ? e.target.slice(prefix.length) : (e.target ?? ''),
    details,
    // What failed half-way may have written a part: its preview says what is left.
    // A deleted group is made again from the positions its entry holds, whether the deletion ended, failed or stayed started.
    restorable: (!!kind?.startsWith('offsets.') || kind === 'group.delete') && !!details.changes?.length,
  };
}
