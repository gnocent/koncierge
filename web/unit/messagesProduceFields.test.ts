// The lines of the form that a schema gives, and the JSON that they write: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { formOf, jsonOf, MAX_FIELDS, type Field, type Values } from '../src/pages/messages/produce/fields.ts';

const fieldsOf = (type: 'AVRO' | 'JSON', schema: unknown): Field[] => {
  const f = formOf(type, JSON.stringify(schema));
  assert.ok('fields' in f, JSON.stringify(f));
  return f.fields;
};
const why = (type: 'AVRO' | 'JSON' | 'PROTOBUF', schema: unknown) => {
  const f = formOf(type, typeof schema === 'string' ? schema : JSON.stringify(schema));
  return 'asText' in f ? f.asText : 'fields';
};
const record = (fields: unknown[], name = 'r') => ({ type: 'record', name, namespace: 'shop', fields });

const order = record([
  { name: 'id', type: 'long' },
  { name: 'customer', type: record([{ name: 'name', type: 'string' }, { name: 'birth', type: ['null', { type: 'int', logicalType: 'date' }], default: null }], 'Customer') },
  { name: 'status', type: { type: 'enum', name: 'Status', symbols: ['NEW', 'PAID'] } },
  { name: 'note', type: ['null', 'string'], default: null },
  { name: 'items', type: { type: 'array', items: record([{ name: 'sku', type: 'string' }], 'Item') } },
  { name: 'last', type: 'Item' },
  { name: 'total', type: { type: 'bytes', logicalType: 'decimal', precision: 10, scale: 2 } },
]);

test('Avro: nested records, null allowed, enumeration, a name used again', () => {
  const l = fieldsOf('AVRO', order);
  assert.deepEqual(l.map((f) => [f.path, f.depth, f.kind, f.type, f.required, f.nullable]), [
    ['id', 0, 'integer', 'long', true, false],
    ['customer', 0, 'group', 'record', true, false],
    ['customer.name', 1, 'text', 'string', true, false],
    ['customer.birth', 1, 'integer', 'date', false, true],
    ['status', 0, 'enum', 'enum', true, false],
    ['note', 0, 'text', 'string', false, true],
    ['items', 0, 'json', 'array<record>', true, false],
    ['last', 0, 'group', 'record', true, false],
    ['last.sku', 1, 'text', 'string', true, false],
    ['total', 0, 'text', 'decimal', true, false],
  ]);
  assert.deepEqual(l[4].options, ['NEW', 'PAID']);
  assert.equal(l[5].fallback, 'null');
});

test('a long of 19 digits keeps them all, the order is the schema’s', () => {
  const l = fieldsOf('AVRO', order);
  const values: Values = { total: '12.50', id: '9223372036854775807', 'customer.name': '', 'customer.birth': '2026-11-13', status: 'PAID', note: null, items: '[{"sku":"a","n":1234567890123456789}]', 'last.sku': 'x' };
  assert.equal(jsonOf(l, values), '{"id":9223372036854775807,"customer":{"name":"","birth":"2026-11-13"},"status":"PAID","note":null,"items":[{"sku":"a","n":1234567890123456789}],"last":{"sku":"x"},"total":"12.50"}');
  // Left out: the default or the refusal of the server. A group that must be there is written empty.
  assert.equal(jsonOf(l, {}), '{"customer":{},"last":{}}');
  // What does not fit goes as typed, to be refused by its path.
  assert.equal(jsonOf(l, { id: '012', items: '[oops' }), '{"id":"012","customer":{},"items":"[oops","last":{}}');
});

test('JSON Schema: required, nullable, nested, a $ref of the document, enumerations', () => {
  const l = fieldsOf('JSON', {
    type: 'object', required: ['id', 'who'],
    properties: {
      id: { type: 'integer' }, who: { $ref: '#/definitions/who' }, score: { type: ['number', 'null'] }, flag: { type: 'boolean' },
      at: { type: 'string', format: 'date-time' }, tags: { type: 'array', items: { type: 'string' } },
      level: { type: 'integer', enum: [1, 2] }, color: { anyOf: [{ type: 'null' }, { enum: ['red'] }] },
    },
    definitions: { who: { type: 'object', properties: { name: { type: 'string', default: 'x' } } } },
  });
  assert.deepEqual(l.map((f) => [f.path, f.kind, f.type, f.required, f.nullable]), [
    ['id', 'integer', 'integer', true, false],
    ['who', 'group', 'object', true, false],
    ['who.name', 'text', 'string', false, false],
    ['score', 'number', 'number', false, true],
    ['flag', 'boolean', 'boolean', false, false],
    ['at', 'text', 'date-time', false, false],
    ['tags', 'json', 'array<string>', false, false],
    ['level', 'integer', 'integer', false, false],
    ['color', 'enum', 'enum', false, true],
  ]);
  assert.deepEqual([l[7].options, l[8].options], [['1', '2'], ['red']]);
  assert.equal(jsonOf(l, { id: '9007199254740993', score: '-1.5e3', flag: 'false', level: '2', color: 'red', 'who.name': '' }), '{"id":9007199254740993,"who":{},"score":-1.5e3,"flag":false,"level":2,"color":"red"}');
});

test('written as text: what the form cannot hold', () => {
  const one = (type: unknown) => record([{ name: 'a', type }]);
  const many = (n: number) => record(Array.from({ length: n }, (_, i) => ({ name: `f${i}`, type: 'string' })));
  assert.equal(why('PROTOBUF', 'syntax = "proto3";'), 'protobuf');
  assert.equal(why('AVRO', one(['string', 'long'])), 'union');
  assert.equal(why('AVRO', one(['null', 'string', 'long'])), 'union');
  assert.equal(why('AVRO', one({ type: 'map', values: 'string' })), 'map');
  assert.equal(why('AVRO', many(MAX_FIELDS)), 'fields');
  assert.equal(why('AVRO', many(MAX_FIELDS + 1)), 'many');
  assert.equal(why('AVRO', '"string"'), 'root');
  assert.equal(why('AVRO', record([{ name: 'next', type: ['null', 'r'] }])), 'recursive');
  assert.equal(why('AVRO', one('other.Type')), 'reference');
  assert.equal(why('AVRO', 'not json'), 'unreadable');
  assert.equal(why('JSON', { type: 'string' }), 'root');
  assert.equal(why('JSON', { properties: { a: { $ref: 'other.json' } } }), 'reference');
  assert.equal(why('JSON', { properties: { a: { oneOf: [{ type: 'string' }, { type: 'integer' }] } } }), 'union');
  assert.equal(why('JSON', { properties: { a: { type: 'object', additionalProperties: { type: 'string' } } } }), 'map');
});
