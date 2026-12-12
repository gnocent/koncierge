import { test, expect } from '@playwright/test';
import { teamsFigures } from '../src/lib/teamsFigures';
import type { TeamOwnership, Teams } from '../src/lib/api';

// v34 O3.18: the figures of the band of Teams, outside the browser (pure function).
const own = (name: string, topics: number, groups: number, principals: number, extra: Partial<TeamOwnership> = {}): TeamOwnership => ({
  name,
  topics,
  groups,
  principals,
  topic_names: null,
  group_names: null,
  principal_names: null,
  ...extra,
});
const teams = (items: TeamOwnership[], none: TeamOwnership): Teams => ({ at: 1, live: true, items, none, principals: 'ok', flow: null, flow_state: 'no_rates' }) as Teams;

const now = teams([own('sales', 10, 4, 3, { channels: ['mail'], rate: 100 }), own('data', 5, 2, 1, { rate: 50 })], own('', 5, 4, 2, { rate: 30 }));
const day = teams([own('sales', 8, 4, 3, { channels: ['mail'], rate: 90 }), own('data', 5, 2, 1, { rate: 50 })], own('', 7, 4, 2, { rate: 30 }));

test.describe('the figures of the band of Teams', () => {
  test('the teams, what they own over the total, what no team owns, the rate written', () => {
    const f = teamsFigures(now);
    expect(f.teams).toEqual({ count: 2, withoutChannel: 1 });
    expect(f.topics).toMatchObject({ attached: 15, total: 20 });
    expect(f.groups).toMatchObject({ attached: 6, total: 10 });
    expect(f.principals).toEqual({ attached: 4, total: 6 });
    expect(f.none).toMatchObject({ topics: 5, groups: 4, count: 9 });
    expect(f.rate).toBe(180);
  });

  test('without a second reading there is no arrow', () => {
    const f = teamsFigures(now);
    expect([f.topics.trend, f.groups.trend, f.none.trend]).toEqual([undefined, undefined, undefined]);
    expect(teamsFigures(now, null).topics.trend).toBeUndefined();
  });

  test('with the second reading: topics, groups and the unowned have an arrow, the principals none', () => {
    const f = teamsFigures(now, day);
    expect(f.topics.trend).toBe('up');
    expect(f.groups.trend).toBe('flat');
    expect(f.none.trend).toBe('down');
    expect(f.principals).not.toHaveProperty('trend');
  });

  test('the rates not known: no rate, never a zero; no team, no division', () => {
    const f = teamsFigures(teams([own('sales', 1, 1, 1)], own('', 0, 0, 0)));
    expect(f.rate).toBeNull();
    const empty = teamsFigures({ ...now, items: null });
    expect(empty.teams).toEqual({ count: 0, withoutChannel: 0 });
    expect(empty.topics).toMatchObject({ attached: 0, total: 5 });
  });
});
