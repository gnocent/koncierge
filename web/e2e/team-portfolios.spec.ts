import { test, expect } from '@playwright/test';
import type { TeamOwnership, Teams } from '../src/lib/api/flow';
import { teamPortfolios } from '../src/lib/teamPortfolios';

// v34 O3.10: the portfolios of the teams compared, outside the browser (pure function).
const own = (name: string, o: Partial<TeamOwnership> = {}): TeamOwnership => ({ name, topics: 0, groups: 0, principals: 0, topic_names: null, group_names: null, principal_names: null, ...o });
const teams = (items: TeamOwnership[], none = own('')): Teams => ({ at: 0, live: true, items, none, principals: { state: 'ok' } as Teams['principals'], flow: null, flow_state: 'ok' });

const sample = () =>
  teams(
    [
      own('data', { topics: 40, groups: 10, principals: 8, topic_names: ['a', 'b', 'c'], group_names: ['g1', 'g2'], channels: ['mail', 'webhook'], rate: 300 }),
      own('web', { topics: 10, groups: 5, principals: 4, topic_names: ['x'], rate: 100 }),
    ],
    own('', { topics: 5, groups: 0, principals: 2, rate: 100 }),
  );

test.describe('the portfolios of the teams', () => {
  test('a row for each team in the order of the configuration, then what no team owns', () => {
    const p = teamPortfolios(sample());
    expect(p.rows.map((r) => [r.name, r.none])).toEqual([['data', false], ['web', false], ['', true]]);
    expect(p.total).toBe(500);
  });

  test('the bars are the counts over the biggest portfolio of each kind', () => {
    const [data, web, none] = teamPortfolios(sample()).rows;
    expect(data.bars).toEqual({ topics: 1, groups: 1, principals: 1 });
    expect(web.bars).toEqual({ topics: 0.25, groups: 0.5, principals: 0.5 });
    expect(none.bars.topics).toBe(0.125);
    expect(none.bars.groups).toBe(0);
  });

  test('the rate is a part of what the whole cluster writes, whatever the filter', () => {
    const all = teamPortfolios(sample()).rows;
    expect(all.map((r) => r.share)).toEqual([0.6, 0.2, 0.2]);
    const one = teamPortfolios(sample(), 'web');
    expect(one.rows.map((r) => r.name)).toEqual(['web']);
    expect(one.rows[0].share).toBe(0.2);
    expect(one.rows[0].bars.topics).toBe(1);
  });

  test('the first names, then « + N » for the rest; a team with no channel has none', () => {
    const [data, web] = teamPortfolios(sample()).rows;
    expect(data.first).toEqual(['a', 'b', 'g1']);
    expect(data.more).toBe(47);
    expect(data.channels).toBe(2);
    expect(web.channels).toBe(0);
    expect(web.more).toBe(14);
  });

  test('`-` keeps what no team owns; a team that is not there keeps nothing', () => {
    expect(teamPortfolios(sample(), '-').rows.map((r) => r.name)).toEqual(['']);
    expect(teamPortfolios(sample(), 'ghost').rows).toEqual([]);
  });

  test('what no team owns is not a row when it owns nothing; a team with nothing is', () => {
    const p = teamPortfolios(teams([own('idle', { rate: 0 })], own('', { rate: 0 })));
    expect(p.rows.map((r) => r.name)).toEqual(['idle']);
    expect(p.rows[0].bars).toEqual({ topics: 0, groups: 0, principals: 0 });
    expect(p.rows[0].share).toBeNull();
  });

  test('the rates not known: no rate, no part', () => {
    const p = teamPortfolios(teams([own('data', { topics: 1 })]));
    expect(p.total).toBeNull();
    expect(p.rows[0].rate).toBeNull();
    expect(p.rows[0].share).toBeNull();
  });
});
