// What the new reader says again of the old one. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Message } from '../src/lib/api/messages.ts';
import { costLevel, marksOf, otherPartition, unknownIn } from '../src/pages/messages/read/back.ts';

const m = (offset: number, more: Record<string, unknown> = {}) => ({ partition: 0, offset, value: {}, ...more }) as unknown as Message;
const lost = (offset: number, schema_id: number) => m(offset, { schema_id, value: { undecoded_why: 'message', undecoded: `schema ${schema_id} is not in the Schema Registry` } });

test('an identifier that the context does not have is said once, with its messages', () => {
  assert.deepEqual(unknownIn([lost(1, 7), lost(2, 7), lost(3, 9), m(4)], '.ctx').map((u) => [u.m.schema_id, u.n]), [[7, 2], [9, 1]]);
  assert.deepEqual(unknownIn([lost(1, 7)], ''), []);
});

test('a line says the next message of the group, an old version of its schema and a masked value', () => {
  const v = (version: number) => ({ schema: { id: version, type: 'AVRO', subject: 's', version } });
  const marks = marksOf([m(1, { value: v(1) }), m(2, { value: v(2), masked: [{ path: 'value.a' }] }), m(3, { masked: [{ path: 'key' }] })], { partition: 0, offset: 2 });
  assert.deepEqual([...marks], [['0-1', ['old']], ['0-2', ['next', 'masked']]]);
});

test('a key has a second partition only when librdkafka puts it elsewhere', () => {
  assert.equal(otherPartition(3, 5), 5);
  assert.equal(otherPartition(3, 3), undefined);
  assert.equal(otherPartition(undefined, 5), undefined);
});

test('the weight of a reading has three steps, and none when the volume is not known', () => {
  assert.deepEqual([0, 1_048_576, 16_777_216].map(costLevel), ['low', 'mid', 'high']);
  assert.equal(costLevel(undefined), undefined);
});
