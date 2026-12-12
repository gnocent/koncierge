// The band of Teams (v34, O3.18): the figures of what the teams own on the cluster, nothing read here (no clock, no language, no request).
// The trend of a figure comes from a second reading, given by the page (the one of a day earlier); without it there is no arrow. The
// principals are read now whatever the date asked (`/teams` serves them as they are), so their figure has no trend.
import type { Teams } from './api/flow';

export type TeamsTrend = 'up' | 'down' | 'flat';

export interface TeamsFigures {
  /** The teams of the configuration, and those that have no channel of their own. */
  teams: { count: number; withoutChannel: number };
  /** What a team owns, over the total. */
  topics: { attached: number; total: number; trend?: TeamsTrend };
  groups: { attached: number; total: number; trend?: TeamsTrend };
  principals: { attached: number; total: number };
  /** The topics and the groups that no team owns. */
  none: { topics: number; groups: number; count: number; trend?: TeamsTrend };
  /** msg/s written on the whole cluster; null when the rates are not known. */
  rate: number | null;
}

const trendOf = (now: number, before: number): TeamsTrend => (now > before ? 'up' : now < before ? 'down' : 'flat');

/** What each kind counts: owned by a team, owned by none. */
function counts(d: Teams) {
  const items = d.items ?? [];
  const sum = (k: 'topics' | 'groups' | 'principals') => items.reduce((s, o) => s + o[k], 0);
  return { topics: sum('topics'), groups: sum('groups'), principals: sum('principals'), noneTopics: d.none.topics, noneGroups: d.none.groups };
}

/** `before` is the second reading, when the page has one: the arrows are only drawn then. */
export function teamsFigures(d: Teams, before?: Teams | null): TeamsFigures {
  const items = d.items ?? [];
  const now = counts(d);
  const old = before ? counts(before) : null;
  const rated = d.none.rate !== undefined && items.every((o) => o.rate !== undefined);
  return {
    teams: { count: items.length, withoutChannel: items.filter((o) => !o.channels?.length).length },
    topics: { attached: now.topics, total: now.topics + now.noneTopics, trend: old ? trendOf(now.topics, old.topics) : undefined },
    groups: { attached: now.groups, total: now.groups + now.noneGroups, trend: old ? trendOf(now.groups, old.groups) : undefined },
    principals: { attached: now.principals, total: now.principals + d.none.principals },
    none: {
      topics: now.noneTopics,
      groups: now.noneGroups,
      count: now.noneTopics + now.noneGroups,
      trend: old ? trendOf(now.noneTopics + now.noneGroups, old.noneTopics + old.noneGroups) : undefined,
    },
    rate: rated ? items.reduce((s, o) => s + (o.rate ?? 0), d.none.rate ?? 0) : null,
  };
}
