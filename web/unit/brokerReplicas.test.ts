// The address and the facts of the tab Replicas of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ReplicaRow, ReplicaTopic } from '../src/lib/api/home';
import { luParam, parseLu, readAddress, translate } from '../src/pages/broker/replicas/address.ts';
import { filterTopics, isCrowd, lineOf, order, sumsOf } from '../src/pages/broker/replicas/facts.ts';

const moved = (query: string) => translate(new URLSearchParams(query));

test('an address of the screen stays as it is', () => {
  for (const q of ['', 'tab=replicas', 'tab=replicas&by=growth&as=table&lu=broker:3&q=x&cmp=1w&unit=bytes&dir=/d&at=1&win=7d']) assert.equal(moved(q), null, q);
});

test('the former views and details lead to their new names, on the tab', () => {
  assert.deepEqual(moved('view=time'), { view: null, as: 'time', by: 'produced', tab: 'replicas' });
  assert.deepEqual(moved('view=rank'), { view: null, as: 'table', tab: 'replicas' });
  assert.deepEqual(moved('view=compare'), { view: null, as: 'table', cmp: '1d', tab: 'replicas' });
  assert.deepEqual(moved('rep=orders'), { rep: null, lu: 'topic:orders', tab: 'replicas' });
  assert.deepEqual(moved('rep=orders/3'), { rep: null, lu: 'partition:orders/3', tab: 'replicas' });
  assert.deepEqual(moved('focus=orders/0'), { focus: null, lu: 'partition:orders/0', tab: 'replicas' });
  // The subject of a problem, or a partition written with a dash: dropped, nothing chosen.
  assert.deepEqual(moved('focus=orders-0'), { focus: null, tab: 'replicas' });
});

test('the address is read with its defaults', () => {
  assert.deepEqual(readAddress(new URLSearchParams('')), { axis: 'size', view: 'draw', lu: null, q: '', cmp: null, unit: null, dir: null });
  const a = readAddress(new URLSearchParams('by=produced&as=time&cmp=1d&unit=bytes&lu=partition:a.b/12'));
  assert.deepEqual([a.axis, a.view, a.cmp, a.unit], ['produced', 'time', 'day', 'bytes']);
  assert.deepEqual(a.lu, { kind: 'partition', topic: 'a.b', partition: 12 });
  for (const v of ['partition:a/1', 'topic:a', 'broker:9', 'family:b2b']) assert.equal(luParam(parseLu(v)), v);
  for (const v of [null, 'partition:a', 'broker:x', 'rack:a']) assert.equal(parseLu(v), null);
});

const row = (id: number, more: Partial<ReplicaRow>): ReplicaRow => ({ id, others: [2, 3], left: 2, leader: 1, role: 'leader', ...more });
// What broker 1 holds, as the server answers it, with the summary it gives of it.
const topics: ReplicaTopic[] = [
  {
    topic: 'orders',
    family: 'orders',
    min_isr: 2,
    replicas: [
      row(0, { size: 100, rate: 2, growth: 10 }),
      row(1, { role: 'out_of_isr', leader: 2, size: 100, rate: 2, growth: -1, out_since: 50, keep: [2, 3] }),
      row(2, { role: 'out_of_isr', leader: 2, others: [2, 4], after: 'closed', was: 'closed', out_since: 40, keep: [2], moving: true }),
    ],
  },
  { topic: 'old', family: 'old', min_isr: 1, gone: [7], replicas: [] },
  { topic: 'payments', family: 'payments', min_isr: 2, replicas: [row(0, { role: 'follower', leader: 4, others: [4], size: 500, rate: 9, after: 'offline' })] },
];

test('without a search the sums are those of the server', () => {
  assert.equal(filterTopics(topics, ' '), topics);
  assert.deepEqual(sumsOf(topics), {
    replicas: 4, topics: 2, leaders: 1, copies: 3, late: 2, late_since: 40, late_source: 2, keep: [2, 3], moving: 1,
    bytes: 700, bytes_unknown: 1, rate: 2, growth: 9, arrived_bytes: undefined, stays: 2, closed: 1, offline: 1, closed_now: 1, offline_now: 0,
  });
});

test('a search keeps a topic, a partition or what a broker shares', () => {
  const kept = (q: string) => filterTopics(topics, q).map((t) => `${t.topic}:${t.replicas.map((r) => r.id).join('')}`);
  assert.deepEqual(kept('ORD'), ['orders:012']);
  assert.deepEqual(kept('orders/1'), ['orders:1']);
  assert.deepEqual(kept('br 4'), ['orders:2', 'payments:0']);
  assert.deepEqual(kept('p7'), ['old:']);
  const s = sumsOf(filterTopics(topics, 'payments'));
  assert.deepEqual([s.replicas, s.late, s.late_source, s.keep, s.rate], [1, 0, undefined, undefined, undefined]);
});

test('what arrived, an unread min.insync.replicas and an undated copy are told apart', () => {
  const s = sumsOf([{ topic: 't', family: 't', replicas: [row(0, { size: 5, growth: 5, change: 'arrived' }), row(1, { role: 'out_of_isr', size: 3, growth: 1 }), row(2, { after: 'offline' })] }]);
  assert.deepEqual([s.growth, s.arrived_bytes, s.stays, s.min_unread, s.late_undated], [1, 5, 0, 2, 1]);
});

test('roles that are not known are not counted', () => {
  const s = sumsOf([{ topic: 't', family: 't', min_isr: 1, replicas: [{ id: 0, others: [], left: 1 }] }]);
  assert.deepEqual([s.leaders, s.copies, s.late, s.bytes], [undefined, undefined, undefined, undefined]);
});

test('the late topics come first, then the measure of the axis', () => {
  const lines = topics.map(lineOf);
  assert.deepEqual(order(lines, 'size').map((l) => l.topic.topic), ['orders', 'payments', 'old']);
  assert.equal(lines[0].produced, 2);
  assert.ok(!isCrowd(24) && isCrowd(25));
});

test('a weight of zero beside replicas not measured is not a zero', () => {
  const row = (id: number, size?: number) => ({ id, role: 'follower' as const, leader: 1, others: [1], left: 2, size });
  const topic = (replicas: ReturnType<typeof row>[]) => ({ topic: '__consumer_offsets', family: '__consumer_offsets', replicas });
  assert.equal(lineOf(topic([row(0, 0), row(1)])).size, undefined);
  assert.equal(sumsOf([topic([row(0, 0), row(1)])]).bytes, undefined);
  assert.equal(lineOf(topic([row(0, 0), row(1, 0)])).size, 0);
});

test('an address that names no view takes the one of the screen, a named one holds', () => {
  assert.equal(readAddress(new URLSearchParams(''), 'table').view, 'table');
  assert.equal(readAddress(new URLSearchParams('as=draw'), 'table').view, 'draw');
});
