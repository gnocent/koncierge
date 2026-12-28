import assert from 'node:assert/strict';
import { test } from 'node:test';
import { formOf } from '../src/pages/messages/produce/fields.ts';
import { encodingLacking, keptAsText, onLines, pasted, schemaUnsaid, sentValue, valuesFrom } from '../src/pages/messages/produce/paste.ts';

test('an object, a list and lines each give their messages, as written', () => {
  assert.deepEqual(pasted(' {"id": 9223372036854775807} ', 100), { values: ['{"id": 9223372036854775807}'], more: 0 });
  assert.deepEqual(pasted('[{"a":"x],{\\"y"}, {"a":[1,2]}, 3]', 100), { values: ['{"a":"x],{\\"y"}', '{"a":[1,2]}', '3'], more: 0 });
  assert.deepEqual(pasted('{"a":1}\n\n{"a":2}\n', 100), { values: ['{"a":1}', '{"a":2}'], more: 0 });
});

test('past the most, the rest is counted', () => {
  const got = pasted(`[${Array.from({ length: 101 }, (_, i) => i).join(',')}]`, 100);
  assert.ok('values' in got && got.values.length === 100 && got.more === 1);
});

test('a text that is not JSON says its line', () => {
  assert.deepEqual(pasted('{"a":1}\nnope', 100), { fault: 'json', line: 2 });
  assert.deepEqual(pasted('  ', 100), { fault: 'empty' });
  assert.deepEqual(pasted('[]', 100), { fault: 'empty' });
});

test('the lines of a schema show the values', () => {
  const form = formOf('AVRO', JSON.stringify({ type: 'record', name: 'r', fields: [{ name: 'id', type: 'long' }, { name: 'name', type: 'string' }, { name: 'c', type: ['null', { type: 'record', name: 'c', fields: [{ name: 'at', type: 'long' }] }] }] }));
  assert.ok('fields' in form);
  assert.deepEqual(valuesFrom(form.fields, '{"name":"a\\":b","id":9223372036854775807,"c":{"at":5},"other":1}'), { name: 'a":b', id: '9223372036854775807', 'c.at': '5' });
});

const avro = (fields: unknown[]) => {
  const form = formOf('AVRO', JSON.stringify({ type: 'record', name: 'r', fields }));
  assert.ok('fields' in form);
  return form.fields;
};
const draft = (value: string) => ({ id: 0, key: 'k', value, headers: '', values: {}, open: true });

test('the lines are computed again from the value written, for any new schema', () => {
  const d = onLines(avro([{ name: 'id', type: 'long' }]), { ...draft('{"id":1}'), values: {} });
  assert.deepEqual([d.asText, d.values], [false, { id: '1' }]);
  const next = onLines(avro([{ name: 'id', type: 'string' }]), d);
  assert.deepEqual([next.asText, next.value], [true, '{"id":1}']);
});

test('a value the lines cannot hold stays a text, and says why', () => {
  const fields = avro([{ name: 'id', type: 'long' }, { name: 'c', type: { type: 'record', name: 'c', fields: [{ name: 'at', type: 'long' }] } }]);
  assert.deepEqual(keptAsText(fields, '{"id":1,"note":"x","c":{"at":2,"b":3}}'), { kind: 'unknown', paths: ['note', 'c.b'] });
  assert.deepEqual(keptAsText(fields, '{"id":"5"}'), { kind: 'other', paths: ['id'] });
  assert.deepEqual(keptAsText(fields, '{"id":1,"c":7}'), { kind: 'other', paths: ['c'] });
  assert.deepEqual(keptAsText(fields, '{"id":'), { kind: 'json' });
  assert.deepEqual(keptAsText(fields, '[1]'), { kind: 'json' });
  assert.equal(keptAsText(fields, ' {"id": 9223372036854775807, "c": {"at": 2}} '), null);
  assert.equal(keptAsText(fields, ''), null);
  const d = onLines(fields, draft('{"id":1,"note":"x"}'));
  assert.deepEqual([d.asText, d.value], [true, '{"id":1,"note":"x"}']);
});

test('a key alone on a schema writes what the empty lines write', () => {
  const fields = avro([{ name: 'id', type: 'long' }]);
  assert.equal(sentValue(fields, draft('')).value, '{}');
  assert.equal(sentValue(fields, { ...draft(''), key: '' }).value, '');
  assert.equal(sentValue(null, draft('')).value, '');
});

test('a copy of an encoded message wants the same encoding', () => {
  const needs = { value: { id: 4, type: 'AVRO' as const, subject: 's-value' } };
  const text = { format: 'text' as const, schema: null };
  const lacking = (value: Parameters<typeof encodingLacking>[1]) => encodingLacking([{ ...draft('{}'), needs }], value, text)?.role;
  assert.equal(lacking(text), 'value');
  assert.equal(lacking({ format: 'avro', schema: { subject: 'other', latest: true } }), 'value');
  assert.equal(lacking({ format: 'avro', schema: { subject: 's-value', latest: true } }), undefined);
  assert.equal(encodingLacking([{ ...draft('{}'), needs: { key: { id: 1, type: 'PROTOBUF' as const } } }], text, text)?.role, 'key');
});

test('a Protobuf value copied is written once its subject is picked', () => {
  const needs = { value: { id: 1, subject: 'p-value', type: 'PROTOBUF' as const } };
  const chosen = { format: 'protobuf' as const, schema: { subject: 'p-value', latest: true } };
  assert.equal(encodingLacking([{ needs }], chosen, { format: 'text', schema: null }), null);
});

test('an encoded format without its schema is not written as a text', () => {
  const text = { format: 'text' as const, schema: null };
  const json = { format: 'json' as const, schema: null };
  assert.equal(schemaUnsaid(json, text), null);
  assert.equal(schemaUnsaid({ format: 'avro', schema: null }, text), 'value');
  assert.equal(schemaUnsaid(text, { format: 'jsonschema', schema: null }), 'key');
  assert.equal(schemaUnsaid({ format: 'avro', schema: { subject: 's-value', latest: true } }, text), null);
});
