import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerReplicas } from '../src/lib/api/home';
import { adviceOf, moveBody } from '../src/pages/broker/replicas/detail.ts';

const data = (more: Partial<BrokerReplicas> = {}, summary: Partial<BrokerReplicas['summary']> = {}): BrokerReplicas =>
  ({ state: 'up', summary: { replicas: 4, late: 0, offline: 0, closed: 0, ...summary }, topics: [], ...more }) as BrokerReplicas;

test('a move names one partition and never the whole broker', () => {
  const advice = [{ code: 'move' as const, topic: 'a', partition: 0, from: 3, to: 5 }];
  assert.deepEqual(moveBody(advice, 3, 'a', 0), { kind: 'placement.move', parts: [{ topic: 'a', partitions: [0] }], from: [3], brokers: [5] });
  // Another partition than the one advised: the operator chooses the broker.
  assert.deepEqual(moveBody(advice, 3, 'a', 2), { kind: 'placement.move', parts: [{ topic: 'a', partitions: [2] }], from: [3] });
});

test('the tab says only what a stop would cost: what to do about the broker is said by the server', () => {
  const keys = (d: BrokerReplicas, crowd = false) => adviceOf(d, crowd).say.map((s) => s.key);
  assert.deepEqual(keys(data()), []);
  assert.deepEqual(keys(data({}, { closed: 2 })), ['brep.side.wouldStop.closed']);
  assert.deepEqual(keys(data({}, { late: 1, late_source: 5, keep: [5, 10] })), ['brep.side.keep']);
  assert.deepEqual(keys(data({}, { late: 1, keep: [5] }), true), []);
});

test('a broker gone: the partitions left without a copy have their own sentence, and the count is not the plural', () => {
  const replicas = [{ id: 0, left: 0 }, { id: 1, left: 2 }, { id: 2, left: 2 }];
  const say = adviceOf({ state: 'lost', summary: {}, topics: [{ replicas }] } as never, false).say;
  assert.deepEqual(say, [{ key: 'brep.side.noCopy', vars: { count: 1 }, n: 1 }, { key: 'brep.side.fewCopies', vars: { count: 2, k: 2 }, n: 2 }]);
});
