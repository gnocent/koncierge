// The lines of the Table of the replicas of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ReplicaRow, ReplicaTopic } from '../src/lib/api/home';
import { tableLines } from '../src/pages/broker/replicas/table.ts';

const r = (id: number, more: Partial<ReplicaRow>): ReplicaRow => ({ id, role: 'leader', others: [5], left: 2, ...more });
const topic = (name: string, family: string, replicas: ReplicaRow[], more: Partial<ReplicaTopic> = {}): ReplicaTopic => ({ topic: name, family, min_isr: 2, replicas, ...more });
const small = topic('a', 'one', [r(0, { size: 10, rate: 1 })]);
const big = topic('b', 'two', [r(1, { size: 30, rate: 4 }), r(0, { role: 'follower', leader: 9, others: [9, 5], size: 70, rate: 50, after: 'closed', left: 1 })]);
const keys = (lines: { key: string }[]) => lines.map((l) => l.key);
const opts = { sort: 'size', down: true, open: new Set<string>(), families: false };

test('a line per topic, the biggest first; the open one carries its partitions in the same order', () => {
  assert.deepEqual(keys(tableLines([small, big], opts)), ['topic:b', 'topic:a']);
  const open = tableLines([small, big], { ...opts, open: new Set(['b']) });
  assert.deepEqual(keys(open), ['topic:b', 'partition:b/0', 'partition:b/1', 'topic:a']);
  assert.deepEqual(keys(tableLines([small, big], { ...opts, sort: 'name', down: false })), ['topic:a', 'topic:b']);
});

test('a copy shows the production of its partition, which no sum counts', () => {
  const [t, copy] = tableLines([big], { ...opts, open: new Set(['b']) });
  assert.equal(t.rate, 4);
  assert.equal(copy.rate, 50);
  assert.equal(copy.copy, true);
  assert.deepEqual([t.replicas, t.leaders, t.brokers], [2, 1, 2]);
});

test('what stays without the broker is not said good when it is not known', () => {
  assert.deepEqual(tableLines([big], opts)[0].stop, { kind: 'closed', n: 1 });
  assert.deepEqual(tableLines([small], opts)[0].stop, { kind: 'stays', n: 2 });
  assert.deepEqual(tableLines([{ ...small, min_isr: undefined }], opts)[0].stop, { kind: 'unread', n: 2 });
  assert.equal(tableLines([topic('c', 'one', [r(0, {})])], opts)[0].size, undefined);
});

test('a crowd is told by family', () => {
  assert.deepEqual(keys(tableLines([small, big], { ...opts, families: true })), ['family:two', 'family:one']);
});

test('under a comparison, what did not change is folded with its number and what left has its line', () => {
  const quiet = topic('q', 'one', [r(0, { growth: 0 }), r(1, { growth: 0 })]);
  const moved = topic('m', 'one', [r(0, { growth: 0 }), r(1, { change: 'arrived', size: 5 })], { gone: [7] });
  const left = topic('x', 'one', [], { gone: [2] });
  const compared = { ...opts, compare: true, fold: true };
  assert.deepEqual(keys(tableLines([quiet, moved, left], compared)), ['topic:m', 'topic:x', 'unchanged:']);
  const all = tableLines([quiet, moved, left], { ...compared, open: new Set(['m']) });
  assert.deepEqual(keys(all), ['topic:m', 'partition:m/1', 'partition:m/7', 'unchanged:m', 'topic:x', 'unchanged:']);
  assert.deepEqual(all[0].changes, { arrived: 1, led: 0, gone: 1 });
  assert.equal(all.at(-1)!.replicas, 2);
  assert.equal(all[2].change, 'gone');
  assert.deepEqual(keys(tableLines([quiet], { ...compared, unfolded: new Set(['']) })), ['unchanged:', 'topic:q']);
  // A growth not measured is not said unchanged.
  assert.deepEqual(keys(tableLines([topic('u', 'one', [r(0, {})])], compared)), ['topic:u']);
  // Without a comparison, a topic whose replicas all left has no line.
  assert.deepEqual(keys(tableLines([left], opts)), []);
});
