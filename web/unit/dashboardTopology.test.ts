// Unit tests of the layout of the form topology: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { blockMax, curveTop, layoutTopology, tileDetail, tileGrid, tileOrigin } from '../src/lib/dashboardTopology.ts';

test('4x3 (440 x 309), 3 racks of 4 brokers: four tanks stacked, narrow gaps and margins, a footer', () => {
  const fs = layoutTopology(440, 309, [4, 4, 4]);
  assert.equal(fs.length, 3);
  const f = fs[0];
  assert.ok(Math.abs(f.w - 141.33) < 0.01);
  assert.equal(f.margin, 8);
  assert.equal(f.footer, true);
  assert.equal(f.tiles.cols, 1);
  assert.equal(f.tiles.rows, 4);
  assert.equal(f.tiles.detail, 'tank');
  assert.equal(f.tiles.curve, false);
  assert.ok(Math.abs(fs[1].x - (f.w + 8)) < 1e-9);
});

test('6x3 (670 x 309), 3 racks of 4 brokers: 2 x 2 cases, with a footer, no curve', () => {
  const fs = layoutTopology(670, 309, [4, 4, 4]);
  const f = fs[0];
  assert.equal(f.margin, 12);
  assert.equal(f.footer, true);
  assert.equal(f.tiles.cols, 2);
  assert.equal(f.tiles.rows, 2);
  assert.equal(f.tiles.detail, 'case');
  assert.equal(f.tiles.curve, false);
  assert.ok(Math.abs(fs[1].x - (f.w + 12)) < 1e-9);
});

test('36 brokers in 6x3, 12 a rack: dots, 3 columns of 4 rows', () => {
  const f = layoutTopology(670, 309, [12, 12, 12])[0];
  assert.equal(f.tiles.cols, 3);
  assert.equal(f.tiles.rows, 4);
  assert.equal(f.tiles.detail, 'dot');
});

test('12x4 (1360 x 424), 3 racks of 4 brokers: cases wide enough for their curve', () => {
  const f = layoutTopology(1360, 424, [4, 4, 4])[0];
  assert.equal(f.tiles.cols, 2);
  assert.equal(f.tiles.detail, 'case');
  assert.ok(f.tiles.tileW >= 120 && f.tiles.curve);
});

test('the footer wants a frame of 120 and a block of 280', () => {
  assert.equal(layoutTopology(120, 300, [2])[0].footer, true);
  assert.equal(layoutTopology(119, 300, [2])[0].footer, false);
  assert.equal(layoutTopology(600, 279, [2])[0].footer, false);
});

test('the detail by size of tile, at the thresholds', () => {
  assert.equal(tileDetail(84, 96), 'case');
  assert.equal(tileDetail(83.9, 96), 'tank');
  assert.equal(tileDetail(84, 95.9), 'tank');
  assert.equal(tileDetail(64, 50), 'tank');
  assert.equal(tileDetail(63.9, 50), 'dot');
  assert.equal(tileDetail(64, 49.9), 'dot');
});

test('a single broker, an empty rack, no rack, a null body: nothing negative, no NaN', () => {
  assert.deepEqual(layoutTopology(300, 300, []), []);
  const g = tileGrid(1, 100, 100);
  assert.equal(g.cols, 1);
  assert.equal(g.rows, 1);
  assert.equal(tileGrid(0, 100, 100).rows, 1);
  const z = layoutTopology(0, 0, [3, 0])[1];
  assert.ok(z.w >= 0 && z.inner.w >= 0 && z.inner.h >= 0 && Number.isFinite(z.tiles.tileW));
});

test('the origin of the tiles runs row by row inside the frame', () => {
  const f = layoutTopology(670, 309, [4])[0];
  const a = tileOrigin(f, 0);
  const b = tileOrigin(f, 1);
  const c = tileOrigin(f, 2);
  assert.equal(a.x, f.inner.x);
  assert.equal(a.y, f.inner.y);
  assert.ok(Math.abs(b.x - (a.x + f.tiles.tileW + 8)) < 1e-9 && b.y === a.y);
  assert.ok(c.x === a.x && Math.abs(c.y - (a.y + f.tiles.tileH + 8)) < 1e-9);
});

test('the curve of a disk runs from 0 to the capacity of its broker, the others from 0 to the strongest point of the block', () => {
  // 392 GiB used at 19 %: the top is the capacity, so a point at 392 GiB sits at 19 % of the height.
  const top = curveTop({ value: 392, share: 0.19, points: [{ v: 391 }, { v: 392 }] }, true, 800);
  assert.ok(Math.abs(392 / top - 0.19) < 1e-9);
  assert.equal(curveTop({ value: 76, share: 0.1, points: [{ v: 76 }] }, false, 693), 693);
  assert.equal(blockMax([{ points: [{ v: 76 }, { v: 80 }] }, { points: [{ v: 693 }] }, { points: null }, {}]), 693);
});

test('a disk without a known capacity falls back on the strongest point of the block, and nothing to scale gives 0', () => {
  assert.equal(curveTop({ value: 392, points: [{ v: 392 }] }, true, 800), 800);
  assert.equal(curveTop({ value: 0, share: 0, points: [{ v: 0 }] }, true, 0), 0);
  assert.equal(blockMax([]), 0);
});
