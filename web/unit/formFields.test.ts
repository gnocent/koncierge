// The fields of the figure « n formes »: how many messages have each, of which type, the partial ones first: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { formFields } from '../src/pages/messages/read/formFields.ts';

const structure = {
  fields: [
    { path: ['orderId'], genre: 'text' }, { path: ['amount'], genre: 'number' }, { path: ['amount'], genre: 'text' },
    { path: ['discount'], genre: 'object' }, { path: ['discount', 'code'], genre: 'text' }, { path: ['tags', '[]'], genre: 'text' },
  ],
  shapes: [[0, 1], [0, 2, 3, 4, 5]],
  changes: [], odd: { messages: 0, median: 0 },
} as never;
const msg = (shape: number | undefined) => ({ shape, value: {} }) as never;
const items = [...Array(97).fill(0).map(() => msg(0)), ...Array(3).fill(0).map(() => msg(1)), msg(undefined)];

test('counts the messages that have each field, partial fields first, types written', () => {
  const r = formFields(items, structure, () => false);
  assert.equal(r.total, 100);
  assert.deepEqual(r.fields.map((f) => [f.field, f.present]), [['discount.code', 3], ['orderId', 100], ['amount', 100]]);
  assert.deepEqual(r.fields[2].types, [{ genre: 'number', n: 97 }, { genre: 'text', n: 3 }]);
});

test('no structure, no field', () => {
  assert.deepEqual(formFields(items, undefined, () => false), { total: 0, fields: [], varied: false });
});

test('documents that vary by nature: the most present first, none is partial', () => {
  const many = { fields: ['a', 'b', 'c', 'd'].map((x) => ({ path: [x], genre: 'text' })), shapes: [[1, 0], [2, 0], [3, 0]], changes: [], odd: { messages: 0, median: 0 } } as never;
  const r = formFields([msg(0), msg(0), msg(1), msg(1), msg(2)], many, () => false);
  assert.equal(r.varied, true);
  assert.deepEqual(r.fields.map((f) => [f.field, f.present]), [['a', 5], ['b', 2], ['c', 2], ['d', 1]]);
  assert.equal(formFields(items, structure, () => false).varied, false);
});
