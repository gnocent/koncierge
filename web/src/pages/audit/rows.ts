// The lines of the table of the Audit, out of the entries of `/audit`. Pure: the words are given, no Svelte, no DOM, no clock.
import type { AuditEntry } from '../../lib/api/platform';
import type { Series } from '../../lib/audit';
import { explainedBy } from '../../lib/auditExplained.ts';
import type { t, tk, tn } from '../../lib/i18n';

export interface Words {
  /** The account signed in: its lines say so. */
  me?: string;
  t: typeof t;
  tn: typeof tn;
  tk: typeof tk;
  /** The hour of a date in ms, with its day when it is not today's. */
  when: (ms: number) => string;
  cluster: (id: string) => string;
  /** The words of the journal for an action. */
  said: (action: string, details?: unknown) => string;
  /** A change that the collection saw: who is said to have made it, and what it is. */
  change: (e: AuditEntry) => { by: string; what: string };
  /** What an entry that is not an action of a cluster says besides its label: the address of a refusal, the reason of an approval. */
  detail?: (action: string, details: Record<string, unknown>) => string;
  /** The phrase of a code that Kafka answered to a part of a lot. */
  refusal?: (code: string) => string;
}

export type Nature = 'off' | 'denied' | 'failed' | 'change' | 'login' | 'read' | 'gesture';

export interface Row {
  key: string;
  /** The entry the line opens: the latest of those it gathers; 0 for a change that the collection saw. */
  id: number;
  entry: AuditEntry;
  when: string;
  nature: Nature;
  actor: string;
  what: string;
  times: number;
  /** The entries the line gathers, latest first. */
  entries: AuditEntry[];
  cluster: string;
  object: string;
  before: string;
  after: string;
  /** The line that stands for a series of changes of replicas. */
  fold?: { n: number; open: boolean; job?: number };
  /** A line of an unfolded series. */
  child?: boolean;
  /** The changes that the collection saw for this gesture, told on the right. */
  seen?: AuditEntry[];
  /** A failed entry of which Kafka did not say whether it was applied: still to look at, but not known to have failed. */
  unsure?: boolean;
  /** A gesture whose change the collection has not seen yet. */
  pending?: boolean;
}

/** Two refusals of the same account, action and target closer than this are one line. */
export const SAME = 10 * 60_000;

const scalar = (v: unknown) => (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean' ? String(v) : '');

function natureOf(e: AuditEntry & { off?: boolean }): Nature {
  if (e.change_id) return 'change';
  if (e.nature === 'denied' || e.action === 'login.failure') return 'denied';
  if (e.action.startsWith('action.failed.') || e.action.startsWith('action.partial.')) return 'failed';
  if (e.off) return 'off';
  if (e.action === 'login') return 'login';
  return e.nature === 'read' ? 'read' : 'gesture';
}

/** A lot sent: its partitions, then what Kafka refused in it, one sentence per code. */
function lot(e: AuditEntry, words: Words): string {
  const d = (e.details ?? {}) as { sent?: unknown[]; refusals?: { code: string; n: number }[] | null };
  if (!d.sent) return '';
  const refused = (d.refusals ?? []).map((r) => words.tn('refusal.lot', r.n, { phrase: words.refusal?.(r.code) ?? r.code }));
  return [words.tn('unit.partitions', d.sent.length), ...refused].join(' · ');
}

/** What an entry changed, in a cell: the whole of it is told on the right. */
function changed(e: AuditEntry, nature: Nature, words: Words): { before: string; after: string } {
  const d = (e.details ?? {}) as { before?: unknown; after?: unknown; changes?: { before?: unknown; after?: unknown }[]; reason?: unknown; error?: unknown; role?: unknown; from?: unknown; to?: unknown };
  const told = words.detail?.(e.action, d as Record<string, unknown>) ?? '';
  if (nature === 'denied' || nature === 'failed') {
    const why = scalar(d.reason);
    return { before: '', after: why ? words.tk(`audit.denied.reason.${why}`, {}, why) : scalar(d.error) || told };
  }
  if (e.action === 'move.lot') return { before: '', after: lot(e, words) };
  const first = d.changes?.[0];
  const more = d.changes && d.changes.length > 1 ? ` +${d.changes.length - 1}` : '';
  if (first) return { before: scalar(first.before), after: `${scalar(first.after)}${more}` };
  // The moves at once of a reassignment, before and after.
  if (e.action === 'move.concurrency') return { before: scalar(d.from), after: scalar(d.to) };
  return { before: scalar(d.before), after: scalar(d.after) || scalar(d.role) || told };
}

export function rowsOfEntries(entries: AuditEntry[], known: (cluster: string) => boolean, words: Words, journalCluster?: string): Row[] {
  const rows: Row[] = [];
  // The oldest refusal already gathered under a line, by account, action and target.
  const open = new Map<string, { row: Row; since: number }>();
  for (const e of entries) {
    const nature = natureOf(e);
    const same = JSON.stringify([e.actor, e.action, e.target ?? '']);
    if (nature === 'denied') {
      const run = open.get(same);
      if (run && run.since - e.ts <= SAME) {
        run.row.times++;
        run.row.entries.push(e);
        run.since = e.ts;
        continue;
      }
    }
    const target = e.target ?? '';
    const cut = target.indexOf('/');
    const head = cut > 0 ? target.slice(0, cut) : target;
    const cluster = journalCluster ?? (head && known(head) ? head : '');
    const object = cluster && head === cluster ? (cut > 0 ? target.slice(cut + 1) : '') : target;
    const ip = scalar((e.details as { ip?: unknown } | undefined)?.ip);
    const seen = e.change_id ? words.change(e) : undefined;
    const row: Row = {
      key: e.change_id ?? String(e.id),
      // A change that a gesture explains opens that gesture.
      id: e.change_id ? (e.gesture ?? 0) : e.id,
      entry: e,
      when: words.when(e.ts),
      nature,
      actor: seen ? seen.by : e.actor && e.actor !== 'anonymous' ? (e.actor === words.me ? words.t('aub.you', { name: e.actor }) : e.actor) : words.t('aub.nobody'),
      what: seen ? seen.what : words.said(e.action, e.details),
      times: 1,
      entries: [e],
      cluster: cluster ? words.cluster(cluster) : '',
      // A reassignment is a number: it says what it is.
      object: object.startsWith('rule_crossed:') ? words.t('aub.object.rule', { name: object.slice('rule_crossed:'.length) }) : e.action.startsWith('move.') && /^\d+$/.test(object) ? words.t('journal.job', { id: object }) : object || (ip ? words.t('aub.from', { ip }) : ''),
      ...changed(e, nature, words),
      ...(nature === 'failed' && (e.details as { state?: unknown } | undefined)?.state === 'unknown' ? { unsure: true } : {}),
    };
    rows.push(row);
    if (nature === 'denied') open.set(same, { row, since: e.ts });
  }
  return rows;
}

/** A change that a gesture on the page explains is told with that gesture (« constaté à »), not on a line of its own. */
export function underGesture(rows: Row[]): Row[] {
  const gestures = new Set(rows.filter((r) => !r.entry.change_id).map((r) => r.entry.id));
  const seen = explainedBy(rows.map((r) => r.entry), gestures);
  return rows.filter((r) => !(r.entry.change_id && r.entry.gesture && seen.has(r.entry.gesture))).map((r) => (!r.entry.change_id && seen.has(r.entry.id) ? { ...r, seen: seen.get(r.entry.id) } : r));
}

/** The series of the journal (`fold`) on the lines of the table: one line each, its changes under it when open. */
export function foldLines(rows: Row[], series: Series[], open: Record<string, boolean>, title: (s: Series) => string): Row[] {
  const keys = (s: Series) => s.changes.map((c) => String(c.change_id));
  const first = new Map(series.map((s) => [keys(s)[0], s]));
  const inside = new Set(series.flatMap(keys));
  const byKey = new Map(rows.map((r) => [r.key, r]));
  return rows.flatMap((r) => {
    const s = first.get(r.key);
    if (!s) return inside.has(r.key) ? [] : [r];
    const key = `fold:${r.key}`;
    const head: Row = { ...r, key, what: title(s), object: s.topics.length > 1 ? `${s.topics[0]} +${s.topics.length - 1}` : s.topics[0], fold: { n: s.changes.length, open: !!open[key], job: s.job } };
    return [head, ...(open[key] ? keys(s).flatMap((k) => (byKey.has(k) ? [{ ...byKey.get(k)!, child: true }] : [])) : [])];
  });
}

/** A gesture is said to wait for its change for ten minutes, where changes are listed and none is explained by it. */
export function isPending(e: AuditEntry, more: { changes: boolean; explained: Set<number>; awaits: (e: AuditEntry) => boolean; now: number }): boolean {
  return more.changes && e.nature === 'gesture' && !more.explained.has(e.id) && more.awaits(e) && more.now - e.ts < 600_000;
}

/** Who read one object is counted on one cluster: a topic of that name on two clusters is two objects. */
export function asksReaders(f: { show: string; object: string; clusters: string[] }, others: boolean): boolean {
  return f.show === 'reads' && !!f.object && f.clusters.length === 1 && !others;
}

export function retentionLine(
  r: { days: number; oldest?: number; parts: { days: number; clusters: string[] }[]; down: { cluster: string; last?: number }[] },
  words: { t: (k: never, p?: never) => string; date: (ms: number) => string; cluster: (id: string) => string },
): string {
  const t = words.t as (k: string, p?: object) => string;
  const names = (ids: string[]) => ids.map(words.cluster).join(', ');
  const oldest = r.oldest ? t('audit.sum.oldest', { date: words.date(r.oldest) }) : '';
  const parts = r.parts.length ? t('audit.sum.changes', { parts: r.parts.map((p) => t('audit.sum.part', { days: p.days, names: names(p.clusters) })).join(', ') }) : '';
  const down = r.down.map((d) => t('audit.sum.down', { names: words.cluster(d.cluster), last: d.last ? t('audit.sum.last', { date: words.date(d.last) }) : '' }));
  return [`${t('audit.sum.retention')} : ${t('audit.sum.keep', { days: r.days })}${oldest}.`, parts, ...down].filter(Boolean).join(' ');
}
