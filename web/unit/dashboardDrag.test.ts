// Unit tests of the pure drag geometry of the dashboard page: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { DRAG_PX, dragCell, dragSize, liftShift, moveOffset, passed, sizeOffset } from '../src/lib/dashboardDrag.ts';

// 12 columns, cell 50, gap 10: width 12 * 50 + 11 * 10 = 710, pitch 60.
const box = { left: 100, top: 40, width: 710, gap: 10 };
const at = (x: number, y: number) => ({ x, y });

test('threshold: 4 px stays a click, 5 px is a drag, also diagonally', () => {
  assert.equal(DRAG_PX, 5);
  assert.equal(passed(10, 10, 14, 10), false);
  assert.equal(passed(10, 10, 15, 10), true);
  assert.equal(passed(10, 10, 10, 6), false);
  assert.equal(passed(10, 10, 13, 14), true); // 3-4-5
  assert.equal(passed(10, 10, 13, 13), false); // 4.24
});

// The press at (300, 200) on a block at col 3, row 2: its cell starts at (280, 160), the offset is (20, 40).
const from = { col: 3, row: 2 };
const off = moveOffset(box, at(300, 200), from);

test('cell: the offset of the press is the pointer minus the corner of the cell', () => {
  assert.deepEqual(off, at(20, 40));
});

test('cell: half a cell minus 1 px stays, plus 1 px advances', () => {
  const size = { w: 2 };
  assert.deepEqual(dragCell(box, at(329, 229), off, size), { col: 3, row: 2 });
  assert.deepEqual(dragCell(box, at(331, 231), off, size), { col: 4, row: 3 });
  assert.deepEqual(dragCell(box, at(271, 171), off, size), { col: 3, row: 2 });
  assert.deepEqual(dragCell(box, at(269, 169), off, size), { col: 2, row: 1 });
});

test('cell: held at left, right and top edges and at row 15', () => {
  const o = moveOffset(box, at(300, 300), { col: 1, row: 5 });
  const size = { w: 4 };
  assert.deepEqual(dragCell(box, at(-900, 300), o, size), { col: 0, row: 5 });
  assert.deepEqual(dragCell(box, at(900, 300), o, size), { col: 8, row: 5 });
  assert.deepEqual(dragCell(box, at(300, -900), o, size), { col: 1, row: 0 });
  assert.deepEqual(dragCell(box, at(300, 2000), o, size), { col: 1, row: 15 });
});

test('cell: gap 0, grid elsewhere on the screen', () => {
  const flat = { left: 500, top: 300, width: 600, gap: 0 }; // pitch 50
  const o = moveOffset(flat, at(520, 620), { col: 0, row: 4 });
  assert.deepEqual(dragCell(flat, at(620, 570), o, { w: 3 }), { col: 2, row: 3 });
});

test('cell: the grid scrolled by 300 px during the gesture moves the cell by 5 rows, the pointer not having moved', () => {
  const scrolled = { ...box, top: box.top - 300 };
  assert.deepEqual(dragCell(scrolled, at(300, 200), off, { w: 2 }), { col: 3, row: 7 });
  // the block drawn follows the pointer: it is shifted by the scrolled distance, so it stays under the pointer
  assert.deepEqual(liftShift(box, at(300, 200), off, from), at(0, 0));
  assert.deepEqual(liftShift(scrolled, at(300, 200), off, from), at(0, 300));
});

// The handle at the bottom right corner of a block at col 0, row 0, 4 x 2: the corner is at (100 + 4*60 - 10, 40 + 2*60 - 10) = (330, 150).
const bounds = { min: { w: 2, h: 1 }, max: { w: 12, h: 4 } };
const sFrom = { col: 0, row: 0, w: 4, h: 2 };
const sOff = sizeOffset(box, at(325, 145), sFrom);

test('size: the offset of the press is the pointer minus the corner; no move keeps the size', () => {
  assert.deepEqual(sOff, at(-5, -5));
  assert.deepEqual(dragSize(box, at(325, 145), sOff, 0, 0, bounds), { w: 4, h: 2 });
});

test('size: follows the handle, rounded to the pitch', () => {
  assert.deepEqual(dragSize(box, at(325 + 121, 145 + 61), sOff, 0, 0, bounds), { w: 6, h: 3 });
  assert.deepEqual(dragSize(box, at(325 + 29, 145 + 29), sOff, 0, 0, bounds), { w: 4, h: 2 });
  assert.deepEqual(dragSize(box, at(325 - 61, 145 - 31), sOff, 0, 0, bounds), { w: 3, h: 1 });
});

test('size: held within the form bounds and at the right edge of the grid', () => {
  const b = { min: { w: 2, h: 1 }, max: { w: 8, h: 4 } };
  assert.deepEqual(dragSize(box, at(-900, -900), sOff, 0, 0, b), { w: 2, h: 1 });
  assert.deepEqual(dragSize(box, at(1900, 1900), sOff, 0, 0, b), { w: 8, h: 4 });
  const o7 = sizeOffset(box, at(325 + 7 * 60, 145), { col: 7, row: 0, w: 4, h: 2 });
  assert.deepEqual(dragSize(box, at(1900, 145), o7, 7, 0, bounds), { w: 5, h: 2 });
});

test('size: the grid scrolled by 300 px moves the height by 5 rows (up to the bound)', () => {
  const scrolled = { ...box, top: box.top - 300 };
  assert.deepEqual(dragSize(scrolled, at(325, 145), sOff, 0, 0, { min: { w: 2, h: 1 }, max: { w: 12, h: 12 } }), { w: 4, h: 7 });
});
