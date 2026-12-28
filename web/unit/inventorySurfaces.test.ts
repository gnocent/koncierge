// The surfaces of the maps of Topics and Families: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pave, scale } from '../src/lib/inventory/surfaces.ts';

const id = (v: number) => v;
const near = (a: number, b: number) => assert.ok(Math.abs(a - b) < 1e-6, `${a} != ${b}`);
const total = (l: { v: number }[]) => l.reduce((a, t) => a + t.v, 0);

test('true surfaces when none crushes the others', () => {
  const s = scale([40, 35, 25], id);
  assert.deepEqual([s.times, s.small, s.tiles.some((t) => t.cut)], [1, 0, false]);
  s.tiles.forEach((t) => near(t.v, t.item / 100));
});

test('more than half is cut to the cap, and its factor is said', () => {
  const s = scale([900, 60, 40], id);
  assert.equal(s.tiles[0].cut, true);
  near(s.tiles[0].v, 0.4);
  // The others share the 60 % that are left: 100 units for 0.6, so 900 would take 5.4.
  near(s.times, 5.4 / 0.4);
  near(total(s.tiles), 1);
  near(scale([900, 60, 40], id, { cap: 0.42 }).tiles[0].v, 0.42);
});

test('nothing is cut with two tiles, or without a cap', () => {
  assert.equal(scale([900, 10], id).tiles.some((t) => t.cut), false);
  assert.equal(scale([900, 60, 40], id, { cap: null }).tiles.some((t) => t.cut), false);
});

test('the smallest are enlarged to the least, the empty one included', () => {
  const s = scale([50, 49, 1, 0], id, { cap: null });
  assert.equal(s.small, 2);
  near(s.tiles[2].v, 0.035);
  near(s.tiles[3].v, 0.035);
  near(total(s.tiles), 1);
});

test('with many tiles the least shrinks, so the big ones stay bigger', () => {
  const s = scale([...Array(59).fill(1), 40], id);
  assert.ok(s.tiles[59].v > 10 * s.tiles[0].v);
});

test('paving: the cut one first, nothing leaves the rectangle, none is lost', () => {
  for (const [w, h] of [[800, 400], [300, 600]]) {
    const placed = pave(scale([10, 900, 60, 30], id).tiles, 10, 20, w, h);
    assert.equal(placed.length, 4);
    assert.deepEqual([placed[0].cut, placed[0].x, placed[0].y], [true, 10, 20]);
    near(placed.reduce((a, q) => a + q.w * q.h, 0), w * h);
    for (const q of placed) assert.ok(q.x >= 10 - 1e-6 && q.y >= 20 - 1e-6 && q.x + q.w <= 10 + w + 1e-6 && q.y + q.h <= 20 + h + 1e-6);
  }
});

test('nothing to pave', () => {
  assert.deepEqual(pave(scale([], id).tiles, 0, 0, 100, 100), []);
});
