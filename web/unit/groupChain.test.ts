// Unit tests of the chain of a group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Position } from '../src/lib/api/groups.ts';
import { buildChain, chainSentence } from '../src/lib/groupChain.ts';

const ctx = {
  members: {
    a: { client_id: 'a', client_host: 'h2' },
    b: { client_id: 'b', client_host: 'h1' },
    c: { client_id: 'c', client_host: 'h1' },
  },
  brokers: { '1': { rack: 'z2' }, '2': { rack: 'z1' }, '3': {} },
};
const p = (partition: number, member: string, leader: number | undefined, rate?: number, lag = 0): Position => ({ topic: 't', partition, member, leader, rate, lag });
const keys = (ns: { key: string }[]) => ns.map((n) => n.key);

test('order: members by machine then rate, brokers by rack then rate, partitions by member then rate', () => {
  const ps = [p(0, 'a', 1, 10), p(1, 'b', 2, 5), p(2, 'c', 2, 30), p(3, 'c', 3, 1), p(4, 'b', 1, 2)];
  const c = buildChain(ps, ctx, { usual: 10 });
  assert.deepEqual(keys(c.machines), ['h1', 'h2']);
  assert.deepEqual(keys(c.members), ['c', 'b', 'a']);
  assert.deepEqual(keys(c.partitions), ['t/2', 't/3', 't/1', 't/4', 't/0']);
  assert.deepEqual(keys(c.brokers), ['2', '1', '3']); // z1, z2, no rack
  assert.deepEqual(c.brokers.map((b) => b.rack), [0, 1, -1]);
  assert.equal(c.weighted, true);
  assert.equal(c.total, 48);
  assert.equal(c.links[1].find((l) => l.to === 't/2')!.tier, 0);
});

test('weight 1 per partition without a rate', () => {
  const c = buildChain([p(0, 'a', 1), p(1, 'b', 2)], ctx);
  assert.equal(c.weighted, false);
  assert.deepEqual(c.partitions.map((n) => n.value), [1, 1]);
  assert.equal(c.links[1][0].tier, null);
});

test('unknown rack of a broker and no leader', () => {
  const c = buildChain([p(0, 'a', 9, 1), p(1, 'a', undefined, 1)], ctx);
  assert.deepEqual(c.brokers.map((b) => [b.key, b.rack]), [['9', -1], ['', -1]]);
});

test('beyond 60 partitions, a member folds into one node; the sentence is unchanged', () => {
  const ps = Array.from({ length: 70 }, (_, i) => p(i, i < 40 ? 'a' : 'b', i % 2 ? 1 : 2, i === 0 ? 1000 : 1, i === 5 ? 100000 : 0));
  const c = buildChain(ps, ctx, { usual: 10 });
  assert.deepEqual(c.partitions.map((n) => n.label), ['40 partitions', '30 partitions']);
  assert.equal(c.partitions[0].tier, 4);
  assert.equal(c.links[2].filter((l) => l.from === 'a#fold').length, 2);
  assert.deepEqual(chainSentence(ps, {})?.parts, [{ topic: 't', partition: 0 }]);
});

test('sentence: fewest partitions carrying half the read rate', () => {
  const ps = [p(0, 'a', 1, 60), p(1, 'a', 1, 20), p(2, 'a', 1, 10), p(3, 'a', 1, 10), p(4, 'a', 1, 0)];
  assert.deepEqual(chainSentence(ps, {}), { k: 1, parts: [{ topic: 't', partition: 0 }], share: 0.6 });
});

test('sentence: absent if partial, filtered, k too large or fewer than 4 partitions', () => {
  const ps = [p(0, 'a', 1, 60), p(1, 'a', 1, 20), p(2, 'a', 1, 10), p(3, 'a', 1, 10)];
  assert.ok(chainSentence(ps, {}));
  assert.equal(chainSentence(ps, { partial: true }), null);
  assert.equal(chainSentence(ps, { filtered: true }), null);
  assert.equal(chainSentence(ps.slice(0, 3), {}), null);
  assert.equal(chainSentence(ps.map((x) => ({ ...x, rate: 10 })), {}), null); // k = 2 > 1
});

test('a stopped partition (a lag, no read) is kept, with its member and machine, which take its lag step', () => {
  const c = buildChain([p(0, 'a', 1, 10, 0), p(1, 'b', 2, 0, 5000)], ctx, { usual: 10 });
  assert.ok(keys(c.partitions).includes('t/1'));
  assert.deepEqual(keys(c.members).sort(), ['a', 'b']);
  assert.ok(c.members.find((n) => n.key === 'b')!.tier! > c.members.find((n) => n.key === 'a')!.tier!);
  assert.ok(c.machines.find((n) => n.key === 'h1')!.tier! > c.machines.find((n) => n.key === 'h2')!.tier!);
  assert.ok(c.links[0].find((l) => l.to === 'b')!.tier! > 0);
});

test('a group with no member gives an empty chain, never a member ""', () => {
  const c = buildChain([p(0, '', 1, 5, 100) as Position, { topic: 't', partition: 1, lag: 10 } as Position], ctx);
  assert.deepEqual(c.members, []);
  assert.deepEqual(c.partitions, []);
});
