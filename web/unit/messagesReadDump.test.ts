// The hexadecimal dump of the chosen message: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { dumpOf, FIRST, printable, schemaIdOf } from '../src/pages/messages/read/dump.ts';

const line = (b: Uint8Array) => dumpOf(b, FIRST).map((l) => `${l.at}  ${l.parts.map((p) => p.text).join('')}${l.pad}  ${l.text}`);

test('eight bytes a line, in hexadecimal and as text', () => {
  assert.deepEqual(line(new TextEncoder().encode('{"order_id"')), ['0000  7b 22 6f 72 64 65 72 5f  {"order_', '0008  69 64 22           ' + '      id"']);
});

test('the header of the registry is marked, and gives the identifier of the schema', () => {
  const b = Uint8Array.from([0, 0, 0, 0, 99, 1]);
  const [first] = dumpOf(b, FIRST);
  assert.deepEqual(first.parts.filter((p) => p.mark).map((p) => [p.mark, p.text]), [['mg', '00'], ['id', '00 00 00 63']]);
  assert.equal(schemaIdOf(b), 99);
  assert.equal(schemaIdOf(Uint8Array.from([123, 0, 0, 0, 99])), null);
});

test('the first 128 bytes, then all of them', () => {
  const b = new Uint8Array(300);
  assert.equal(dumpOf(b, FIRST).at(-1)!.at, '0078');
  assert.equal(dumpOf(b, b.length).at(-1)!.at, '0128');
  assert.equal(printable(Uint8Array.from([0, 1])), null);
  assert.equal(printable(new TextEncoder().encode('é1')), 'é1');
});
