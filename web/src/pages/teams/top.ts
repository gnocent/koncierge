// The verdict, the five figures, the pill, the advice and the object chosen of the Teams screen. Pure: the words are given. It reads
// `summary`, what nobody owns and the counts of the teams; a figure that is not known is a dash, never 0.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { TeamGroupFact, TeamOwnership, TeamsSummary } from '../../lib/api/flow';
import { clusterSilent } from '../../lib/collection.ts';
import { bytes, timeOfDay } from '../../lib/format.ts';
import { count, DASH, list, per, span } from '../../lib/groupSay.ts';
import { NOBODY, type Lu } from './address.ts';

export interface Words {
  t: (key: string, vars?: Record<string, string | number>) => string;
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
}

export interface Read {
  summary: TeamsSummary;
  none: TeamOwnership;
  /** The teams of the configuration. */
  teams: TeamOwnership[];
  groups?: TeamGroupFact[];
  /** What nobody owned a day before, when that reading is there. */
  before?: TeamsSummary | null;
  /** The time of the last reading, s, when the cluster no longer answers. */
  stale?: number;
  /** The page reads a past instant: « the day before » is not « yesterday ». */
  past?: boolean;
  words: Words;
}

// Not one delay among the groups: the collection has not read them yet, whatever the counts of the teams say.
const lagUnread = (teams: TeamOwnership[], groups: TeamGroupFact[] = []) =>
  teams.some((x) => x.lag_unknown) || (groups.length > 0 && groups.every((g) => g.age_s === undefined));

/** What no team owns: its topics, whatever their kind, and those with the groups. */
export const unowned = (s: TeamsSummary) => ({ topics: s.none_topics, all: s.none });

export function topline({ summary: s, none, teams, groups, before, stale, past, narrow, words }: Read & { narrow: boolean }): { verdict: Verdict; items: Indicateur[]; etat: { niveau: 'ok' | 'warn'; texte: string } } {
  const { t, tn } = words;
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<Indicateur> = {}): Indicateur => ({
    id, testid: `summary-${id}`, libelle, valeur: valeur ?? DASH, ...more,
    ...(valeur === null ? { indisponible: true, bulle: more.bulle ?? t('eq.top.unmeasured'), niveau: undefined } : {}),
  });
  const both = (topics: number, groups: number) => list([topics ? tn('eq.top.topics', topics, { n: count(topics) }) : '', groups ? tn('eq.top.groups', groups, { n: count(groups) }) : ''].filter(Boolean));

  const nobody = unowned(s);
  // Said only when the day before is read and the number moved.
  const gap = before && before.none !== nobody.all ? nobody.all - before.none : 0;
  const moved = gap ? t(gap > 0 ? (past ? 'eq.top.nobodyMorePast' : 'eq.top.nobodyMore') : past ? 'eq.top.nobodyLessPast' : 'eq.top.nobodyLess', { n: count(Math.abs(gap)) }) : '';
  const verdict: Verdict = stale !== undefined
    ? { niveau: 'warn', nom: t('eq.top.unreachable'), texte: t('eq.top.since', { time: timeOfDay(stale * 1000) }) }
    : nobody.all
      ? { niveau: 'warn', nom: t('eq.top.nobody', { n: count(nobody.all) }) + moved, texte: both(nobody.topics, s.none_groups) }
      : { niveau: 'ok', nom: t('eq.top.owned'), texte: both(s.topics, s.groups) };

  const etat = stale !== undefined ? { niveau: 'warn' as const, texte: t('eq.etat.stale') }
    : !teams.length ? { niveau: 'warn' as const, texte: t('eq.etat.noTeam') }
    : nobody.all ? { niveau: 'warn' as const, texte: t('eq.etat.none', { n: count(nobody.all) }) }
    : { niveau: 'ok' as const, texte: t('eq.etat.owned') };

  // A lag that is not known is not « none late ».
  const blind = !s.late_teams && lagUnread(teams, groups);
  const items = [
    tile('teams', tn('eq.top.teams', teams.length, { n: count(teams.length) }), s.no_channel ? t('eq.top.noChannel', { n: count(s.no_channel) }) : t('eq.top.allChannels')),
    blind
      ? tile('late', null, t('eq.top.lagUnknown'))
      : tile('late', s.late_teams ? tn('eq.top.teams', s.late_teams, { n: count(s.late_teams) }) : t('eq.top.none'), t(narrow ? 'eq.top.lateShort' : 'eq.top.late'), s.late_teams ? { niveau: 'bad' } : {}),
    tile('lent', tn('eq.top.teams', s.lent_teams, { n: count(s.lent_teams) }), tn('eq.top.lent', s.lent_teams)),
    s.principals === undefined || s.principals_attached === undefined
      ? tile('principals', null, t('eq.top.accountsUnknown'), { bulle: t('eq.top.accountsWhy') })
      : tile('principals', tn('eq.top.accounts', s.principals_attached, { n: count(s.principals_attached) }),
          s.principals_attached < s.principals ? t('eq.top.attachedOf', { n: count(s.principals) }) : t('eq.top.allAttached')),
    tile('rate', s.rate === undefined ? null : t('eq.top.rate', { v: per(s.rate) }), s.bytes === undefined ? t('eq.top.written') : t('eq.top.writtenKept', { size: bytes(s.bytes) }),
      s.rate_partial || s.bytes_partial ? { bulle: t('eq.top.partial') } : {}),
  ];
  return { verdict, items, etat };
}

/** The time of the reading, s, when it is no longer the present: the call failed, or a source of the collection is silent
    (the server then answers 200 with the last it holds). `cells` are those of the health of the cluster. */
export function staleSince(at: number | undefined, failed: boolean, cells: { source: string; state: string }[]): number | undefined {
  return at !== undefined && (failed || clusterSilent(cells)) ? at / 1000 : undefined;
}

/** None at a past date: there is nothing to do about it. */
/** `names` receives the group the sentence cites. */
export function advice({ summary: s, none, teams, groups, stale, past, open, words, names = [] }: Read & { past: boolean; open?: TeamOwnership; names?: string[] }): string | null {
  const { t, tn } = words;
  const cite = (name: string) => (names.push(name), name);
  if (past) return null;
  if (stale !== undefined) return t('eq.advice.unreachable');
  if (!teams.length) return t('eq.advice.create');
  if (open?.worst) return t('eq.advice.look', { group: cite(open.worst.group), age: span(open.worst.age_s) });
  const nobody = unowned(s).all;
  if (!nobody && (none.lag_unknown || lagUnread(teams, groups))) return t('eq.advice.unread');
  if (!nobody) return t(s.no_channel ? 'eq.advice.nothingOwned' : 'eq.advice.nothing');
  const w = none.worst;
  if (!w) return tn('eq.advice.give', nobody, { n: count(nobody) });
  return w.stopped ? t('eq.advice.giveStopped', { group: cite(w.group) }) : t('eq.advice.giveLate', { group: cite(w.group), age: span(w.age_s) });
}

/** The object of the address; without it, what nobody owns when there is some, else the first team. */
export function choose(lu: Lu | null, summary: TeamsSummary, teams: TeamOwnership[]): Lu | null {
  if (lu && (lu.kind !== 'team' || lu.name === NOBODY || teams.some((x) => x.name === lu.name))) return lu;
  if (summary.none) return { kind: 'team', name: NOBODY };
  return teams.length ? { kind: 'team', name: teams[0].name } : null;
}

/** The instant (seconds) a day before `at` (ms); undefined when the history of the cluster starts later: there is nothing to ask. */
export function dayBefore(at: number, historyFrom: number | undefined): number | undefined {
  const then = Math.floor(at / 1000) - 86400;
  return historyFrom !== undefined && historyFrom > then * 1000 ? undefined : then;
}
