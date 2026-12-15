// Unit tests of the model of the first view of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { topicFil, partitionsOf, foldReaders } from '../src/lib/topicFil.ts';
import type { Flow } from '../src/lib/api/flow.ts';
import type { TopicTimeline } from '../src/lib/api/topics.ts';

const g = (name: string, rate: number, lag: number) => ({ id: `g:${name}`, kind: 'group', name, rate, lag });
const flow = (groups: ReturnType<typeof g>[], extra: Record<string, unknown> = {}) =>
  ({ groups, topics: [{ id: 't:orders', kind: 'topic', name: 'orders' }], series_from: 100, series_step: 60, produced_series: { 't:orders': { cells: [1, 2, null] } }, ...extra }) as unknown as Flow;

test('default reader: the longest lag in time, not in messages', () => {
  // a: 1000 msg at 100/s = 10 s; b: 600 msg at 10/s = 60 s
  const f = topicFil(flow([g('a', 100, 1000), g('b', 10, 600)]), 'orders');
  assert.equal(f.selected, 'b');
  assert.deepEqual(f.readers.map((r) => r.group), ['b', 'a']);
  assert.equal(f.readers[0].lagSecondsNow, 60);
});

test('without a rate to convert at, the lag in messages decides', () => {
  const f = topicFil(flow([g('a', 0, 5), g('b', 0, 50), g('c', 0, 7)]), 'orders');
  assert.equal(f.selected, 'b');
  assert.equal(f.readers[0].lagSecondsNow, null);
});

test('all at zero: the largest read rate', () => {
  assert.equal(topicFil(flow([g('a', 1, 0), g('b', 9, 0), g('c', 3, 0)]), 'orders').selected, 'b');
});

test('a tie goes to the alphabetical order', () => {
  assert.equal(topicFil(flow([g('z', 5, 0), g('m', 5, 0), g('k', 5, 0)]), 'orders').selected, 'k');
});

test('an unknown wanted reader falls back to the default, a known one is kept', () => {
  const fl = flow([g('a', 100, 1000), g('b', 10, 600)]);
  assert.equal(topicFil(fl, 'orders', 'nope').selected, 'b');
  assert.equal(topicFil(fl, 'orders', 'a').selected, 'a');
});

test('no reader: selected is null', () => {
  const f = topicFil(flow([]), 'orders');
  assert.equal(f.selected, null);
  assert.deepEqual(f.readers, []);
  assert.deepEqual(f.produced, [1, 2, null]);
  assert.equal(f.cols, 3);
});

test('series unavailable: no series, the readers and their figures of the moment stay', () => {
  const f = topicFil(flow([g('a', 10, 100)], { series_unavailable: true }), 'orders');
  assert.equal(f.seriesUnavailable, true);
  assert.deepEqual(f.produced, []);
  assert.deepEqual(f.readers[0].read, []);
  assert.equal(f.readers[0].lagSecondsNow, 10);
  assert.equal(f.selected, 'a');
});

test('figures of the moment come from the last measured column when the node has none', () => {
  const n = { id: 'g:a', kind: 'group', name: 'a' };
  const fl = flow([n as ReturnType<typeof g>], {
    read_series: { 'g:a': { cells: [4, 5, null] } },
    lag_series: { 'g:a': { cells: [10, 20, null] } },
    usual: { 't:orders': { rate: { value: 7, days: 7 } } },
  });
  const f = topicFil(fl, 'orders');
  assert.equal(f.readers[0].rateNow, 5);
  assert.equal(f.readers[0].lagNow, 20);
  assert.equal(f.readers[0].lagSecondsNow, 4);
  assert.equal(f.from, 100);
  assert.equal(f.step, 60);
});

test('order of the readers: lag in time, then messages, then read rate, then name', () => {
  const f = topicFil(flow([g('d', 10, 100), g('c', 10, 100), g('b', 20, 200), g('a', 50, 0)]), 'orders');
  // d, c, b all at 10 s; messages put b first; then d and c tie, the name puts c first
  assert.deepEqual(f.readers.map((r) => r.group), ['b', 'c', 'd', 'a']);
});

test('the delay given by the server wins over the one computed from the rate', () => {
  const f = flow([{ ...g('a', 10, 100), delay: 42 }, g('b', 10, 100)]);
  const fil = topicFil(f as unknown as Flow, 'orders');
  assert.equal(fil.readers.find((r) => r.group === 'a')!.lagSecondsNow, 42);
  assert.equal(fil.selected, 'a');
});

test('a stopped group with a lag goes before a slow group with a known delay', () => {
  // s: stopped (no rate, no delay) with 5000 messages; w: 2 s late
  const f = topicFil(flow([g('w', 100, 200), g('s', 0, 5000)]), 'orders');
  assert.deepEqual(f.readers.map((r) => r.group), ['s', 'w']);
  assert.equal(f.selected, 's');
  assert.equal(topicFil(flow([g('w', 100, 200), g('s', 0, 5000)]), 'orders', 'w').selected, 'w');
});

test('stopped groups tie-break by lag in messages, then name; a stopped group without lag is not first', () => {
  const f = topicFil(flow([g('b', 0, 10), g('a', 0, 10), g('c', 0, 99), g('z', 0, 0), g('w', 100, 200)]), 'orders');
  assert.deepEqual(f.readers.map((r) => r.group), ['c', 'a', 'b', 'w', 'z']);
});

// ---- partitions and folded readers ----
const tl = (series: number[][], step = 10): TopicTimeline => ({ from: 0, to: 0, step, items: series.map((produced, partition) => ({ partition, produced })) }) as unknown as TopicTimeline;

test('1 partition: one line, no heavy, no skew, no bands', () => {
  const p = partitionsOf(tl([[10, 20, 30]]));
  assert.equal(p.total, 1);
  assert.deepEqual(p.rows[0].cells, [1, 2, 3]);
  assert.equal(p.rows[0].now, 3);
  assert.deepEqual(p.heavy, []);
  assert.equal(p.share, null);
  assert.equal(p.skew, null);
  assert.equal(p.bands, null);
});

test('48 partitions: sorted by mean, the two loaded ones stand out with their share', () => {
  const s = Array.from({ length: 48 }, (_, i) => (i === 7 ? [300, 300] : i === 30 ? [200, 200] : [10, 10]));
  const p = partitionsOf(tl(s));
  assert.equal(p.rows.length, 48);
  assert.equal(p.bands, null);
  assert.deepEqual(p.rows.slice(0, 3).map((r) => r.partition), [7, 30, 0]);
  assert.deepEqual(p.heavy, [7, 30]);
  assert.ok(Math.abs((p.share as number) - 500 / (500 + 46 * 10)) < 1e-9);
  assert.equal(p.skew, 30);
});

test('heavy partitions: 3 at most', () => {
  const s = Array.from({ length: 20 }, (_, i) => (i < 5 ? [100 - i] : [1]));
  assert.equal(partitionsOf(tl(s)).heavy.length, 3);
});

test('1 200 partitions: 10 bands of equal rank covering every partition', () => {
  const s = Array.from({ length: 1200 }, (_, i) => [(i + 1) * 10, (i + 1) * 10]);
  const p = partitionsOf(tl(s));
  assert.equal(p.bands?.length, 10);
  assert.deepEqual(p.bands?.map((b) => b.count), Array(10).fill(120));
  assert.deepEqual([p.bands?.[0].lo, p.bands?.[0].hi, p.bands?.[9].lo, p.bands?.[9].hi], [1, 120, 1081, 1200]);
  assert.ok((p.bands?.[0].now as number) > (p.bands?.[9].now as number));
  assert.equal(p.bands?.[0].cells.length, 2);
  assert.equal(p.rows.length, 1200);
  // 61 partitions are already bands, 60 are not
  assert.equal(partitionsOf(tl(Array.from({ length: 60 }, () => [1]))).bands, null);
  assert.equal(partitionsOf(tl(Array.from({ length: 61 }, () => [1]))).bands?.length, 10);
});

test('unknown cells (-1) stay null, never 0; a partition with none counts last', () => {
  const p = partitionsOf(tl([[-1, -1], [10, -1], [20, 40]]));
  assert.deepEqual(p.rows.map((r) => r.partition), [2, 1, 0]);
  assert.deepEqual(p.rows[1].cells, [1, null]);
  assert.equal(p.rows[1].now, 1);
  assert.deepEqual(p.rows[2].cells, [null, null]);
  assert.equal(p.rows[2].mean, null);
  assert.equal(p.rows[2].now, null);
});

test('every partition at zero: no heavy, no share, no skew', () => {
  const p = partitionsOf(tl(Array.from({ length: 5 }, () => [0, 0])));
  assert.deepEqual(p.heavy, []);
  assert.equal(p.share, null);
  assert.equal(p.skew, null);
  assert.deepEqual(partitionsOf(null).rows, []);
});

test('cells are brought onto the window of the strip', () => {
  const p = partitionsOf(tl([[10, 30, 20, 40]], 10), { from: 0, step: 20, cols: 2 });
  assert.deepEqual(p.rows[0].cells, [2, 3]);
});

const many = (n: number) => Array.from({ length: n }, (_, i) => g(`g${String(i).padStart(2, '0')}`, 10, (n - i) * 100));

test('3 readers: all in lines, nothing folded', () => {
  const r = foldReaders(topicFil(flow(many(3)), 'orders'));
  assert.equal(r.rows.length, 3);
  assert.deepEqual(r.others, { count: 0, upToDate: true, worst: null });
});

test('40 readers: 6 lines, 34 others with the gravest of them', () => {
  const f = topicFil(flow(many(40)), 'orders');
  const r = foldReaders(f);
  assert.equal(r.rows.length, 6);
  assert.equal(r.others.count, 34);
  assert.equal(r.others.upToDate, false);
  assert.equal(r.others.worst?.group, f.readers[6].group);
});

test('40 readers, the others all up to date', () => {
  const gs = [...many(2), ...Array.from({ length: 38 }, (_, i) => g(`z${i}`, 10, 0))];
  const r = foldReaders(topicFil(flow(gs), 'orders'));
  assert.equal(r.others.count, 34);
  assert.equal(r.others.upToDate, true);
  assert.equal(r.others.worst, null);
});

test('the followed reader at the 20th rank is among the 6 lines', () => {
  const f = topicFil(flow(many(40)), 'orders', 'g20');
  assert.equal(f.readers.findIndex((x) => x.group === 'g20'), 20);
  const r = foldReaders(f);
  assert.equal(r.rows.length, 6);
  assert.ok(r.rows.some((x) => x.group === 'g20'));
  assert.deepEqual(r.rows.slice(0, 5).map((x) => x.group), f.readers.slice(0, 5).map((x) => x.group));
  assert.equal(r.others.count, 34);
});
