// The address of the alerts going on and of their history, and what it keeps of the list. Pure.
import type { AlertEpisode, FollowedAlert } from '../../lib/api/alerts';
import type { AlertObject, AlertSev } from '../../lib/alerts';
import { objectOfAlert } from '../../lib/alertKinds.ts';
import { aboutAny, onParam, parseOn, type On } from '../../lib/alertsOn.ts';

export type AlertStatus = 'all' | 'not_seen' | 'seen' | 'taken' | 'untaken';

export interface Address {
  view: 'now' | 'history';
  /** The table, else the drawing. */
  table: boolean;
  /** The episode chosen: only this one is noted as seen. */
  alert?: number;
  sev?: AlertSev;
  obj?: AlertObject;
  /** Of the alerts going on only. */
  status: AlertStatus;
  q: string;
  /** The object whose alerts are asked for, alone: a link of its page. */
  on?: On[];
  /** Of the history only: since 18:00 or since the visit before, else free bounds (ms), else the period of the frieze. */
  since?: 'yesterday' | 'visit';
  range?: { from: number; to: number };
}

const oneOf = <T extends string>(values: readonly T[], v: string | null): T | undefined => values.find((x) => x === v);

/** A positive number of the address, `undefined` for anything else. */
function num(v: string | null): number | undefined {
  const n = Number(v);
  return v && Number.isFinite(n) && n > 0 ? n : undefined;
}

export function readAddress(query: URLSearchParams): Address {
  const history = query.get('view') === 'history';
  const out: Address = {
    view: history ? 'history' : 'now',
    table: query.get('as') === 'table',
    status: (!history && oneOf<AlertStatus>(['not_seen', 'seen', 'taken', 'untaken'], query.get('status'))) || 'all',
    q: query.get('q')?.trim() ?? '',
  };
  const alert = num(query.get('a'));
  const sev = oneOf<AlertSev>(['severe', 'watch'], query.get('sev'));
  const obj = oneOf<AlertObject>(['topic', 'group', 'broker'], query.get('obj'));
  if (alert) out.alert = alert;
  if (sev) out.sev = sev;
  if (obj) out.obj = obj;
  const on = parseOn(query.get('on'));
  if (on.length) out.on = on;
  if (history) {
    const since = oneOf(['yesterday', 'visit'] as const, query.get('since'));
    const [from, to] = [num(query.get('from')), num(query.get('to'))];
    if (since) out.since = since;
    else if (from && to && from < to) out.range = { from, to };
  }
  return out;
}

/** The silence that the address asks to prepare (`silence=cluster`): the form opens filled, nothing is posted. */
export function silenceAsked(query: URLSearchParams): { minutes?: number; reason: string; object?: string } | null {
  if (query.get('silence') !== 'cluster') return null;
  const minutes = num(query.get('minutes'));
  const reason = query.get('reason') ?? '';
  const object = query.get('object');
  return { reason, ...(minutes && Number.isInteger(minutes) ? { minutes } : {}), ...(object ? { object } : {}) };
}

/** What to change in the address of a former link, `null` when nothing is to change: silences are no longer on the rules. */
export const translate = (query: URLSearchParams): Record<string, null> | null => (query.get('view') === 'rules' && query.has('silence') ? { view: null } : null);

const episodeOf = (x: FollowedAlert | AlertEpisode): number | undefined => ('ref' in x ? x.id : 'since' in x ? x.episode?.id : undefined);

/** Whether the search finds the alert: its objects, its subject, the words of the caller (the name of a rule), or `a-<n>` exactly. */
export function found(q: string, x: FollowedAlert | AlertEpisode, words: string[] = []): boolean {
  const wanted = q.trim().toLowerCase();
  if (!wanted) return true;
  if (/^a-\d+$/.test(wanted)) return wanted === `a-${episodeOf(x)}`;
  return [x.subject, x.object?.name, ...(x.items ?? []), ...words].some((v) => v?.toLowerCase().includes(wanted));
}

/** Nobody answers for it: it has lasted and is still there, not taken, neither silenced nor expected. */
const untaken = (a: FollowedAlert) => !!a.episode && !a.gone && !a.episode.taken && !a.silenced && !a.expected;

/** Whether the list of the address keeps the alert; `objectOf` says what a kind is about (lib/alerts). */
export function shows(x: FollowedAlert | AlertEpisode, a: Address, objectOf: (kind: string) => AlertObject | undefined, words?: string[]): boolean {
  if (a.sev && (a.sev === 'severe') !== (x.severity === 'severe')) return false;
  // One whose type says nothing of its object (a silent agent, busy threads) is about what it lists, as its row says.
  if (a.obj && (objectOf(x.kind) ?? objectOfAlert(x)?.kind) !== a.obj) return false;
  if (a.on && !aboutAny(x, a.on)) return false;
  if (a.status !== 'all') {
    const alert = x as FollowedAlert;
    if (a.status === 'untaken' ? !untaken(alert) : (alert.episode && (alert.episode.status ?? 'not_seen')) !== a.status) return false;
  }
  return found(a.q, x, words);
}

/** The one object of an alert, as `on=` names it, and the words it is said by; none for the cluster or for several objects. */
export function onOf(object: { kind: string; name?: string; n?: number } | undefined): { on: string; name: string } | undefined {
  const kind = object?.kind === 'machine' ? 'host' : object?.kind;
  if (!object?.name || !kind || (object.n ?? 1) > 1) return undefined;
  const on = parseOn(onParam([{ kind: kind as On['kind'], name: object.name }]));
  return on.length ? { on: onParam(on), name: kind === 'broker' ? `broker ${object.name}` : object.name } : undefined;
}
