// Unit tests of the placement of labels inside a block: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { boxesOverlap, insideAnchor, spreadLabels, thinLabels } from '../src/lib/dashboardLabels.ts';

test('insideAnchor: centred when it fits, anchored inwards near an edge', () => {
  assert.deepEqual(insideAnchor(100, 40, 200), { x: 100, anchor: 'middle' });
  assert.deepEqual(insideAnchor(190, 40, 200), { x: 198, anchor: 'end' });
  assert.deepEqual(insideAnchor(10, 40, 200), { x: 2, anchor: 'start' });
});

test('spreadLabels: pushed down, then pulled up from the bottom, never above the top', () => {
  const a = spreadLabels([100, 101, 102], 15, 28, 200);
  assert.deepEqual(a.ys, [100, 115, 130]);
  assert.ok(a.fit);
  const b = spreadLabels([190, 195, 199], 15, 28, 200);
  assert.deepEqual(b.ys, [170, 185, 200]);
  assert.ok(b.fit);
  const c = spreadLabels([5, 6, 7], 15, 28, 200);
  assert.deepEqual(c.ys, [28, 43, 58]);
});

test('spreadLabels: too many for the room is said, not hidden', () => {
  const r = spreadLabels([30, 31, 32, 33], 15, 28, 60);
  assert.equal(r.fit, false);
});

test('thinLabels: all kept when they are far enough, one in n when they are close, first and last always', () => {
  assert.deepEqual(thinLabels([0, 20, 40], 12), [true, true, true]);
  assert.deepEqual(thinLabels([0, 8, 16, 24, 32, 40], 12), [true, false, true, false, false, true]);
  assert.deepEqual(thinLabels([0, 8], 12), [true, false]);
  assert.deepEqual(thinLabels([5], 12), [true]);
  assert.deepEqual(thinLabels([], 12), []);
  const k = thinLabels(Array.from({ length: 10 }, (_, i) => i * 8), 12);
  assert.ok(k[0] && k[9]);
  const ys = k.map((v, i) => (v ? i * 8 : -1)).filter((v) => v >= 0);
  for (let i = 1; i < ys.length; i++) assert.ok(ys[i] - ys[i - 1] >= 12);
});

test('boxesOverlap: shared area only', () => {
  const a = { x0: 0, x1: 10, y0: 0, y1: 10 };
  assert.ok(boxesOverlap(a, { x0: 5, x1: 15, y0: 5, y1: 15 }));
  assert.ok(!boxesOverlap(a, { x0: 10, x1: 15, y0: 0, y1: 10 }));
});
