// The rows of the Notes table: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BoardNote } from '../src/lib/api/flow.ts';
import type { GridObject } from '../src/pages/notes/grid.ts';
import { noteRows, objectRows, sortRows } from '../src/pages/notes/table.ts';

test('the notes to read again first, then the latest saved', () => {
  const n = (id: number, stale = false) => ({ id, updated: id, ...(stale ? { stale: { kind: 'moved' } } : {}) }) as BoardNote;
  assert.deepEqual(noteRows([n(1), n(2), n(3, true)]).map((x) => x.id), [3, 2, 1].map((x) => x));
  assert.deepEqual(noteRows([n(1, true), n(2)]).map((x) => x.id), [1, 2]);
});

test('the objects of one cell, the most pressing first', () => {
  const o = (name: string, level: string, told: string) => ({ name, level, told }) as GridObject;
  const all = [o('a', 'calm', 'none'), o('b', 'alert', 'ok'), o('c', 'alert', 'none'), o('d', 'critical', 'none')];
  assert.deepEqual(objectRows(all, null, null).map((x) => x.name), ['c', 'b', 'd', 'a']);
  assert.deepEqual(objectRows(all, 'alert', 'none').map((x) => x.name), ['c']);
});

test('what is not known stays last, both ways', () => {
  const v = (r: { v?: number }) => r.v;
  const rows = [{ v: 2 }, {}, { v: 1 }];
  assert.deepEqual(sortRows(rows, v, false).map(v), [1, 2, undefined]);
  assert.deepEqual(sortRows(rows, v, true).map(v), [2, 1, undefined]);
});
