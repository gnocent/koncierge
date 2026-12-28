import assert from 'node:assert/strict';
import test from 'node:test';
import type { DistAxis, TopicTimeline } from '../src/lib/api/topics';
import { during, failure, keptReader, kept, keptSince, nodeRate, partitions, reader, readers } from '../src/pages/topic/live/facts.ts';

const timeline = (n: number, of = (i: number) => [60 * (i + 1), -1]) => ({ step: 60, items: Array.from({ length: n }, (_, i) => ({ partition: i, produced: of(i) })) }) as unknown as TopicTimeline;

test('a hole is not 0, and a new topic has nothing', () => {
  const p = partitions(timeline(2), [], undefined, true);
  assert.deepEqual(p.rows.map((r) => [r.partition, r.cells, r.now]), [[1, [2, null], 2], [0, [1, null], 1]]);
  assert.deepEqual(partitions(null, []), { rows: [], bands: null, hot: [], share: null, judged: false });
});

test('500 partitions make ten packs, the hot ones apart with their share', () => {
  const axis = { values: [{ id: '0', value: 50 }, { id: '1', value: 50 }], outliers: ['0'] } as unknown as DistAxis;
  const p = partitions(timeline(500), [], axis);
  assert.equal(p.bands!.length, 10);
  assert.equal(p.bands!.reduce((a, b) => a + b.hi - b.lo + 1, 0), 499);
  assert.deepEqual([p.hot.map((h) => h.partition), p.share], [[0], 0.5]);
  assert.equal(partitions(timeline(500), []).share, null);
});

test('40 readers: four shown, the rest counted; stopped then late then greatest', () => {
  const list = Array.from({ length: 40 }, (_, i) => ({ group: `g${i}`, members: i === 7 ? 0 : 1, rate: i, lag: i === 3 || i === 5 || i === 7 ? 10 : 0, delay: i === 5 ? 900 : 120 }));
  const r = readers(list)!;
  assert.deepEqual(r.shown.map((g) => g.group), ['g7', 'g5', 'g3', 'g39']);
  assert.deepEqual(r.rest, { count: 36, late: 0, undated: 0 });
  assert.equal(r.read.atLeast, false);
  assert.deepEqual(readers([])!.read, { total: 0, atLeast: false });
  assert.equal(readers(null), null);
});

test('a share group and an unread lag are not measured, and the total is a floor', () => {
  const share = { group: 's', members: 2, rate: 0, rate_unknown: true };
  const r = readers([share, { group: 'a', members: 1, rate: 5, lag: 0 }])!;
  assert.deepEqual(r.read, { total: 5, atLeast: true });
  assert.deepEqual([reader(share).rate, reader(share).age, reader(share).late], [null, null, false]);
  assert.equal(reader({ group: 'u', members: 1, lag: 9 }).age, null);
  assert.equal(readers([share])!.read.total, null);
});

test('what one copy keeps, and since when', () => {
  assert.deepEqual(kept([{ t: 1, v: null }, { t: 2, v: 30 }, { t: 3, v: 60 }], 3), { bytes: 20, delta: 10, since: 2 });
  assert.deepEqual(kept(null, 3), { bytes: null, delta: null, since: null });
});

test('an age that is a floor says nothing under a minute, and says so above', () => {
  const g = { group: 'g', members: 1, lag: 9 };
  assert.deepEqual([reader({ ...g, undated: 2, behind: { age: 5000 } }).age, reader({ ...g, behind: { lo: 5000, open: true } }).age], [null, null]);
  assert.deepEqual([reader({ ...g, undated: 2, behind: { age: 90_000 } }).ageFloor, reader({ ...g, behind: { lo: 90_000, open: true } }).ageFloor, reader({ ...g, behind: { age: 90_000 } }).ageFloor], [true, true, false]);
});

test('only a stopped reader that has a lag comes first, the oldest ahead', () => {
  const r = readers([{ group: 'idle', members: 0, lag: 0 }, { group: 'late', members: 1, lag: 9, delay: 120 }, { group: 'new', members: 0, lag: 9, delay: 120 }, { group: 'old', members: 0, lag: 9, delay: 900 }])!;
  assert.deepEqual(r.all.map((g) => g.group), ['old', 'new', 'late', 'idle']);
});

test('the 0 of a rate that is not measured is not a rate', () => {
  assert.deepEqual([nodeRate({ rate: 0, rate_partial: true }), nodeRate({ rate: 0 }), nodeRate(undefined)], [null, 0, null]);
});

test('without a rate a partition has none now; at a past date only the last columns say one', () => {
  const old = timeline(1, () => [60, -1, -1, -1]);
  assert.equal(partitions(old, []).rows[0].now, null);
  assert.equal(partitions(old, [], undefined, true).rows[0].now, null);
  assert.equal(partitions(timeline(1, () => [-1, 60, -1, -1]), [], undefined, true).rows[0].now, 1);
});

test('the partitions are compared only on a measured axis', () => {
  const axis = (note?: string) => ({ values: [], note }) as unknown as DistAxis;
  assert.deepEqual([partitions(null, []).judged, partitions(null, [], axis('unmeasured')).judged, partitions(null, [], axis()).judged], [false, false, true]);
});

test('kept for ever only without delete or without a limit', () => {
  assert.deepEqual([during({ verdict: 'compacted' }), during({ verdict: 'unlimited' }), during({ verdict: 'time', set_ms: 5 }), during({ verdict: 'unknown' }), during(undefined)], ['forever', 'forever', 5, null, null]);
});

test('a failed reading is said: the flow always, the readers once they have been read', () => {
  const ok = { status: 'fulfilled', value: 1 } as const, ko = { status: 'rejected', reason: 'x' } as const;
  assert.deepEqual([failure(ko, ok, false), failure(ok, ko, true), failure(ok, ko, false), failure(ok, ok, true)], ['x', 'x', undefined, undefined]);
});

test('the chosen consumer group is kept out of the fold of the flow', () => {
  assert.deepEqual([keptReader('group:a:b'), keptReader('partition:1'), keptReader(null)], ['g:a:b', undefined, undefined]);
});

test('a measure that starts after the window says its own start', () => {
  const day = 86_400_000;
  assert.deepEqual([keptSince(day / 2, day, day), keptSince(day / 20, day, day), keptSince(null, day, day)], [day / 2, undefined, undefined]);
});

test('a flow never read leaves the rest drawn, on columns that know nothing', async () => {
  const { blank, failure } = await import('../src/pages/topic/live/facts.ts');
  const no = { status: 'rejected', reason: 'boom' } as const, yes = { status: 'fulfilled', value: 1 } as const;
  assert.equal(failure(no, yes, false, false), undefined);
  assert.equal(failure(no, yes, true, true), 'boom');
  assert.equal(failure(no, no, false, false), 'boom');
  assert.deepEqual(blank(0, 4000, 2), { cells: [null, null], from: 0, step: 2, n: 2 });
});
