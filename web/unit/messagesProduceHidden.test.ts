import { test } from 'node:test';
import assert from 'node:assert/strict';
import { withoutContent } from '../src/pages/messages/produce/hidden.ts';

const say = (n: number) => `<${n} o>`;
const call = (body: object) => JSON.stringify(body, null, 2);

test('key, value and header values are hidden, counted in UTF-8 bytes; the rest stays', () => {
  const body = { kind: 'message.produce', topic: 't', fingerprint: 'ab', messages: [{ key: 'cle-1', value: 'été', headers: { 'trace-id': 'abc', vide: '' } }] };
  const out = JSON.parse(withoutContent(call(body), say));
  assert.deepEqual(out, { kind: 'message.produce', topic: 't', fingerprint: 'ab', messages: [{ key: '<5 o>', value: '<5 o>', headers: { 'trace-id': '<3 o>', vide: '' } }] });
});

test('a message without key stays without key; a call without content is rewritten identical', () => {
  const body = { kind: 'message.produce', topic: 't', messages: [{ value: 'x' }] };
  assert.deepEqual(JSON.parse(withoutContent(call(body), say)).messages, [{ value: '<1 o>' }]);
  const plain = call({ kind: 'offsets.reset', group: 'g' });
  assert.equal(withoutContent(plain, say), plain);
});
