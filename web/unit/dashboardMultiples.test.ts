// Unit tests of the grid of the form multiples: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { layout, scaleOf, TILE_MIN_H, TILE_MIN_W, FRAME_TILE_MIN_W } from '../src/lib/dashboardMultiples.ts';

// Bodies of the mockup: 4 × 2 is 440 × 194 (456 × 226 less the margins and the header), 6 × 3 is 670 × 309, 12 × 4 is 1360 × 424.

test('4x2, 12 brokers: the 12 tiles, no value, flat grid even with three racks', () => {
  const l = layout(440, 194, [4, 4, 4], 4);
  assert.equal(l.mode, 'flat');
  assert.equal(l.shown, 12);
  assert.equal(l.hidden, 0);
  assert.equal(l.value, false);
  if (l.mode === 'flat') {
    assert.ok(l.tile.w >= TILE_MIN_W && l.tile.h >= TILE_MIN_H, JSON.stringify(l.tile));
    assert.ok(l.cols * l.rows >= 12);
  }
});

test('4x2, 36 objects: 17 tiles and « + 19 autres » in the last cell', () => {
  const l = layout(440, 194, [30], 4, 6);
  assert.equal(l.mode, 'flat');
  assert.equal(l.shown, 17);
  assert.equal(l.hidden, 19);
});

test('6x3, 12 brokers on three racks: three frames of 4, two columns each, the value shows', () => {
  const l = layout(670, 309, [4, 4, 4], 6);
  assert.equal(l.mode, 'frames');
  if (l.mode !== 'frames') return;
  assert.equal(l.frames.length, 3);
  for (const f of l.frames) {
    assert.equal(f.cols, 2);
    assert.equal(f.shown, 4);
    assert.ok(f.tile.w >= FRAME_TILE_MIN_W);
    assert.ok(f.w * 3 + 20 <= 670 + 1e-9);
  }
  assert.equal(l.shown, 12);
  assert.equal(l.hidden, 0);
  assert.equal(l.value, true);
});

test('a frame of more than 6 objects takes as many columns as the width allows', () => {
  const l = layout(1360, 424, [10, 2], 12);
  assert.equal(l.mode, 'frames');
  if (l.mode !== 'frames') return;
  assert.ok(l.frames[0].cols > 2);
  assert.equal(l.frames[1].cols, 2);
  assert.equal(l.frames[0].shown, 10);
});

test('one group, or a narrow block, stays flat', () => {
  assert.equal(layout(1360, 424, [12], 12).mode, 'flat');
  assert.equal(layout(670, 309, [4, 4], 5).mode, 'flat');
});

test('the rest of the server alone takes a cell when there is room', () => {
  const l = layout(1360, 424, [30], 12, 4);
  assert.equal(l.shown, 30);
  assert.equal(l.hidden, 4);
});

test('no object, nothing to draw and no crash', () => {
  const l = layout(440, 194, [], 4);
  assert.equal(l.shown, 0);
  assert.equal(l.hidden, 0);
});

test('scaleOf: shared takes the maximum of all, own that of each', () => {
  const o = [{ points: [{ t: 1, v: 2 }, { t: 2, v: 4 }] }, { points: [{ t: 1, v: 10 }] }, { points: [] }, {}];
  assert.deepEqual(scaleOf(o), { shared: true, max: 10, of: [10, 10, 10, 10] });
  assert.deepEqual(scaleOf(o, 'shared').of, [10, 10, 10, 10]);
  assert.deepEqual(scaleOf(o, 'own'), { shared: false, max: 10, of: [4, 10, 0, 0] });
  assert.deepEqual(scaleOf([]), { shared: true, max: 0, of: [] });
});
