// The journal of audit, one page for every cluster: its filters (kept in the address), the way an entry reached Koncierge, and a
// change that a gesture of Koncierge explains, folded under it. Nothing here classes an entry: its nature and its family come
// from the server.
import { explainedBy } from './auditExplained.ts';
import type { AuditEntry, AuditQuery, AuditSummary } from './api';
import { groupPath, topicPath } from './objectPath.ts';

export type Show = 'all' | 'actions' | 'reads' | 'changes' | 'denied';
export const SHOWS: Show[] = ['all', 'actions', 'reads', 'changes', 'denied'];
export const FAMILIES = ['topics', 'groups', 'acl', 'connect', 'schemas', 'messages', 'moves', 'approvals', 'platform'] as const;
export type Period = '24h' | '7d' | '30d' | 'all' | 'other';
export const PERIODS: Period[] = ['24h', '7d', '30d', 'all', 'other'];
export type Via = '' | 'ui' | 'assistant' | 'platform';
export const VIAS: Via[] = ['', 'ui', 'assistant', 'platform'];

const DAY = 86_400_000;
const SPANS: Record<string, number> = { '24h': DAY, '7d': 7 * DAY, '30d': 30 * DAY };

/** The filters of the page, as the address says them. */
export interface AuditFilters {
  show: Show;
  period: Period;
  /** The period is in the address: chosen, not the default (an export covers the whole journal unless the period was chosen). */
  periodChosen: boolean;
  /** With period "other": the bounds, in milliseconds (0: open). */
  from: number;
  to: number;
  clusters: string[];
  kinds: string[];
  /** A name, "me" or "unknown"; empty for anyone. */
  actor: string;
  object: string;
  q: string;
  via: Via;
}

export const noFilters: AuditFilters = { show: 'all', period: '24h', periodChosen: false, from: 0, to: 0, clusters: [], kinds: [], actor: '', object: '', q: '', via: '' };

const pick = <T extends string>(v: string | null, list: readonly T[], def: T): T => (list.includes(v as T) ? (v as T) : def);
const ms = (v: string | null) => {
  const n = Number(v);
  return v && Number.isFinite(n) && n > 0 ? n : 0;
};

/** The filters in an address. `entry` (a link to one entry) lifts the period: the entry may be old. */
export function filtersOf(q: URLSearchParams, fixedCluster?: string): AuditFilters {
  return {
    show: pick(q.get('show'), SHOWS, 'all'),
    period: q.get('entry') ? 'all' : pick(q.get('period'), PERIODS, '24h'),
    periodChosen: q.has('period'),
    from: ms(q.get('from')),
    to: ms(q.get('to')),
    clusters: fixedCluster ? [fixedCluster] : q.getAll('cluster'),
    kinds: q.getAll('kind').filter((k) => (FAMILIES as readonly string[]).includes(k)),
    actor: q.get('actor') ?? '',
    object: q.get('object') ?? '',
    q: q.get('q') ?? '',
    via: pick(q.get('via'), VIAS, ''),
  };
}

/** The filters as parameters of an address: what has its default value is left out. */
export function paramsOf(f: AuditFilters, fixedCluster?: string): URLSearchParams {
  const p = new URLSearchParams();
  if (f.show !== 'all') p.set('show', f.show);
  if (f.periodChosen || f.period !== '24h') p.set('period', f.period);
  if (f.period === 'other') {
    if (f.from) p.set('from', String(f.from));
    if (f.to) p.set('to', String(f.to));
  }
  if (!fixedCluster) f.clusters.forEach((c) => p.append('cluster', c));
  f.kinds.forEach((k) => p.append('kind', k));
  if (f.actor) p.set('actor', f.actor);
  if (f.object) p.set('object', f.object);
  if (f.q) p.set('q', f.q);
  if (f.via) p.set('via', f.via);
  return p;
}

/** The filters worth saying in an export or a sentence: only those that were chosen. */
export function chosen(f: AuditFilters): Record<string, unknown> {
  return {
    show: f.show === 'all' ? undefined : f.show,
    period: f.periodChosen || f.period !== '24h' ? f.period : undefined,
    kind: f.kinds.length ? f.kinds : undefined,
    cluster: f.clusters.length ? f.clusters : undefined,
    actor: f.actor || undefined,
    object: f.object || undefined,
    q: f.q || undefined,
    via: f.via || undefined,
  };
}

/** The bounds of the period, in milliseconds (0: open), at the instant `now`. */
export function bounds(f: AuditFilters, now: number): { from: number; to: number } {
  if (f.period === 'all') return { from: 0, to: 0 };
  if (f.period === 'other') return { from: f.from, to: f.to };
  return { from: now - SPANS[f.period], to: 0 };
}

export interface Context {
  /** The access whose journal is read (?platform=), "Mes actions" (?mine=1), the entry looked for (?entry=). */
  platform?: string;
  mine?: boolean;
  entry?: boolean;
  /** The author is "Moi" when the page knows who asks. */
  me?: string;
}

/** The query of the server for the filters, at the instant `now`. The changes come with "all" and "changes", never for an access, nor for an entry looked for. */
export function queryOf(f: AuditFilters, now: number, c: Context = {}): AuditQuery {
  const { from, to } = bounds(f, now);
  const actor = f.actor === 'me' && c.me ? c.me : f.actor;
  return {
    show: f.show === 'all' ? undefined : f.show,
    kind: f.kinds,
    actor: c.mine ? undefined : actor || undefined,
    object: f.object || undefined,
    q: f.q || undefined,
    from: from || undefined,
    to: to || undefined,
    cluster: f.clusters,
    platform: c.platform,
    via: c.mine ? f.via || undefined : undefined,
    changes: !c.mine && !c.platform && !c.entry && (f.show === 'all' || f.show === 'changes') && (!actor || actor === 'unknown'),
  };
}

/** The target of an entry cut in its cluster and its object (a target without a cluster is an account, a token, an access). */
export function splitTarget(target: string | undefined, known?: (cluster: string) => boolean): { cluster: string; object: string } {
  const t = target ?? '';
  const cut = t.indexOf('/');
  if (cut <= 0) return { cluster: '', object: t };
  const cluster = t.slice(0, cut);
  return known && !known(cluster) ? { cluster: '', object: t } : { cluster, object: t.slice(cut + 1) };
}

/** The object of a line: what a click on it keeps (`filter`, the name the server's `object` filter takes) and where its page is (none when it has no page). */
export interface ObjectRef {
  name: string;
  filter: string;
  path?: string;
  extra?: Record<string, string>;
}

// A capture follows a gesture within a minute: before it, the screen would not know a created object yet.
const AFTER = 60_000;

/**
 * The object a gesture is about, from its target without the cluster. A target that names several objects (a list of topics, a
 * journal entry, a principal) has none: the line says it as text. It is navigation, not a classification: the family comes from the server.
 */
export function objectOf(e: AuditEntry, target: string, base: string, now = Date.now()): ObjectRef | undefined {
  if (!target || !base) return undefined;
  const d = (e.details && typeof e.details === 'object' ? e.details : {}) as Record<string, unknown>;
  const one = !/[,:]/.test(target) || e.family === 'connect';
  if (!one) return undefined;
  // The screen of the object as it stood just after the gesture: it may have been deleted since. A gesture made just now: the present, not a date ahead.
  const then = e.ts + AFTER < now ? { at: String(e.ts + AFTER) } : undefined;
  switch (e.family) {
    case 'topics': {
      if (d.kind === 'group') return { name: target, filter: target, path: groupPath(base, target), extra: then };
      const topic = target.split('/')[0];
      return { name: topic, filter: topic, path: /\.delete$/.test(e.action) ? undefined : topicPath(base, topic), extra: then };
    }
    case 'messages': {
      const topic = target.split('/')[0];
      return { name: topic, filter: topic, path: topicPath(base, topic), extra: then };
    }
    case 'groups':
      return { name: target, filter: target, path: /\.delete$/.test(e.action) ? undefined : groupPath(base, target), extra: then };
    case 'connect': {
      const [connect, connector] = target.split('/');
      return { name: target, filter: target, path: connector ? `${base}/connect` : undefined, extra: connector ? { connect, connector } : undefined };
    }
    case 'schemas':
      return { name: target, filter: target.split('#')[0] };
  }
  return undefined;
}

export interface Way {
  via: 'ui' | 'assistant' | 'platform';
  platform?: string;
  token?: string;
  /** What the details say of the door of an assistant: "mcp" or "panel". */
  door?: string;
}

/** The way an entry reached Koncierge, as its details say it: a platform access, a token or the assistant, or the screen. */
export function wayOf(e: AuditEntry): Way {
  const d = (e.details && typeof e.details === 'object' ? e.details : {}) as Record<string, unknown>;
  const str = (v: unknown) => (typeof v === 'string' && v ? v : undefined);
  if (str(d.platform)) return { via: 'platform', platform: str(d.platform), token: str(d.token), door: str(d.via) };
  if (str(d.token) || e.action === 'assistant.tool' || ['assistant', 'mcp', 'panel'].includes(str(d.via) ?? '')) return { via: 'assistant', token: str(d.token), door: str(d.via) };
  return { via: 'ui' };
}

/** Who asked and who approved, when the entry says it. */
export function askedBy(e: AuditEntry): { requestedBy?: string; approvedBy?: string } {
  const d = (e.details && typeof e.details === 'object' ? e.details : {}) as Record<string, unknown>;
  const requested = typeof d.requested_by === 'string' && d.requested_by ? d.requested_by : undefined;
  if (!requested) return {};
  return e.action.startsWith('action.') ? { requestedBy: requested, approvedBy: e.actor } : { requestedBy: requested };
}

export interface Row {
  e: AuditEntry;
  /** The changes that the gesture explains, folded under it, when both are on the page. */
  seen?: AuditEntry[];
  /** The changes in a row that one job explains (replicas and limits), or changes of replicas that nobody known does on one cluster, folded into this line: it is the first of them. */
  series?: Series;
}

/** Consecutive changes of the page that say the same: replicas or limits of the same job of Koncierge, or replicas with none on the same cluster (outside Koncierge). */
export interface Series {
  /** `job:48` or `out:<cluster>`. */
  key: string;
  /** The changes, newest first as the page has them. */
  changes: AuditEntry[];
  job?: number;
  /** How many of them change replicas, and how many a limit. */
  replicas: number;
  limits: number;
  /** Distinct partitions of the changes of replicas, and the topics they belong to (those of the limits when there is none). */
  partitions: number;
  topics: string[];
}

export const isReplicas = (e: AuditEntry) => !!e.change_id && e.action === 'change.replicas_changed';

/** The lines of the page: a change that a loaded gesture explains is folded under it; the others stay lines. */
export function fold(items: AuditEntry[]): Row[] {
  items = items.filter((e) => !isMeta(e));
  const gestures = new Map<number, Row>();
  for (const e of items) if (!e.change_id) gestures.set(e.id, { e });
  const explained = explainedBy(items, gestures);
  for (const [id, changes] of explained) gestures.get(id)!.seen = changes;
  const out: Row[] = [];
  for (const e of items) {
    if (e.change_id && e.gesture && explained.has(e.gesture)) continue;
    out.push(e.change_id ? { e } : gestures.get(e.id)!);
  }
  return foldSeries(out);
}

/** A change of settings that a job explains: the limit it sets and takes off. */
const isLimit = (e: AuditEntry) => !!e.change_id && !!e.job && /^change\.(topic|broker)_config_changed$/.test(e.action);

/** The changes that follow one another and say the same fold into one line (the first), the others being kept to unfold: a job of a thousand partitions does not drown the page. */
function foldSeries(rows: Row[]): Row[] {
  const out: Row[] = [];
  let run: Row[] = [];
  const keyOf = (r: Row) => (r.e.job ? `job:${r.e.job}` : `out:${splitTarget(r.e.target).cluster}`);
  const flush = () => {
    if (run.length >= 2) {
      const object = (r: Row) => splitTarget(r.e.target).object;
      const subjects = run.filter((r) => isReplicas(r.e)).map(object);
      const named = subjects.length ? subjects : run.map(object);
      const topics = [...new Set(named.map((o) => o.slice(0, Math.max(0, o.lastIndexOf('/'))) || o))];
      out.push({ e: run[0].e, series: { key: keyOf(run[0]), changes: run.map((r) => r.e), job: run[0].e.job, replicas: subjects.length, limits: run.length - subjects.length, partitions: new Set(subjects).size, topics } });
    } else out.push(...run);
    run = [];
  };
  for (const r of rows) {
    if (!(isReplicas(r.e) || isLimit(r.e)) || r.seen) {
      flush();
      out.push(r);
    } else {
      if (run.length && keyOf(run[0]) !== keyOf(r)) flush();
      run.push(r);
    }
  }
  flush();
  return out;
}

/** The kinds of gesture whose effect the collection sees (a change comes after them): a line says "not seen yet" while it waits. */
const SEEN_AFTER = ['action.topic.create', 'action.topic.delete', 'action.topic.config', 'action.topic.partitions', 'action.offsets.reset', 'action.offsets.align', 'action.offsets.restore', 'action.offsets.transfer', 'action.offsets.delete', 'action.acl.create', 'action.acl.delete'];
export const awaitsChange = (e: AuditEntry) => SEEN_AFTER.includes(e.action);

/** The cursors of the next page: the last gesture and the last change received, each independent of the other. */
export function cursorsOf(items: AuditEntry[]): { before?: number; cbefore?: string } {
  let before: number | undefined;
  let cbefore: string | undefined;
  for (const e of items) {
    if (isMeta(e)) continue;
    if (e.change_id) cbefore = e.cursor;
    else before = e.id;
  }
  return { before, cbefore };
}

/** The element that says a search stopped on its budget (never a line). */
export const SCAN_STOPPED = 'scan.stopped';
/** The element that names the clusters whose changes could not be read (never a line). */
export const SCAN_MISSING = 'scan.missing';
/** What the server says about a page, in the list but not a line of it. */
export const isMeta = (e: AuditEntry) => e.action === SCAN_STOPPED || e.action === SCAN_MISSING;
/** The entries of a page that are lines. */
export const linesOf = (items: AuditEntry[]) => items.filter((e) => !isMeta(e));
/** The clusters whose history could not be read, as the page says it. */
export function missingOf(items: AuditEntry[]): string[] {
  const m = items.find((e) => e.action === SCAN_MISSING);
  const d = (m?.details ?? {}) as { clusters?: unknown };
  return Array.isArray(d.clusters) ? d.clusters.filter((c): c is string => typeof c === 'string') : [];
}
export interface Stopped {
  before: number;
  cbefore?: string;
  scannedTo: number;
}
export function stopOf(items: AuditEntry[]): Stopped | undefined {
  const s = items.find((e) => e.action === SCAN_STOPPED);
  if (!s) return undefined;
  const d = (s.details ?? {}) as { before?: number; cbefore?: string; scanned_to?: number };
  return { before: d.before ?? 0, cbefore: d.cbefore, scannedTo: d.scanned_to ?? s.ts };
}

/** The words key of a route that Koncierge refused: its pattern without method, version, cluster and parameters (`POST /api/v1/clusters/{id}/actions/execute` gives `actions.execute`). */
export function deniedRouteKey(route: string): string {
  const path = route.replace(/^[A-Z]+\s+/, '').replace(/^\/api\/v1\//, '').replace(/^clusters\/\{[^}]*\}\//, '');
  return path
    .split('/')
    .filter((seg) => seg && !seg.startsWith('{'))
    .join('.');
}

/** What an entry `auth.denied` holds (written by the server): the route refused, the role it asks, the role of the person, the refusals kept quiet since the previous line. */
export interface DeniedDetails {
  route?: string;
  need?: string;
  have?: string;
  more?: number;
  reason?: string;
  ip?: string;
  unwritten?: number;
}

/** The code of a refusal by Kafka that an error carries (`TOPIC_AUTHORIZATION_FAILED`). */
export function kafkaDeniedCode(error: unknown): string | undefined {
  return typeof error === 'string' ? /\b([A-Z]+_AUTHORIZATION_FAILED)\b/.exec(error)?.[1] : undefined;
}

/** The bounds a click on the column that starts at `start` keeps: the column, cut to the period the summary counted. */
export function columnBounds(s: AuditSummary, start: number, end = start + s.width): { from: number; to: number } {
  return { from: Math.max(start, s.from), to: Math.min(end - 1, s.to) };
}

/** The columns of the strip of time, empty ones included: from the column of `from` to the one of `to`, at the width the server counted. */
export function slotsOf(s: AuditSummary): { start: number; end: number; total: number; natures: Record<string, number> }[] {
  const by = new Map(s.columns.map((c) => [c.start, c]));
  const out: { start: number; end: number; total: number; natures: Record<string, number> }[] = [];
  if (s.width <= 0) return out;
  // By zone name the server gives every column, and a column ends where the next starts (a day is 23 or 25 hours).
  if (s.zone) return s.columns.slice(0, 800).map((c, i, all) => ({ start: c.start, end: all[i + 1]?.start ?? c.start + s.width, total: c.total, natures: c.natures }));
  const off = s.offset ?? 0;
  for (let start = Math.floor((s.from + off) / s.width) * s.width - off; start <= s.to && out.length < 800; start += s.width) {
    const c = by.get(start);
    out.push({ start, end: start + s.width, total: c?.total ?? 0, natures: c?.natures ?? {} });
  }
  return out;
}

/** The bars "Qui": the authors counted, what is left of the entries that have one, then the changes that the collection saw (no author). */
export function whoOf(s: AuditSummary): { name: string; count: number; kind: 'actor' | 'others' | 'seen' }[] {
  const seen = s.natures.change ?? 0;
  const listed = s.actors.reduce((n, a) => n + a.count, 0);
  const others = s.total - seen - listed;
  const out: { name: string; count: number; kind: 'actor' | 'others' | 'seen' }[] = s.actors.map((a) => ({ ...a, kind: 'actor' as const }));
  if (others > 0) out.push({ name: '', count: others, kind: 'others' });
  if (seen > 0) out.push({ name: '', count: seen, kind: 'seen' });
  return out;
}

/** The retention of the journal, as the summary says it: the days of the gestures, and the clusters grouped by the days they keep their changes. */
export function retentionOf(s: AuditSummary): { days: number; oldest?: number; parts: { days: number; clusters: string[] }[]; down: { cluster: string; last?: number }[] } {
  const parts: { days: number; clusters: string[] }[] = [];
  const down: { cluster: string; last?: number }[] = [];
  for (const c of s.retention.changes) {
    if (!c.reachable) down.push({ cluster: c.cluster, last: c.last_capture });
    const p = parts.find((x) => x.days === c.days);
    if (p) p.clusters.push(c.cluster);
    else parts.push({ days: c.days, clusters: [c.cluster] });
  }
  parts.sort((a, b) => b.days - a.days);
  return { days: s.retention.gestures.days, oldest: s.retention.gestures.oldest, parts, down };
}

/** The pages of the journal for an export, by its two cursors. A page that stopped on its budget is not the last: the export goes on
 *  from the cursors of its stop until the journal really ends. `stuck` is said when the cursors no longer move. */
export function auditPages(read: (q: AuditQuery, s: AbortSignal) => Promise<AuditEntry[]>, query: () => AuditQuery, limit: number, stuck: () => string) {
  return async (cursor: { before?: number; cbefore?: string }, signal: AbortSignal) => {
    const page = await read({ ...query(), limit, ...cursor }, signal);
    const r = linesOf(page);
    const items = r.map((e) => ({ id: e.change_id ?? e.id, ts: e.ts, actor: e.actor, action: e.action, target: e.target, details: e.details }));
    const stopped = stopOf(page);
    let next: { before?: number; cbefore?: string } | undefined;
    if (stopped) next = { before: stopped.before || undefined, cbefore: stopped.cbefore };
    else if (r.length >= limit) {
      // Each stream goes on from the last line it gave; a page without one of them keeps the cursor it had.
      const got = cursorsOf(r);
      next = { before: got.before ?? cursor.before, cbefore: got.cbefore ?? cursor.cbefore };
    }
    if (next && next.before === cursor.before && next.cbefore === cursor.cbefore) throw new Error(stuck());
    return { items, next };
  };
}

/** What a folded line counts: each kind of change it holds, the one it has none of left out. */
export function foldCount({ replicas, limits }: Pick<Series, 'replicas' | 'limits'>, tn: (key: 'audit.fold.changes' | 'audit.fold.limits' | 'audit.fold.replicasPart' | 'audit.fold.limitsPart', n: number, vars?: Record<string, string>) => string): string {
  if (!limits) return tn('audit.fold.changes', replicas);
  if (!replicas) return tn('audit.fold.limits', limits);
  return tn('audit.fold.limitsPart', limits, { replicas: tn('audit.fold.replicasPart', replicas) });
}
