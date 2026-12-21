// Unit tests of the geometry of the mini-map of "Place": `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { placeMap } from '../src/lib/dashboardPlaceMap.ts';

test('an empty board and the new block', () => {
  const m = placeMap([{ id: 'new', col: 0, row: 0, w: 4, h: 3 }], 'new', [], undefined, 400);
  assert.equal(m.rects.length, 1);
  assert.equal(m.rects[0].kind, 'current');
  assert.equal(m.rows, 3);
  assert.ok(m.rects[0].w > 0 && m.rects[0].x === 0 && m.rects[0].y === 0);
  assert.ok(m.height <= 120);
});

test('16 rows fit in 120 px: the cell shrinks', () => {
  const m = placeMap([{ id: 'a', col: 0, row: 0, w: 12, h: 16 }], 'a', [], undefined, 600);
  assert.equal(m.rows, 16);
  assert.ok(m.height <= 120);
  assert.ok(m.cell < 14);
});

test('a shortened block carries "before → after"', () => {
  const cells = [
    { id: 'a', col: 0, row: 0, w: 6, h: 3 },
    { id: 'n', col: 6, row: 0, w: 6, h: 3 },
    { id: 'z', col: 0, row: 3, w: 6, h: 2 },
  ];
  const m = placeMap(cells, 'n', ['a'], { a: 4 }, 400);
  const by = Object.fromEntries(m.rects.map((r) => [r.id, r]));
  assert.equal(by.a.kind, 'shortened');
  assert.equal(by.a.label, '4 → 3');
  assert.equal(by.n.kind, 'current');
  assert.equal(by.z.kind, 'other');
  assert.equal(by.z.label, undefined);
});
