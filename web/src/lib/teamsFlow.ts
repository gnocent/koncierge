// The flow of the teams (S-8) as a drawing: three columns, the teams, their topics and the groups that read them. A ribbon written (team to
// topic) is what goes in, a ribbon read (topic to group) is what comes out. The server counts and keeps the first of each (`flow` of `/teams`);
// here only what the drawing needs: a name, a few facts, a level and a width. Pure: no clock, no language (the speaker is given).
import type { Teams } from './api/flow';
import { widthOf } from './securityFlow';
import type { Say } from './securityFlow';

/** `allow`: what belongs to a team; `broad`: what has none, or what is read by another portfolio (amber). There is no refusal here. */
export type TeamsFlowLevel = 'allow' | 'broad';

export interface TeamsFlowNode {
  /** `e:<team>` (empty for none), `t:<topic>`, `ta:<team>` (its other topics), `g:<group>`, `ga:<team>` (its other groups). */
  id: string;
  name: string;
  facts: string;
  /** msg/s; for the nodes of the others, how many they gather. */
  count: number;
  /** A team with no channel: nobody is told of its alerts. */
  marked: boolean;
  level: TeamsFlowLevel;
}

export interface TeamsFlowLink {
  id: string;
  from: string;
  to: string;
  rate: number;
  level: TeamsFlowLevel;
  width: number;
  title: string;
}

export interface TeamsFlowDraw {
  /** Nothing to draw: the rates are not known, no team is left, or the filter keeps none. */
  empty: boolean;
  cols: [TeamsFlowNode[], TeamsFlowNode[], TeamsFlowNode[]];
  links: TeamsFlowLink[];
}

/** The filter of one team: its name, `-` for what no team owns, nothing for all. */
export const NO_TEAM = '-';

const EMPTY: TeamsFlowDraw = { empty: true, cols: [[], [], []], links: [] };

const plural = (t: Say, key: string, n: number) => t(`${key}.${n === 1 ? 'one' : 'other'}`, { n });

/** The drawing of the flow of the teams. A team with nothing is drawn (the configuration lists it); what no team owns only when it owns something. */
export function teamsFlowDraw(teams: Teams, t: Say, team?: string): TeamsFlowDraw {
  if (!teams.flow || teams.flow_state !== 'ok') return EMPTY;
  const own = new Map([...(teams.items ?? []), teams.none].map((o) => [o.name, o]));
  const teamName = (n: string) => (n === '' ? t('teams.flow.none') : n);
  const whose = (n: string) => (n === '' ? t('teams.flow.noTeam') : t('teams.flow.teamOf', { name: n }));
  const kept = teams.flow.filter((f) => (team === undefined ? f.name !== '' || f.topics.length + f.more_topics + f.groups.length + f.more_groups > 0 : f.name === (team === NO_TEAM ? '' : team)));
  const cols: TeamsFlowDraw['cols'] = [[], [], []];
  const raw: { id: string; from: string; to: string; rate: number; other: boolean; kind: 'written' | 'read' }[] = [];
  const groups = new Map<string, TeamsFlowNode>();
  for (const f of kept) {
    const o = own.get(f.name);
    const level: TeamsFlowLevel = f.name === '' ? 'broad' : 'allow';
    const e = `e:${f.name}`;
    cols[0].push({
      id: e,
      name: teamName(f.name),
      facts: [plural(t, 'teams.flow.topics', o?.topics ?? f.topics.length + f.more_topics), plural(t, 'teams.flow.groups', o?.groups ?? 0)].join(' · '),
      count: f.written,
      marked: f.name !== '' && !(o?.channels?.length),
      level,
    });
    for (const tp of f.topics) {
      cols[1].push({ id: `t:${tp.name}`, name: tp.name, facts: t('teams.flow.topicFacts', { n: tp.rate, team: whose(f.name) }), count: tp.rate, marked: false, level });
      raw.push({ id: `${e}>t:${tp.name}`, from: e, to: `t:${tp.name}`, rate: tp.rate, other: false, kind: 'written' });
    }
    const drawn = f.topics.reduce((s, tp) => s + tp.rate, 0);
    const rest = Math.max(0, f.written - drawn);
    const ta = `ta:${f.name}`;
    if (f.more_topics > 0) {
      cols[1].push({ id: ta, name: plural(t, 'teams.flow.moreTopics', f.more_topics), facts: `${t('teams.flow.written', { n: rest })} · ${t('teams.flow.inList')}`, count: f.more_topics, marked: false, level });
      raw.push({ id: `${e}>${ta}`, from: e, to: ta, rate: rest, other: false, kind: 'written' });
    }
    for (const g of f.groups) {
      const id = `g:${g.name}`;
      const broad = g.other || !g.team;
      const had = groups.get(id);
      if (had) {
        // The same group reads topics of several teams: one node, the sum of what it reads, amber as soon as one of its reads is.
        had.count += g.rate;
        if (broad) had.level = 'broad';
        had.facts = t('teams.flow.groupFacts', { n: had.count, team: whose(g.team ?? '') });
      } else {
        const node: TeamsFlowNode = { id, name: g.name, facts: t('teams.flow.groupFacts', { n: g.rate, team: whose(g.team ?? '') }), count: g.rate, marked: false, level: broad ? 'broad' : 'allow' };
        groups.set(id, node);
        cols[2].push(node);
      }
      for (const r of g.reads) raw.push({ id: `t:${r.topic}>${id}`, from: `t:${r.topic}`, to: id, rate: r.rate, other: broad, kind: 'read' });
      // What it reads of the topics that are not drawn leaves from the node of the others.
      const hidden = g.rate - g.reads.reduce((s, r) => s + r.rate, 0);
      if (f.more_topics > 0 && hidden > 0) raw.push({ id: `${ta}>${id}`, from: ta, to: id, rate: hidden, other: broad, kind: 'read' });
    }
    if (f.more_groups > 0) cols[2].push({ id: `ga:${f.name}`, name: plural(t, 'teams.flow.moreGroups', f.more_groups), facts: t('teams.flow.inList'), count: f.more_groups, marked: false, level });
  }
  if (cols[0].length === 0) return EMPTY;
  const names = new Map(cols.flat().map((n) => [n.id, n.name]));
  const widest = Math.max(1, ...raw.map((l) => l.rate));
  const links = raw.map((l) => ({
    id: l.id,
    from: l.from,
    to: l.to,
    rate: l.rate,
    level: (l.other ? 'broad' : 'allow') as TeamsFlowLevel,
    width: widthOf(l.rate, widest),
    title: t(l.kind === 'written' ? 'teams.flow.linkWritten' : l.other ? 'teams.flow.linkReadOther' : 'teams.flow.linkRead', { from: names.get(l.from) ?? l.from, to: names.get(l.to) ?? l.to, n: l.rate }),
  }));
  return { empty: false, cols, links };
}
