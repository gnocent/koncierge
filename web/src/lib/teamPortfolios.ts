// The portfolios of the teams compared (EQ-1, view Portefeuilles): a row for each team, with what it owns drawn as bars against the biggest
// portfolio, and its written rate against the whole cluster. Pure: nothing read here, the page gives what `/teams` served.
import type { Teams } from './api/flow';
import { NO_TEAM } from './teamsFlow';

/** The names a row shows before « + N ». */
export const FIRST_TOPICS = 2;
export const FIRST_GROUPS = 1;

export interface PortfolioRow {
  /** The team's name; empty for what no team owns. */
  name: string;
  none: boolean;
  /** Its own channels: none is a warning for a team (nobody is told of its alerts). */
  channels: number;
  /** The names of its own channels (`webhook`, `mail`). */
  channelNames: string[];
  /** How many principals no ACL names; null when the ACLs are not readable (nothing is claimed). */
  withoutAcl: number | null;
  /** A team of the configuration with no channel of its own: nobody is told of its alerts. */
  noAlert: boolean;
  /** The first topics then the first group, and how many more the portfolio holds. */
  first: string[];
  more: number;
  topics: number;
  groups: number;
  principals: number;
  /** Each count over the biggest of the rows drawn, 0 to 1 (0 when none has any). */
  bars: { topics: number; groups: number; principals: number };
  /** msg/s written, null when the rates are not known; `share` is its part of what the whole cluster writes, 0 to 1 (null when unknown or nothing is written). */
  rate: number | null;
  share: number | null;
}

export interface Portfolios {
  rows: PortfolioRow[];
  /** What the whole cluster writes, the teams then what no team owns; null when the rates are not known. */
  total: number | null;
}

const ratio = (n: number, max: number) => (max > 0 ? n / max : 0);

/** The rows: the teams in the order of the configuration, then what no team owns when it owns something. `team` narrows to one (`-`: none). */
export function teamPortfolios(teams: Teams, team?: string): Portfolios {
  const all = [...(teams.items ?? []), teams.none];
  const known = all.every((o) => o.rate !== undefined);
  const total = known ? all.reduce((s, o) => s + (o.rate ?? 0), 0) : null;
  const wanted = team === undefined ? undefined : team === NO_TEAM ? '' : team;
  const kept = all.filter((o) => (wanted === undefined ? o.name !== '' || o.topics + o.groups + o.principals > 0 : o.name === wanted));
  const maxOf = (k: 'topics' | 'groups' | 'principals') => Math.max(0, ...kept.map((o) => o[k]));
  const [mt, mg, mp] = [maxOf('topics'), maxOf('groups'), maxOf('principals')];
  const rows = kept.map((o): PortfolioRow => {
    const first = [...(o.topic_names ?? []).slice(0, FIRST_TOPICS), ...(o.group_names ?? []).slice(0, FIRST_GROUPS)];
    return {
      name: o.name,
      none: o.name === '',
      channels: o.channels?.length ?? 0,
      channelNames: o.channels ?? [],
      withoutAcl: o.principals_without_acl ?? null,
      noAlert: o.name !== '' && (o.channels?.length ?? 0) === 0,
      first,
      more: Math.max(0, o.topics + o.groups - first.length),
      topics: o.topics,
      groups: o.groups,
      principals: o.principals,
      bars: { topics: ratio(o.topics, mt), groups: ratio(o.groups, mg), principals: ratio(o.principals, mp) },
      rate: o.rate ?? null,
      share: o.rate !== undefined && total ? o.rate / total : null,
    };
  });
  return { rows, total };
}
