import assert from 'node:assert/strict';
import { test } from 'node:test';
import { keptColumns, keptPrevious, lastHandled, oldestFirst, ordered, toggled } from '../src/pages/messages/read/tools.ts';
import { sides } from '../src/lib/messages/compare.ts';

const column = (name: string) => ({ name, head: name, number: false, masked: false });

test('the order of the lines', () => {
  const items = [{ size: 1 }, { size: 3 }, {}];
  assert.equal(ordered(items, 'written'), items);
  assert.deepEqual(ordered(items, 'size'), [{ size: 3 }, { size: 1 }, {}]);
});

test('the columns kept by the person', () => {
  const all = [column('a'), column('b')];
  assert.deepEqual(keptColumns(all, null), all);
  assert.deepEqual(keptColumns(all, ['gone']), all);
  assert.deepEqual(keptColumns(all, ['b']), [all[1]]);
  assert.deepEqual(toggled(['a'], 'b'), ['a', 'b']);
  assert.deepEqual(toggled(['a'], 'a'), ['a']);
});

const at = (partition: number, offset: number, shape?: number) => ({ partition, offset, ...(shape === undefined ? {} : { shape }) });

test('the last one handled: what the group reads next, and the one below it in its partition', () => {
  const items = [at(0, 4), at(1, 2), at(0, 3), at(0, 1)];
  assert.deepEqual(lastHandled(items, 0, 3), { low: items[3], blocking: items[2] });
  assert.equal(lastHandled(items, 0, 1), null, 'nothing below it');
  assert.equal(lastHandled(items, 0, 2), null, 'not read');
  assert.equal(lastHandled(items, 0, undefined), null, 'position unknown');
});

test('the previous one kept: before the first change of form, one that has a form', () => {
  const items = [at(0, 7, 1), at(0, 6), at(0, 4, 0), at(1, 5, 0)];
  assert.deepEqual(keptPrevious(items, { partition: 0, offset: 7 }), { low: items[2], blocking: items[0] });
  assert.equal(keptPrevious(items, { partition: 1, offset: 5 }), null);
  assert.equal(keptPrevious(items, undefined), null);
});

test('a pair ticked by hand reads from the oldest to the newest', () => {
  const m = (partition: number, offset: number, timestamp: number) => ({ partition, offset, timestamp });
  assert.deepEqual(oldestFirst([m(0, 7, 20), m(0, 6, 10)]).map((x) => x.offset), [6, 7]);
  assert.deepEqual(oldestFirst([m(1, 3, 10), m(1, 2, 10)]).map((x) => x.offset), [2, 3], 'the same date: by offset');
});

test('compare: the quotes of a text stay only where they alone tell it from a number', () => {
  assert.deepEqual(sides('"pending"', '"rejected"'), ['pending', 'rejected']);
  assert.deepEqual(sides('1840.50', '"1840.50"'), ['1840.50', '"1840.50"']);
  assert.deepEqual(sides('"a"', '"a"'), ['a', 'a']);
  assert.deepEqual(sides(null, '"a"'), [null, 'a']);
});
