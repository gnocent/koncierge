// The verdict, the five figures and the pills of the Approvals screen. Pure: the words are given, no Svelte, no DOM, no clock. What the
// second reading did not check is never counted as sound.
import type { t as tType, tk as tkType } from '../../lib/i18n';
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { ApprovalCheck, ApprovalRequest, ApprovalStats } from '../../lib/api/actions';
import { count, hour, span } from '../../lib/groupSay.ts';
import type { Words } from '../topics/top.ts';
import { PILLS, type Choice, type Pill } from './address.ts';

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

/** The waiting requests, by what the caller can do with them; the first to expire first. */
export function waiting(requests: ApprovalRequest[]): { todo: ApprovalRequest[]; mine: ApprovalRequest[]; notmine: ApprovalRequest[] } {
  const open = requests.filter((r) => r.state === 'pending').sort((a, b) => a.expires - b.expires);
  return {
    todo: open.filter((r) => r.can_decide),
    mine: open.filter((r) => !r.can_decide && r.cannot === 'own'),
    notmine: open.filter((r) => !r.can_decide && r.cannot !== 'own'),
  };
}

/** The pills shown: none at zero, except the one chosen. `counts` is what the server says of the states that do not wait. */
export function pills(requests: ApprovalRequest[], counts: Record<string, number>, chosen: Choice, partial = false): { id: Pill; n: number; least?: true }[] {
  const w = waiting(requests);
  return PILLS.map((id) => {
    const open = id === 'todo' || id === 'mine' || id === 'notmine';
    return { id, n: open ? w[id].length : (counts[id] ?? 0), ...(open && partial ? { least: true as const } : {}) };
  })
    .filter((p) => p.n > 0 || p.id === chosen);
}

export interface Input {
  /** The waiting requests, and the others that are read. */
  requests: ApprovalRequest[];
  counts: Record<string, number>;
  stats?: ApprovalStats;
  /** How the waiting requests stand now; one with no entry was not read again. */
  checks: Record<number, ApprovalCheck | undefined>;
  /** When the list was read, the source being silent since. */
  stale?: number;
  /** Not all the waiting requests were read: their numbers are floors, and no deadline is the first. */
  partial?: boolean;
  now: number;
  words: Words;
}

export function topline({ requests, stats, checks, stale, partial, now, words }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const { todo, mine, notmine } = waiting(requests);
  const tile = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `approvals-figure-${id}`, valeur, libelle, ...more });
  const floor = (n: number) => (partial ? `≥ ${count(n)}` : count(n));
  const counted = (id: string, n: number, more: Partial<TopItem> = {}, say = floor) => (n ? [tile(id, say(n), tn(`aps.fig.${id as 'unread'}`, n), more)] : []);
  // The figure names what it counts, the line under it says what that means.
  const named = (id: 'destructive' | 'blocked' | 'mine' | 'failed', n: number, more: Partial<TopItem> = {}, say = floor) =>
    n ? [tile(id, tn(`aps.fig.${id}.value`, n, { n: say(n), days: stats?.days ?? 7 }), tn(`aps.fig.${id}`, n), more)] : [];

  const verdict = (): Verdict => {
    const n = todo.length;
    const name = () => (!partial ? tn('aps.top.todo', n) : n ? tn('aps.top.atleast', n, { n: count(n) }) : t('aps.top.partial'));
    if (stale !== undefined) return { niveau: 'warn', nom: name(), texte: t('aps.top.stale', { time: hour(stale / 1000) }) };
    if (partial) return { niveau: 'warn', nom: name(), texte: t('aps.top.partial.why') };
    if (!n) return { niveau: 'ok', nom: t('aps.top.nothing'), texte: t(mine.length + notmine.length ? 'aps.top.nothing.others' : 'aps.top.nothing.none') };
    const left = todo[0].expires - now;
    return { niveau: left < 3_600_000 ? 'bad' : 'warn', nom: tn('aps.top.todo', n), texte: t('aps.top.first', { d: span(Math.max(0, left) / 1000) }) };
  };

  const blocked = todo.filter((r) => checks[r.id] === 'blocked').length;
  const unread = todo.filter((r) => checks[r.id] === undefined).length;
  // Over the same days as the decisions beside it: a failure older than the window colours nothing.
  const failed = stats?.failed ?? 0;
  const items = [
    ...named('destructive', todo.filter((r) => r.destructive).length),
    ...named('blocked', blocked, { niveau: 'bad' }),
    ...counted('unread', unread, { niveau: 'warn' }),
    ...named('mine', mine.length),
    ...counted('notmine', notmine.length),
    ...(stats?.decided ? [tile('decided', tn('aps.fig.decided.value', stats.decided, { n: count(stats.decided), days: stats.days }), stats.median_ms === undefined ? '' : t('aps.fig.median', { d: span(stats.median_ms / 1000) }))] : []),
    ...named('failed', failed, { niveau: 'bad' }, count),
  ].slice(0, 5);
  return { verdict: verdict(), items };
}

/** The waiting request with the earliest deadline that the caller may decide: the one the head of the screen opens. */
export const nextToDecide = (all: ApprovalRequest[] | null): ApprovalRequest | undefined => waiting(all ?? []).todo[0];

/** The oldest waiting request of the caller. */
export const oldestOfMine = (all: ApprovalRequest[] | null, me?: string): ApprovalRequest | undefined =>
  me ? (all ?? []).filter((r) => r.state === 'pending' && r.author === me).sort((a, b) => a.created - b.created)[0] : undefined;

/** What the cluster submits to a second operator, said with the labels of the families. */
export function familiesSaid(families: string[], t: typeof tType, tk: typeof tkType, lang: string): string {
  if (families.includes('all')) return t('approval.empty.families.all');
  const words = families.map((f) => (f === 'destructive' ? t('approval.empty.families.destructive') : tk(`approval.family.${f}`, {}, f)));
  return t('approval.empty.families', { families: new Intl.ListFormat(lang, { type: 'conjunction' }).format(words) });
}
