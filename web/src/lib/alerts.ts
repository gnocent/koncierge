// The page of the alerts: what is worked out from what the API serves, with nothing to draw. Pure, so that it is tested
// outside the browser.
import { ApiError, type AlertEpisode, type AlertLinked, type EpisodeStatus, type FollowedAlert } from './api';

/** The episodes of the alerts linked to a root that nobody has taken: what the button and the count of the card both go by. */
export const untakenLinked = (linked: AlertLinked[] | undefined): number[] => (linked ?? []).filter((l) => !l.taken && l.episode).map((l) => l.episode as number);
import { t, tk, type Key } from './i18n';

/** The filters of the alerts going on: all of them, or those at one status. */
export type AlertFilter = 'all' | 'not_seen' | 'seen' | 'taken';

/** An alert is a problem that lasted the minimal duration: the others have no episode and are not counted. */
export const hasEpisode = (a: FollowedAlert): boolean => !!a.episode;

export const statusOf = (a: FollowedAlert): EpisodeStatus => a.episode?.status ?? 'not_seen';

const SEVERITY: Record<string, number> = { severe: 0, warn: 1, info: 2 };
const STATUS: Record<EpisodeStatus, number> = { not_seen: 0, seen: 1, taken: 2, closed: 3 };

/**
 * What goes first: the alerts nobody has seen, then those seen and not taken, then those taken; the worst severity first
 * in each level, then the oldest. A problem that has not lasted yet is not an alert: it comes last.
 */
export function orderAlerts(list: FollowedAlert[]): FollowedAlert[] {
  // The alert that says Koncierge cannot store its history comes first, whatever its status.
  const key = (a: FollowedAlert) => [a.kind === 'storage_failed' ? -1 : hasEpisode(a) ? STATUS[statusOf(a)] : 9, SEVERITY[a.severity] ?? 3, a.since];
  return [...list].sort((x, y) => {
    const a = key(x);
    const b = key(y);
    for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return a[i] - b[i];
    return x.id < y.id ? -1 : 1;
  });
}

export interface AlertCounts {
  running: number;
  severe: number;
  notSeen: number;
  seen: number;
  taken: number;
}

/** The counters of the band: the alerts that lasted (the others are not alerts yet). */
export function countAlerts(list: FollowedAlert[]): AlertCounts {
  const c: AlertCounts = { running: 0, severe: 0, notSeen: 0, seen: 0, taken: 0 };
  for (const a of list) {
    if (!hasEpisode(a)) continue;
    c.running++;
    if (a.severity === 'severe') c.severe++;
    const s = statusOf(a);
    if (s === 'not_seen') c.notSeen++;
    else if (s === 'seen') c.seen++;
    else if (s === 'taken') c.taken++;
  }
  return c;
}

/** Whether an alert goes through a filter; a problem that has not lasted is only in "all". */
export function matchesFilter(a: FollowedAlert, f: AlertFilter): boolean {
  if (f === 'all') return true;
  return hasEpisode(a) && statusOf(a) === f;
}

/** The groups of the filter line: the parameter of the address of each is its id, and one option at a time (as for the topics). */
export type AlertSev = 'severe' | 'watch';
export type AlertObject = 'topic' | 'group' | 'broker';
export interface AlertFilters {
  status: AlertFilter;
  sev?: AlertSev;
  obj?: AlertObject;
}
export const ALERT_SEVS: AlertSev[] = ['severe', 'watch'];
export const ALERT_OBJECTS: AlertObject[] = ['topic', 'group', 'broker'];

const OF_BROKER = new Set(['rack_lost', 'machine_lost', 'broker_lost', 'broker_mute', 'disk_full', 'disk_imbalance', 'log_dir_offline', 'leaders_not_preferred']);
const OF_GROUP = new Set(['stopped_with_lag', 'growing_lag', 'retention_risk', 'group_no_position']);
const OF_TOPIC = new Set(['partitions_offline', 'under_min_isr', 'replicas_out_of_isr', 'reassignment', 'exposed_broker', 'exposed_machine', 'exposed_rack', 'no_reader', 'move_paused', 'replay_paused']);

/** What an alert is about, by its type; an alert about the cluster itself (the collection, the storage) is about none of the three. */
export const objectOf = (kind: string): AlertObject | undefined => (OF_BROKER.has(kind) ? 'broker' : OF_GROUP.has(kind) ? 'group' : OF_TOPIC.has(kind) ? 'topic' : undefined);

/** Whether an alert goes through the three filters at once (the list is read whole, the filtering is local). */
export function matchesFilters(a: FollowedAlert, f: AlertFilters): boolean {
  if (!matchesFilter(a, f.status)) return false;
  if (f.sev && (f.sev === 'severe') !== (a.severity === 'severe')) return false;
  if (f.obj && objectOf(a.kind) !== f.obj) return false;
  return true;
}

/** The change of the address when the active options (`group:option`) go from `prev` to `next`: one value per group, the last one added wins. */
export function alertFilterPatch(prev: string[], next: string[]): Record<string, string | null> {
  const patch: Record<string, string | null> = {};
  const split = (k: string): [string, string] => [k.slice(0, k.indexOf(':')), k.slice(k.indexOf(':') + 1)];
  for (const k of prev) if (!next.includes(k)) patch[split(k)[0]] = null;
  for (const k of next) if (!prev.includes(k)) patch[split(k)[0]] = split(k)[1];
  return patch;
}

/** The columns of the table of the alerts that go on. */
export type AlertColumn = 'severity' | 'object' | 'since' | 'taken' | 'channels';

/** The channels that told an alert (the ones that failed too, marked), the same list the card gives. */
export const toldChannels = (a: FollowedAlert): { channel: string; ok: boolean }[] =>
  (a.episode?.deliveries ?? []).filter((d) => d.first || d.error).map((d) => ({ channel: d.channel, ok: !!d.first }));

/** The alerts sorted on a column (`dir` 1 up, -1 down); equal ones keep the order of `orderAlerts`. */
export function sortAlerts(list: FollowedAlert[], col: AlertColumn, dir: 1 | -1): FollowedAlert[] {
  const key = (a: FollowedAlert): number | string => {
    switch (col) {
      case 'severity':
        return SEVERITY[a.severity] ?? 3;
      case 'object':
        return (a.subject || a.items?.[0] || '').toLowerCase();
      case 'since':
        return a.since;
      case 'taken':
        return a.episode?.taken?.by.toLowerCase() ?? '\uffff';
      case 'channels':
        return toldChannels(a).length;
    }
  };
  return orderAlerts(list)
    .map((a, i) => ({ a, i, k: key(a) }))
    .sort((x, y) => (x.k < y.k ? -dir : x.k > y.k ? dir : x.i - y.i))
    .map((x) => x.a);
}

/** Where an alert is going: it shows more than what was told, or less than at its worst, or the same. */
export type Trend = 'worse' | 'stable' | 'easing';

/**
 * A word drawn from what the engine knows, with no slope and no hour of return (v30): "worse" when the alert shows more than
 * what was said, "easing" when the problem is no longer seen or counts fewer objects than at its worst, else "stable".
 */
export function trendOf(a: FollowedAlert): Trend {
  if (a.gone) return 'easing';
  if (a.worse) return 'worse';
  const peak = a.episode?.total_peak ?? a.total;
  return a.total < peak ? 'easing' : 'stable';
}

/** A long name cut in its middle, so that both ends stay readable: `orders.very-lo…ing.v2`. */
export function cutMiddle(name: string, max = 30): string {
  const chars = [...name];
  if (chars.length <= max) return name;
  const head = Math.ceil((max - 1) / 2);
  const tail = max - 1 - head;
  return `${chars.slice(0, head).join('')}…${chars.slice(chars.length - tail).join('')}`;
}

/** The address that opens an alert: the public one when it is set, else the one of the page we are on. */
export function alertAddress(publicUrl: string, origin: string, cluster: string, episode: number): string {
  return `${publicUrl || origin}/c/${encodeURIComponent(cluster)}/alerts?a=${episode}`;
}

/** Whether a channel hears an alert of this severity, given the least severity it is set to. */
export function hears(min: string, severity: string): boolean {
  const rank: Record<string, number> = { severe: 0, warn: 1, info: 2 };
  return (rank[severity] ?? 2) <= (rank[min] ?? 2);
}

/** An episode read from the history as the card of an alert, for one that closed: its address still opens it. */
export function episodeAsAlert(ep: AlertEpisode): FollowedAlert {
  return {
    cluster: ep.cluster,
    id: ep.alert,
    kind: ep.kind,
    severity: ep.severity,
    subject: ep.subject,
    items: ep.items,
    total: ep.total,
    since: ep.opened,
    notified: ep.notified || undefined,
    gone: ep.closed || undefined,
    diagnosis: ep.diagnosis,
    comment: ep.comment,
    episode: ep,
  };
}

/** One line of the course of an episode. */
export interface Step {
  at: number;
  kind: 'opened' | 'told' | 'seen' | 'taken' | 'closed';
  who?: string;
  note?: string;
  channels?: string[];
}

/** The course of an episode, in time order: opened, told, seen, taken, closed. */
export function courseOf(ep: AlertEpisode): Step[] {
  const out: Step[] = [{ at: ep.opened, kind: 'opened' }];
  const told = ep.deliveries.filter((d) => d.first > 0);
  if (told.length) out.push({ at: Math.min(...told.map((d) => d.first)), kind: 'told', channels: told.map((d) => d.channel) });
  for (const s of ep.seen) out.push({ at: s.at, kind: 'seen', who: s.user });
  if (ep.taken) out.push({ at: ep.taken.at, kind: 'taken', who: ep.taken.by, note: ep.taken.note });
  if (ep.closed) out.push({ at: ep.closed, kind: 'closed' });
  return out.sort((a, b) => a.at - b.at);
}

/** A channel as the page names it: webhook, mail, or the one of a team. */
export function channelLabel(ch: string): string {
  if (ch === 'webhook' || ch === 'mail') return t(`al.ch.${ch}` as Key);
  const m = /^team:(.+):(webhook|mail)$/.exec(ch);
  return m ? t('al.ch.team', { team: m[1], kind: t(`al.ch.${m[2]}` as Key) }) : ch;
}

/** The visits of a person to the page of the alerts of a cluster: this one, and the one before it. */
export interface Visits {
  visit: number;
  previous: number;
}

/** A visit less than this long after the last one prolongs it: it is the same visit. */
export const VISIT_SPAN = 30 * 60_000;

/** The visits after one more at `now`: a visit within 30 minutes of the last prolongs it, else it becomes the previous one. */
export function nextVisit(stored: Visits | null, now: number): Visits {
  if (!stored || !stored.visit) return { visit: now, previous: 0 };
  if (now - stored.visit < VISIT_SPAN) return { visit: now, previous: stored.previous };
  return { visit: now, previous: stored.visit };
}

/** The periods of the history, as blocks. */
export type PeriodId = 'visit' | 'yesterday' | '24h' | '7d' | 'custom';

const DAY = 86_400_000;

/**
 * The last 18:00 before `now` in the zone of the screen (`utc`: UTC, else the clock of the browser): "since 18:00 yesterday"
 * when it is read in the morning, since 18:00 today when it is read in the evening.
 */
export function lastSixPm(now: number, utc: boolean): number {
  const d = new Date(now);
  const at = utc ? Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate(), 18) : new Date(d.getFullYear(), d.getMonth(), d.getDate(), 18).getTime();
  return at <= now ? at : utc ? at - DAY : new Date(d.getFullYear(), d.getMonth(), d.getDate() - 1, 18).getTime();
}

/** Whether the last 18:00 is yesterday's, read in the morning: the block says "since 18:00 yesterday", else "since 18:00". */
export function sixPmIsYesterday(now: number, utc: boolean): boolean {
  const [a, b] = [new Date(lastSixPm(now, utc)), new Date(now)];
  return utc ? a.getUTCDate() !== b.getUTCDate() : a.getDate() !== b.getDate();
}

/** The range of a period: from the previous visit (the first visit reads 24 h), 18:00, 24 h, 7 days, or the range typed. */
export function periodRange(id: PeriodId, now: number, previous: number, utc: boolean, custom?: { from: number; to: number }): { from: number; to: number } {
  switch (id) {
    case 'visit':
      return { from: previous || now - DAY, to: now };
    case 'yesterday':
      return { from: lastSixPm(now, utc), to: now };
    case '24h':
      return { from: now - DAY, to: now };
    case '7d':
      return { from: now - 7 * DAY, to: now };
    default:
      return custom ?? { from: now - DAY, to: now };
  }
}

/** The episodes of the history grouped by object (the first object, else the subject, else the kind), the worst severity and the latest first. */
export function groupByObject(eps: AlertEpisode[]): { key: string; label: string; episodes: AlertEpisode[] }[] {
  const rank: Record<string, number> = { severe: 0, warn: 1, info: 2 };
  const groups = new Map<string, AlertEpisode[]>();
  for (const e of eps) {
    const key = e.subject || e.items?.[0] || e.kind;
    groups.set(key, [...(groups.get(key) ?? []), e]);
  }
  return [...groups.entries()]
    .map(([key, episodes]) => ({ key, label: key, episodes: episodes.sort((a, b) => a.opened - b.opened) }))
    .sort((a, b) => Math.min(...a.episodes.map((e) => rank[e.severity] ?? 3)) - Math.min(...b.episodes.map((e) => rank[e.severity] ?? 3)) || b.episodes[b.episodes.length - 1].opened - a.episodes[a.episodes.length - 1].opened);
}

/** How an episode ended, for the table and the export: `cut` is a rule that was cut or removed while it rang (no message went out at the end). */
export type Outcome = 'open' | 'taken' | 'alone' | 'cut';

export const outcomeOf = (e: AlertEpisode): Outcome => (e.closed === 0 ? 'open' : e.closed_by === 'rule_cut' ? 'cut' : e.taken ? 'taken' : 'alone');

/** The columns of the table of the history, and the one it is sorted on. */
export type HistoryColumn = 'kind' | 'object' | 'opened' | 'outcome' | 'seen';

const OUTCOME_RANK: Record<Outcome, number> = { open: 0, taken: 1, alone: 2, cut: 3 };

/** The episodes sorted on a column, the latest first by default; `dir` -1 reverses. */
export function sortHistory(eps: AlertEpisode[], col: HistoryColumn, dir: 1 | -1): AlertEpisode[] {
  const key = (e: AlertEpisode): string | number => {
    switch (col) {
      case 'kind':
        return e.kind;
      case 'object':
        return e.subject || e.items?.[0] || '';
      case 'outcome':
        return OUTCOME_RANK[outcomeOf(e)];
      case 'seen':
        return e.seen.length;
      default:
        return e.opened;
    }
  };
  return [...eps].sort((a, b) => {
    const x = key(a);
    const y = key(b);
    const c = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y));
    return dir * (c || a.id - b.id);
  });
}

/** The lines of the export of the history: one for each episode, with the columns `id, cluster, kind, severity, subject, objects, opened, closed, outcome, seen_by, taken_by, note, link`. */
export function historyRows(eps: AlertEpisode[], publicUrl: string, origin: string) {
  return eps.map((e) => ({
    id: e.ref,
    cluster: e.cluster,
    kind: e.kind,
    severity: e.severity,
    subject: e.subject ?? '',
    objects: (e.items ?? []).join(' '),
    opened: e.opened,
    closed: e.closed || '',
    outcome: outcomeOf(e) === 'alone' ? 'cleared_by_itself' : outcomeOf(e) === 'cut' ? 'rule_cut' : outcomeOf(e),
    seen_by: e.seen.map((s) => s.user).join(' '),
    taken_by: e.taken?.by ?? '',
    note: e.taken?.note ?? '',
    link: alertAddress(publicUrl, origin, e.cluster, e.id),
  }));
}

/** Past this many alerts going on, the page groups them by type. */
export const COMPRESS_OVER = 8;

export interface KindGroup {
  kind: string;
  alerts: FollowedAlert[];
  /** The worst severity of the group. */
  worst: string;
  /** The episodes of the group that nobody has taken: what "take the N" takes. */
  untaken: number[];
}

/** The alerts grouped by type, the worst group first, then the biggest. */
export function groupByKind(list: FollowedAlert[]): KindGroup[] {
  const by = new Map<string, FollowedAlert[]>();
  for (const a of list) by.set(a.kind, [...(by.get(a.kind) ?? []), a]);
  return [...by.entries()]
    .map(([kind, alerts]) => ({
      kind,
      alerts,
      worst: alerts.reduce((w, a) => ((SEVERITY[a.severity] ?? 3) < (SEVERITY[w] ?? 3) ? a.severity : w), alerts[0].severity as string),
      untaken: alerts.flatMap((a) => (a.episode && !a.episode.taken ? [a.episode.id] : [])),
    }))
    .sort((x, y) => (SEVERITY[x.worst] ?? 3) - (SEVERITY[y.worst] ?? 3) || y.alerts.length - x.alerts.length || x.kind.localeCompare(y.kind));
}

/** A type is folded from this many alerts: folding one or two cards saves nothing, so they stay in view. */
export const FOLD_FROM = 3;
export const isFolded = (g: KindGroup): boolean => g.alerts.length >= FOLD_FROM;

/** Whether the page groups the alerts: past the threshold, and with at least one type folded. */
export const isCompressed = (shown: FollowedAlert[], groups: KindGroup[]): boolean => shown.length > COMPRESS_OVER && groups.some(isFolded);

/** Whether a write was refused for want of room: Koncierge cannot note a view or a taking, and says so. */
export const writeRefused = (e: unknown): boolean => typeof e === 'object' && e !== null && ((e as { code?: string }).code === 'storage_full' || (e as { status?: number }).status === 503);

/**
 * What an error says on this page: a sentence in the language of the screen, chosen by the code of the API. Neither
 * the English text of the server nor a bare code reaches the screen.
 */
export function alertError(e: unknown): string {
  if (!(e instanceof ApiError)) return t('al.err.network');
  const other = e.status === 403 ? t('al.err.forbidden') : e.status >= 500 ? t('al.err.server') : t('al.err.other');
  return tk(`al.err.${e.code}`, {}, other);
}

/** The same error with its sentence in the language of the screen, and its code and status kept (a poll reads them). */
export const alertFailure = (e: unknown): Error => (e instanceof ApiError ? new ApiError(e.status, e.code, alertError(e), e.body) : new Error(alertError(e)));
