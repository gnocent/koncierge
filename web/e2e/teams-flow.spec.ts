import { test, expect } from '@playwright/test';
import type { TeamFlow, TeamOwnership, Teams } from '../src/lib/api/flow';
import type { Say } from '../src/lib/securityFlow';
import { NO_TEAM, teamsFlowDraw } from '../src/lib/teamsFlow';

// v34 O3.7: the drawing of the flow of the teams, outside the browser (pure function of what `/teams` serves).
const say: Say = (k, p) => `${k}:${JSON.stringify(p ?? {})}`;

const own = (name: string, o: Partial<TeamOwnership> = {}): TeamOwnership => ({ name, topics: 0, groups: 0, principals: 0, topic_names: null, group_names: null, principal_names: null, ...o });
const flow = (name: string, o: Partial<TeamFlow> = {}): TeamFlow => ({ name, written: 0, topics: [], more_topics: 0, groups: [], more_groups: 0, ...o });
const teams = (items: TeamOwnership[], f: TeamFlow[] | null, o: Partial<Teams> = {}): Teams => ({
  at: 0,
  live: true,
  items,
  none: own(''),
  principals: { state: 'ok' } as Teams['principals'],
  flow: f,
  flow_state: f ? 'ok' : 'no_rates',
  ...o,
});

const sample = () =>
  teams(
    [own('data', { topics: 3, groups: 2, channels: ['mail'] }), own('web', { topics: 1 })],
    [
      flow('data', {
        written: 100,
        topics: [{ name: 'orders', rate: 60 }],
        more_topics: 2,
        groups: [
          { name: 'etl', team: 'data', rate: 50, reads: [{ topic: 'orders', rate: 40 }] },
          { name: 'billing', team: 'web', other: true, rate: 20, reads: [{ topic: 'orders', rate: 20 }] },
        ],
        more_groups: 1,
      }),
      flow('web', { written: 5, topics: [{ name: 'clicks', rate: 5 }], groups: [{ name: 'etl', team: 'data', other: true, rate: 5, reads: [{ topic: 'clicks', rate: 5 }] }] }),
      flow('', { written: 9, topics: [{ name: 'legacy', rate: 9 }], groups: [{ name: 'orphan', rate: 3, reads: [{ topic: 'legacy', rate: 3 }] }] }),
    ],
    { none: own('', { topics: 1, groups: 1 }) },
  );

test.describe('the flow of the teams', () => {
  test('no rate collected, or no team left: nothing to draw', () => {
    expect(teamsFlowDraw(teams([own('data')], null), say).empty).toBe(true);
    expect(teamsFlowDraw(sample(), say, 'ghost').empty).toBe(true);
    expect(teamsFlowDraw(teams([], [flow('')]), say).empty).toBe(true);
  });

  test('the three columns, the teams first, what no team owns last', () => {
    const d = teamsFlowDraw(sample(), say);
    expect(d.empty).toBe(false);
    expect(d.cols[0].map((n) => n.id)).toEqual(['e:data', 'e:web', 'e:']);
    expect(d.cols[1].map((n) => n.id)).toEqual(['t:orders', 'ta:data', 't:clicks', 't:legacy']);
    expect(d.cols[2].map((n) => n.id)).toEqual(['g:etl', 'g:billing', 'ga:data', 'g:orphan']);
  });

  test('a team with no channel is marked, the one with a channel and what no team owns are not', () => {
    const d = teamsFlowDraw(sample(), say);
    expect(d.cols[0].map((n) => [n.id, n.marked])).toEqual([['e:data', false], ['e:web', true], ['e:', false]]);
  });

  test('levels: a team is attached, what has none or is read by another portfolio is amber', () => {
    const d = teamsFlowDraw(sample(), say);
    const level = (id: string) => [...d.cols.flat()].find((n) => n.id === id)?.level;
    expect(level('e:data')).toBe('allow');
    expect(level('e:')).toBe('broad');
    expect(level('t:legacy')).toBe('broad');
    expect(level('g:billing')).toBe('broad');
    expect(level('g:orphan')).toBe('broad');
    // etl reads a topic of another team too: one node, amber, the sum of its reads
    const etl = d.cols[2].find((n) => n.id === 'g:etl');
    expect(etl?.level).toBe('broad');
    expect(etl?.count).toBe(55);
  });

  test('ribbons: written then read; the other topics carry the rest of what is written and what is read of them', () => {
    const d = teamsFlowDraw(sample(), say);
    const by = (id: string) => d.links.find((l) => l.id === id);
    expect(by('e:data>t:orders')?.rate).toBe(60);
    expect(by('e:data>ta:data')?.rate).toBe(40);
    expect(by('t:orders>g:etl')?.level).toBe('allow');
    expect(by('t:orders>g:billing')?.level).toBe('broad');
    expect(by('t:clicks>g:etl')?.level).toBe('broad');
    // etl reads 50 on data, 40 of them on the drawn topic: 10 leave the other topics
    expect(by('ta:data>g:etl')?.rate).toBe(10);
    expect(by('ta:data>g:billing')).toBeUndefined();
    expect(Math.max(...d.links.map((l) => l.width))).toBe(by('e:data>t:orders')?.width);
    expect(by('e:data>t:orders')?.title).toBe('teams.flow.linkWritten:{"from":"data","to":"orders","n":60}');
    expect(by('t:orders>g:billing')?.title).toContain('linkReadOther');
  });

  test('the others are counted: their own node, in the list', () => {
    const d = teamsFlowDraw(sample(), say);
    const ta = d.cols[1].find((n) => n.id === 'ta:data');
    expect(ta?.name).toBe('teams.flow.moreTopics.other:{"n":2}');
    expect(ta?.count).toBe(2);
    expect(d.cols[2].find((n) => n.id === 'ga:data')?.name).toBe('teams.flow.moreGroups.one:{"n":1}');
  });

  test('the filter keeps one team; `-` keeps what no team owns', () => {
    expect(teamsFlowDraw(sample(), say, 'web').cols[0].map((n) => n.id)).toEqual(['e:web']);
    const none = teamsFlowDraw(sample(), say, NO_TEAM);
    expect(none.cols[0].map((n) => n.id)).toEqual(['e:']);
    expect(none.cols[2].map((n) => n.id)).toEqual(['g:orphan']);
    expect(none.links.every((l) => l.from.startsWith('e:') || l.from.startsWith('t:legacy'))).toBe(true);
  });

  test('a team with nothing is drawn, what no team owns only when it owns something', () => {
    const d = teamsFlowDraw(teams([own('idle')], [flow('idle'), flow('')]), say);
    expect(d.cols[0].map((n) => n.id)).toEqual(['e:idle']);
    expect(d.links).toEqual([]);
  });
});
