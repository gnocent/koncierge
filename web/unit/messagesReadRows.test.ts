// What the lines of the reader of messages say: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Message, MessagePage } from '../src/lib/api/messages.ts';
import { factsOf, jsonByDefault } from '../src/pages/messages/read/facts.ts';
import { blindOf, cellOf, chosenOf, columnsOf, isJson, newestFirst, VALUE } from '../src/pages/messages/read/rows.ts';

const msg = (offset: number, more: Partial<Message> = {}): Message => ({
  partition: offset % 3, offset, timestamp: 1000 + offset,
  key: { text: `k-${offset}`, size: 3 }, value: { text: '{}', size: 2, format: 'json' },
  cells: { id: { kind: 'number', text: String(offset) }, currency: { kind: 'string', text: 'EUR' }, 'customer.email': { kind: 'string', text: `${offset}•••@x` } },
  masked: [{ path: 'value.customer.email', rule: 'emails', method: 'partial', category: 'personal' }],
  ...more,
});
const page = (items: Message[], more: Partial<MessagePage> = {}): MessagePage => ({ items, from: 0, next: 0, scanned: items.length, stopped: 'limit', ...more });

test('the columns leave out what is the same everywhere and say what is masked', () => {
  const p = page([msg(1), msg(2)], { columns: [{ path: 'id', count: 2 }, { path: 'currency', count: 2 }, { path: 'customer.email', count: 2 }] });
  const cols = columnsOf(p, factsOf(p));
  assert.deepEqual(cols.map((c) => [c.name, c.head, c.number, c.masked]), [['id', 'id', true, false], ['customer.email', 'email', false, true]]);
});

test('a masked cell says its rule, an absent field is said, a value without fields has one column', () => {
  assert.deepEqual(cellOf(msg(1), 'customer.email'), { kind: 'masked', text: '1•••@x', rule: 'emails', category: 'personal' });
  assert.equal(cellOf(msg(1), 'nope').kind, 'absent');
  assert.equal(cellOf(msg(1, { value_null: true }), 'id').kind, 'tombstone');
  const text = page([msg(1, { cells: undefined, masked: undefined, value: { text: 'hello', size: 5 } })]);
  assert.deepEqual(columnsOf(text, factsOf(text)).map((c) => c.name), [VALUE]);
  assert.deepEqual(cellOf(text.items![0], VALUE), { kind: 'text', text: 'hello' });
});

test('a value hidden whole or unreadable gives no line of fields', () => {
  assert.deepEqual(blindOf(msg(1, { value: { text: '•••', size: 9, reason: 'undecodable' } })), { hidden: true });
  assert.deepEqual(blindOf(msg(1, { masked: [{ path: 'value', rule: 'r', method: 'full', category: 'c' }] })), { hidden: true });
  assert.deepEqual(blindOf(msg(1, { masked: undefined, value: { text: '00ff', size: 2, undecoded: 'unknown schema' } })), { hidden: false, unreadable: true });
  assert.equal(blindOf(msg(1)), null);
});

test('the newest first; the address names the chosen one, else the first to look at', () => {
  const items = newestFirst([msg(1), msg(3, { value: { text: '00', size: 1, undecoded: 'x' } }), msg(5)]);
  assert.deepEqual(items.map((m) => m.offset), [5, 3, 1]);
  const f = factsOf(page(items));
  assert.equal(chosenOf(items, f, `${msg(1).partition}-1`), 2);
  assert.equal(chosenOf(items, f, null), 1);
  assert.equal(chosenOf([msg(5), msg(1)], factsOf(page([msg(5), msg(1)])), null), 0);
  assert.equal(chosenOf(items, f, null, 1), 2);
});

test('nobody having chosen, documents with no common shape and no schema are read as JSON', () => {
  const of = (shapes: (number | undefined)[], more: Partial<Message> = {}) => shapes.map((shape, i) => msg(i, { shape, ...more }));
  const none = { schemas: [], tooMany: false };
  assert.equal(jsonByDefault(of([0, 1, 2, 3, 0]), none), true);
  // Half of them or more of one shape, or no shape at all: the columns.
  assert.equal(jsonByDefault(of([0, 0, 1, 2]), none), false);
  assert.equal(jsonByDefault(of([0, 0, 0, 1]), none), false);
  assert.equal(jsonByDefault(of([undefined, undefined]), none), false);
  // Those with no shape do not count.
  assert.equal(jsonByDefault(of([0, 0, undefined, undefined, undefined]), none), false);
  assert.equal(jsonByDefault(of([undefined]), { schemas: [], tooMany: true }), true);
  assert.equal(jsonByDefault(of([0, 1, 2]), { schemas: [4], tooMany: false }), false);
  assert.equal(jsonByDefault(of([0, 1, 2], { schema_id: 4 }), { schemas: [], tooMany: true }), false);
});

test('a JSON value, broken or not, is one; a text, a tombstone and a value hidden whole are not', () => {
  assert.equal(isJson(msg(1)), true);
  assert.equal(isJson(msg(1, { value: { text: '{"a', size: 3, format: 'text' }, invalid_json: { line: 1, column: 3 } })), true);
  assert.equal(isJson(msg(1, { value: { text: 'hello', size: 5, format: 'text' } })), false);
  assert.equal(isJson(msg(1, { value_null: true })), false);
  assert.equal(isJson(msg(1, { masked: [{ path: 'value', rule: 'all', method: 'full', category: 'personal' }] })), false);
});
