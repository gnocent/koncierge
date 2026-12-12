import { test, expect } from '@playwright/test';
import { ruleCardOf, CARD_DAYS } from '../src/lib/ruleCards';
import type { ClusterEventRule, ClusterRule } from '../src/lib/api';

// v34 E1.23: the card of a rule, outside the browser (pure function, the instant is given).
const NOW = 10_000_000_000;
const D = 86_400_000;
const H = 3_600_000;
const thr = (o: Record<string, unknown> = {}): ClusterRule =>
  ({ name: 'lag', kind: 'threshold', metric: 'group.lag', op: '>', value: 1000, unit: 'msg', for: 0, severity: 'warn', ...o }) as unknown as ClusterRule;
const ok = (episodes: Record<string, unknown>[], o: Record<string, unknown> = {}) => ({ state: 'ok', episodes, count: episodes.length, from: NOW - 15 * D, to: NOW, ...o });
const ep = (startAgo: number, endAgo: number | undefined, o: Record<string, unknown> = {}) => ({
  start: NOW - startAgo,
  end: endAgo === undefined ? undefined : NOW - endAgo,
  duration_ms: endAgo === undefined ? startAgo : startAgo - endAgo,
  objects: 1,
  top: 'x',
  ...o,
});

test.describe('the card of a rule', () => {
  test('a calm threshold with a replay that opened nothing: no segment', () => {
    const c = ruleCardOf(thr({ replay: ok([]) }), NOW);
    expect(c).toMatchObject({ event: false, state: 'calm', scope: 'all', replay: 'ok', count7: 0, total7: 0, knownFrom: 0 });
    expect(c.segments).toEqual([]);
  });
  test('an episode lies on the 7 days, from its start to its end', () => {
    const c = ruleCardOf(thr({ replay: ok([ep(3.5 * D, 3 * D)]) }), NOW);
    expect(CARD_DAYS).toBe(7);
    expect(c.segments).toHaveLength(1);
    expect(c.segments[0].left).toBeCloseTo(50);
    expect(c.segments[0].width).toBeCloseTo((0.5 / 7) * 100);
    expect(c.segments[0]).toMatchObject({ open: false, cutLeft: false });
    expect(c.total7).toBe(0.5 * D);
  });
  test('an episode still open ends at the right edge, one older than 7 days is cut and counts only what is inside', () => {
    const c = ruleCardOf(thr({ replay: ok([ep(2 * H, undefined), ep(8 * D, 6 * D)]) }), NOW);
    const [cut, open] = c.segments;
    expect(cut).toMatchObject({ left: 0, cutLeft: true, open: false });
    expect(cut.width).toBeCloseTo((1 / 7) * 100);
    expect(open.open).toBe(true);
    expect(open.left + open.width).toBeCloseTo(100);
    expect(c.total7).toBe(D + 2 * H);
  });
  test('an episode that ended before the 7 days is left out', () => {
    expect(ruleCardOf(thr({ replay: ok([ep(9 * D, 8 * D)]) }), NOW).segments).toEqual([]);
  });
  test('a very short episode keeps a visible width', () => {
    const c = ruleCardOf(thr({ replay: ok([ep(D, D - 1000)]) }), NOW);
    expect(c.segments[0].width).toBeGreaterThan(0);
  });
  test('a cut list leaves the days before its oldest episode unknown', () => {
    const c = ruleCardOf(thr({ replay: ok([ep(2 * D, 1 * D)], { count: 80 }) }), NOW);
    expect(c.knownFrom).toBeCloseTo((5 / 7) * 100);
    expect(ruleCardOf(thr({ replay: ok([ep(2 * D, 1 * D)]) }), NOW).knownFrom).toBe(0);
  });
  test('a rule that rings now says since when and how many objects, and a state before the date is said so', () => {
    const c = ruleCardOf(thr({ state_now: { state: 'crossed', since: NOW - H, objects: 3 } }), NOW);
    expect(c).toMatchObject({ state: 'crossed', objects: 3, since: NOW - H, sinceBefore: false });
    expect(ruleCardOf(thr({ state_now: { state: 'crossed', since_before: true, objects: 1 } }), NOW)).toMatchObject({ sinceBefore: true, since: undefined });
  });
  test('the scope: all the clusters, this one alone, this one and the others', () => {
    expect(ruleCardOf(thr(), NOW).scope).toBe('all');
    expect(ruleCardOf(thr({ clusters: ['a'] }), NOW).scope).toBe('this');
    const c = ruleCardOf(thr({ clusters: ['a', 'b', 'c'], match: '^x', brokers: [1, 2] }), NOW);
    expect(c).toMatchObject({ scope: 'also', others: ['b', 'c'], match: '^x', brokers: [1, 2] });
  });
  test('a rule on events has no state, and an episode is a point at the notification', () => {
    const r = { name: 'ev', kind: 'event', types: ['x'], severity: 'info', replay: ok([ep(D, D - 5 * 60_000, { events: 4 })]) } as unknown as ClusterEventRule;
    const c = ruleCardOf(r, NOW);
    expect(c).toMatchObject({ event: true, state: 'none', brokers: [], total7: 0 });
    expect(c.segments).toHaveLength(1);
    expect(c.segments[0].left).toBeCloseTo((6 / 7) * 100);
    expect(c.segments[0].width).toBeCloseTo(0.6);
  });
  test('a replay that is not ready draws nothing and says why', () => {
    expect(ruleCardOf(thr(), NOW)).toMatchObject({ replay: 'pending', segments: [] });
    expect(ruleCardOf(thr({ replay: { state: 'unreplayable', reason: 'no_series' } }), NOW)).toMatchObject({ replay: 'unreplayable', reason: 'no_series' });
    expect(ruleCardOf(thr({ replay: { state: 'failed', reason: 'timeout' } }), NOW).replay).toBe('failed');
  });
});
