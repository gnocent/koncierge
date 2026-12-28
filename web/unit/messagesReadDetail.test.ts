// The column of the chosen message of the reader: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Message, MessagePage, TableCell } from '../src/lib/api/messages.ts';
import { fieldsOf, found, binaryHeader } from '../src/pages/messages/read/detail.ts';
import { headerBytes, wholeText } from '../src/pages/messages/read/detail.ts';
import { factsOf } from '../src/pages/messages/read/facts.ts';

const msg = (cells: Record<string, TableCell> | undefined, more: Partial<Message> = {}): Message => ({
  partition: 0, offset: 1, timestamp: 1, key: { text: 'k', size: 1 }, value: { text: '{}', size: 2, format: 'json' }, cells, ...more,
});
const facts = factsOf({ items: [], from: 0, next: 0, scanned: 0, stopped: 'end' } as MessagePage);
const s = (text: string): TableCell => ({ kind: 'string', text });

test('300 fields are all there, and searched by their name', () => {
  const m = msg(Object.fromEntries(Array.from({ length: 300 }, (_, i) => [`a.f${i}`, s(`v${i}`)])));
  const all = fieldsOf(m, facts);
  assert.equal(all.length, 300);
  assert.deepEqual(found(all, ' F299 ').map((f) => f.name), ['a.f299']);
});

test('a tombstone, a value hidden whole and an unreadable one give no field', () => {
  const cells = { id: s('1') };
  assert.deepEqual(fieldsOf(msg(cells, { value_null: true }), facts), []);
  assert.deepEqual(fieldsOf(msg(cells, { value: { text: '•••', size: 9, reason: 'undecodable' } }), facts), []);
  assert.deepEqual(fieldsOf(msg(cells, { value: { text: '00', size: 1, undecoded: 'x' } }), facts), []);
});

test('a masked value and a cut one start no filter', () => {
  const m = msg({ 'customer.email': s('a•••@x'), note: { kind: 'string', text: 'long…', truncated: true }, lines: { kind: 'array', count: 4 } }, { masked: [{ path: 'value.customer', rule: 'r', method: 'partial', category: 'c' }] });
  const [email, note, lines] = fieldsOf(m, facts);
  assert.deepEqual([email.kind, email.off, note.off, lines.bare, lines.text], ['masked', 'masked', 'cut', true, '[4]']);
});

test('the whole message is copied as it is shown, a hidden value stays hidden', () => {
  const m = { partition: 2, offset: 41, timestamp: 0, key: { text: 'k', format: 'string', size: 1 }, value: { text: '{"a":"***"}', format: 'json', size: 11 }, headers: { h: 'é' } } as never;
  assert.equal(headerBytes(m), 3);
  assert.deepEqual(JSON.parse(wholeText('c', 't', m)), { cluster: 'c', topic: 't', partition: 2, offset: 41, timestamp: '1970-01-01T00:00:00.000Z', headers: { h: 'é' }, key: 'k', value: { a: '***' } });
});

test('a header that is not text gives its bytes, a text one or a cut one gives none', () => {
  const m = { raw: { headers: { hash: { base64: '//4AAQ==' }, name: { base64: 'YWJj' }, long: { base64: '//4=', truncated: true } } } } as unknown as Parameters<typeof binaryHeader>[0];
  assert.deepEqual([...binaryHeader(m, 'hash')!], [255, 254, 0, 1]);
  assert.equal(binaryHeader(m, 'name'), undefined);
  assert.equal(binaryHeader(m, 'long'), undefined);
  assert.equal(binaryHeader(m, 'none'), undefined);
});

test('the fields are in the order the value writes them, not that of the map of cells', () => {
  const cells = { amount: s('3'), 'customer.id': s('C1'), id: s('O1') };
  const value = { text: '{\n  "id": "O1",\n  "customer": { "id": "C1" },\n  "amount": 3\n}', size: 40, format: 'json' as const };
  assert.deepEqual(fieldsOf(msg(cells, { value }), facts).map((f) => f.name), ['id', 'customer.id', 'amount']);
});
