import test from 'node:test';
import assert from 'node:assert/strict';
import { timeLines, type TimeWords } from '../src/pages/broker/replicas/time.ts';

const words: TimeWords = { say: (v) => `${v}`, size: (v) => `${v}o`, time: () => '10:42', t: (k, v) => `${k}${v ? ` ${Object.values(v).join(' ')}` : ''}`, others: (n) => `${n} others` };
const topic = (name: string, family: string, ...roles: string[]) => ({ topic: name, family, replicas: roles.map((role, id) => ({ id, role, others: [], left: 2, size: 10 })) }) as never;
const row = (key: string, more: object) => ({ key, kind: 'topic', topics: 1, replicas: 2, values: [1, 2], now: 2, max: 2, ...more }) as never;

test('a line says what is late, else what its axis is measured against', () => {
  const topics = [topic('a', 'f', 'out_of_isr', 'leader'), topic('b', 'f', 'leader', 'follower')];
  const [a, b] = timeLines([row('a', { out_from: 5 }), row('b', {})], topics, 'growth', words);
  assert.deepEqual([a.key, a.right, a.rightTone], ['topic/a', 'brep.time.lateOut 1 10:42', 'bad']);
  assert.deepEqual([b.right, b.rightTone], ['brep.time.of 20o', '']);
});

test('nothing led is not nothing measured, and the last line holds what no other names', () => {
  const topics = [topic('a', 'f', 'follower'), topic('b', 'g', 'out_of_isr')];
  const [a, rest] = timeLines([row('a', { values: undefined, now: undefined }), row('', { kind: 'others', topics: 1 })], topics, 'produced', words);
  assert.deepEqual([a.value, a.right], ['–', '']);
  assert.deepEqual([rest.key, rest.name, rest.right], ['others', '1 others', 'brep.time.lateOnly 1']);
  const [c] = timeLines([row('a', { values: [null, null], now: undefined, max: undefined })], topics, 'size', words);
  assert.equal(c.value, 'brep.draw.unmeasured');
});
