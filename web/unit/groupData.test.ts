// Unit tests of what the reading of the tabs of a consumer group works out without the network: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import { groupModel } from '../src/lib/groupModel.ts';
import { cutOf, drawable, draws, gridTopics, readings, readPeriod, settled, settledBy, tooMany, whole, staleSince } from '../src/lib/groupRead.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const DAY = 86_400_000;
const AT = 2_000_000_000;

/** `lags`: the lag of each topic, spread on `partitions` partitions of it. */
function detail(lags: Record<string, number>, partitions = 3, over: Record<string, unknown> = {}) {
  const topics = Object.entries(lags);
  const positions = topics.flatMap(([topic, lag]) => range(partitions).map((p) => ({ topic, partition: p, member: 'm0', leader: 1, lag: p ? 0 : lag, rate: 1, produced: 1 })));
  return {
    at: AT,
    summary: { name: 'g' },
    group: { name: 'g', state: 'Stable', members: [{ id: 'm0', client_id: 'c', client_host: '10.0.0.1' }] },
    positions,
    positions_total: positions.length,
    topics: topics.map(([topic, lag]) => ({ topic, partitions, lag })),
    brokers: [{ id: 1 }],
    roles: {},
    ...over,
  } as unknown as GroupDetail;
}

test('the grids read: every topic, the most behind first', () => {
  assert.deepEqual(gridTopics(detail({ a: 1, b: 9, c: 9, d: 0 })), ['b', 'c', 'a', 'd']);
  assert.deepEqual(gridTopics(detail({ a: 1 }, 3, { topics: null })), ['a']);
});

test('past 4 topics or 48 partitions, no grid', () => {
  assert.deepEqual(gridTopics(detail({ a: 1, b: 1, c: 1, d: 1, e: 1 }, 1)), []);
  assert.deepEqual(gridTopics(detail({ a: 1 }, 49)), []);
  assert.equal(gridTopics(detail({ a: 1 }, 48)).length, 1);
  // A filtered page holds fewer positions than the group has: the summary says how many.
  assert.equal(tooMany(detail({ a: 1 }, 3, { summary: { name: 'g', partitions: 60 } })), true);
  assert.equal(tooMany(detail({ a: 1 }, 3, { summary: { name: 'g', topics: ['a', 'b', 'c', 'd', 'e'] } })), true);
});

test('the period read: that of the foot, 24 h without a choice', () => {
  for (const win of [null, '24h']) assert.deepEqual(readPeriod(win, AT), { from: AT - DAY, to: AT, cols: 96 }, String(win));
  assert.deepEqual(readPeriod('1h', AT), { from: AT - DAY / 24, to: AT, cols: 12 });
  assert.deepEqual(readPeriod('6h', AT), { from: AT - DAY / 4, to: AT, cols: 72 });
  assert.deepEqual(readPeriod('7d', AT), { from: AT - 7 * DAY, to: AT, cols: 84 });
  assert.deepEqual(readPeriod('15d', AT), { from: AT - 15 * DAY, to: AT, cols: 90 });
});

test('a reading that fails keeps the last value', () => {
  const ok = { status: 'fulfilled', value: 2 } as const;
  const bad = { status: 'rejected', reason: new Error('x') } as const;
  assert.equal(settled(ok, 1), 2);
  assert.equal(settled(bad, 1), 1);
  assert.deepEqual(settledBy(['a', 'b', 'c'], [ok, bad, bad], { b: 7, gone: 9 }), { a: 2, b: 7 });
});

test('drawn: not a share group, not a manual one, not too many', () => {
  assert.equal(drawable(detail({ a: 0 })), true);
  assert.equal(drawable(detail({ a: 0 }, 3, { summary: { name: 'g', type: 'share' } })), false);
  assert.equal(drawable(detail({ a: 0 }, 3, { summary: { name: 'g', coordination: 'manual' } })), false);
  assert.equal(drawable(detail({ a: 0 }, 49)), false);
});

test('a manual group has the redrawn tabs it is told to have, a share group none of these', () => {
  const manual = detail({ a: 0 }, 3, { summary: { name: 'g', coordination: 'manual' } });
  assert.equal(draws(manual, 'flow'), true);
  assert.equal(draws(manual, 'members'), false);
  assert.equal(draws(detail({ a: 0 }), 'members'), true);
  assert.equal(draws(detail({ a: 0 }, 3, { summary: { name: 'g', type: 'share' } }), 'flow'), false);
});

test('what is read: the grids of a group that is not too large, by=all beyond; a filter reads the part it keeps, grids when it fits', () => {
  const small = detail({ a: 1, b: 9 });
  assert.deepEqual(readings(small, null, 'a'), { whole: { all: false, topics: ['b', 'a'] }, kept: null });
  const d = detail({ 'x.a': 1, 'x.b': 9, c: 0, d: 0, e: 0 }, 20);
  const model = groupModel({ detail: d, grids: {}, at: AT });
  const kept = (q: string, m: typeof model | null = model, of = d) => readings(of, m, q).kept;
  assert.deepEqual(readings(d, model, '').whole, { all: true });
  assert.equal(kept(''), null);
  assert.equal(kept('x.a', null), null);
  assert.deepEqual(kept('x.'), { all: false, topics: ['x.a', 'x.b'] });
  assert.deepEqual(kept(' p3 '), { all: true, q: 'p3' });
  assert.deepEqual(kept('nothing'), { all: false, topics: [] });
  assert.deepEqual(kept('x.a', model, { ...d, positions_total: 5000 }), { all: true, q: 'x.a' });
});

test('a share group is read by=all at any size, its filtered part too, even without positions', () => {
  const share = { summary: { name: 'g', type: 'share' } };
  const d = detail({ a: 1 }, 3, share);
  assert.equal(whole(d), true);
  assert.equal(whole(detail({ a: 1 })), false);
  assert.equal(whole(detail({ a: 1 }, 49)), true);
  assert.deepEqual(readings(d, null, ''), { whole: { all: true }, kept: null });
  assert.deepEqual(readings(d, groupModel({ detail: d, grids: {}, at: AT }), ' p1 ').kept, { all: true, q: 'p1' });
  assert.deepEqual(readings(detail({ a: 1 }, 3, { ...share, positions: null, positions_total: 0 }), null, 'a').kept, { all: true, q: 'a' });
});

test('a reading older than the period asked has nothing to draw: its date is given, live only', () => {
  const d = { at: 1_000_000 } as GroupDetail;
  assert.equal(staleSince(d, undefined, 3_600_000, 1_000_000 + 3_600_001), 1_000_000);
  assert.equal(staleSince(d, undefined, 3_600_000, 1_000_000 + 3_000_000), undefined);
  assert.equal(staleSince(d, 1_000_000, 3_600_000, 99_000_000), undefined);
});

test('the cut says how many partitions were read: that of the detail at a date, else that of the reading by=all', () => {
  const served = { complete: false, read: 5000, partitions: 6000 };
  assert.deepEqual(cutOf(detail({ a: 1 }, 3, { summary: { name: 'g', positions_read: 2000 }, positions_total: 3400 }), null), { read: 2000, total: 3400 });
  // The cut of the detail comes first, and 0 is a value.
  assert.deepEqual(cutOf(detail({ a: 1 }, 3, { summary: { name: 'g', positions_read: 0 }, positions_total: 3400 }), served), { read: 0, total: 3400 });
  assert.deepEqual(cutOf(detail({ a: 1 }), served), { read: 5000, total: 6000 });
  assert.equal(cutOf(detail({ a: 1 }), { ...served, complete: true }), null);
  assert.equal(cutOf(null, null), null);
});
