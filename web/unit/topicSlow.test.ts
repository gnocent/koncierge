import { test } from 'node:test';
import assert from 'node:assert/strict';
import { writesCase } from '../e2e/writes-cases.ts';
import { topicSlow } from '../src/lib/writes/topicSlow.ts';

const AT = Date.UTC(2026, 11, 28, 13, 0);
const parts = (leaders: number[], copies: number[][]) => leaders.map((leader, i) => ({ leader, replicas: copies[i] }));
// Four partitions: two have a copy on broker 5, one is led by broker 3.
const topic = parts([1, 3, 6, 7], [[1, 2, 3], [3, 4, 5], [6, 5, 8], [7, 8, 9]]);

test('a cause named at the copies: the partitions of the topic that have a copy on it', () => {
  const s = topicSlow(writesCase('slow', AT), topic);
  assert.deepEqual(s && { ...s, since: 0 }, { kind: 'named', broker: 5, since: 0, n: 2, total: 4 });
  assert.equal(s?.since, AT - 160 * 60_000);
});

test('a cause that holds no copy of the topic: the slow brokers that lead its partitions, or nothing', () => {
  const s = topicSlow(writesCase('slow', AT), parts([3, 10], [[3, 4, 1], [10, 11, 12]]));
  assert.equal(s?.kind, 'led');
  assert.deepEqual(s?.kind === 'led' && s.brokers, [3]);
  assert.equal(topicSlow(writesCase('slow', AT), parts([10, 11], [[10, 11, 12], [11, 12, 10]])), null);
});

test('no broker named: every slow broker that leads a partition counts', () => {
  const s = topicSlow(writesCase('unnamed', AT), topic);
  assert.deepEqual(s && s.kind === 'led' && [s.brokers, s.n, s.total], [[1, 3, 6, 7], 4, 4]);
});

test('one slow broker alone', () => {
  const s = topicSlow(writesCase('queue', AT), topic);
  assert.deepEqual(s && s.kind === 'led' && [s.brokers, s.n], [[3], 1]);
});

test('nothing when writes are fine, quiet, unknown, high or not read, or when the topic has no partition', () => {
  for (const k of ['calm', 'quiet', 'unknown', 'high', 'silent', 'none'] as const) assert.equal(topicSlow(writesCase(k, AT), topic), null, k);
  assert.equal(topicSlow(null, topic), null);
  assert.equal(topicSlow(writesCase('slow', AT), []), null);
  assert.equal(topicSlow(writesCase('slow', AT), null), null);
});
