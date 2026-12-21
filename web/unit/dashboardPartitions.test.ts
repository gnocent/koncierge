// Unit tests of the layout of the form partitions: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { layoutPartitions, runEnd, tickStep } from '../src/lib/dashboardPartitions.ts';

const rows = (n: number, f = (i: number) => (i + 1) * 100, under = (_i: number) => false) =>
  Array.from({ length: n }, (_, i) => ({ id: i, bytes: f(i), under: under(i) }));

test('no partition: empty', () => {
  const l = layoutPartitions({ parts: [], mean: 0 }, { w: 400, h: 200 });
  assert.equal(l.empty, true);
  assert.equal(l.bars.length, 0);
  assert.equal(l.mean, null);
  assert.equal(layoutPartitions(undefined, { w: 400, h: 200 }).empty, true);
});

test('bars: the biggest fills the area, heights follow sizes, the bars fit the width', () => {
  const l = layoutPartitions({ parts: rows(4), mean: 250 }, { w: 400, h: 200 });
  assert.equal(l.bars.length, 4);
  assert.equal(l.bars[3].y, l.top);
  assert.ok(Math.abs(l.bars[1].h * 2 - l.bars[3].h) < 1e-9);
  const last = l.bars[3];
  assert.ok(last.x + last.w <= 400 - 6 + 1e-9);
  assert.ok(l.mean !== null && l.mean < l.bottom && l.mean > l.top);
});

test('a small non-zero partition keeps a visible bar, a zero one none', () => {
  const l = layoutPartitions({ parts: rows(3, (i) => [0, 1, 1e9][i]), mean: 3e8 }, { w: 400, h: 200 });
  assert.equal(l.bars[0].h, 0);
  assert.equal(l.bars[1].h, 2);
});

test('summary: range, under-replicated count, single partition, packed', () => {
  const s = layoutPartitions({ parts: rows(5, (i) => (i + 2) * 10, (i) => i === 1 || i === 4), mean: 40 }, { w: 400, h: 200 }).summary;
  assert.deepEqual(s, { count: 5, packed: 0, min: 20, max: 60, under: 2, single: false });
  const one = layoutPartitions({ parts: rows(1), mean: 100 }, { w: 400, h: 200 }).summary;
  assert.equal(one.single, true);
  const packed = layoutPartitions({ parts: rows(101), mean: 5, packed: 2 }, { w: 400, h: 200 }).summary;
  assert.equal(packed.single, false);
  assert.equal(packed.packed, 2);
});

test('identifiers: every bar when wide, a step when narrow, always the first', () => {
  assert.equal(tickStep(40), 1);
  assert.equal(tickStep(10), 4);
  assert.equal(tickStep(3), 10);
  const wide = layoutPartitions({ parts: rows(8), mean: 1 }, { w: 800, h: 200 });
  assert.equal(wide.ticks.length, 8);
  const narrow = layoutPartitions({ parts: rows(48), mean: 1 }, { w: 400, h: 200 });
  assert.equal(narrow.ticks[0].label, '0');
  assert.ok(narrow.ticks.length < 48);
  const gap = narrow.ticks[1].x - narrow.ticks[0].x;
  assert.ok(gap >= 28);
});

test('the layout is the same for the same input', () => {
  const d = { parts: rows(12), mean: 600 };
  assert.deepEqual(layoutPartitions(d, { w: 500, h: 250 }), layoutPartitions(d, { w: 500, h: 250 }));
});

test('every bar ends inside the area, even for 200 partitions on 364 px', () => {
  const parts = Array.from({ length: 200 }, (_, i) => ({ id: i, bytes: 100 + i, under: false }));
  const l = layoutPartitions({ parts, mean: 150 }, { w: 376, h: 120 });
  const last = l.bars[l.bars.length - 1];
  assert.ok(last.x + last.w <= 376 - 6 + 1e-6);
  assert.ok(l.bars.every((b) => b.w >= 1 && b.x >= 6));
});

test('the end of the last, shorter run is the last partition', () => {
  assert.equal(runEnd(400, 50, 419), 419);
  assert.equal(runEnd(0, 50, 419), 49);
  assert.equal(runEnd(7, 0, undefined), 7);
});
