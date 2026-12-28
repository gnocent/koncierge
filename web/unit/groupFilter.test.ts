// The filter `q=` of the six tabs of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { matching } from '../src/lib/groupFilter.ts';

const row = (topic: string, partition: number, member: string | null = null, host: string | null = null, client: string | null = null) => ({ topic, partition, member, host, client });
const model = {
  rows: [row('orders', 0, 'm1', '10.0.0.1', 'app-Alpha'), row('orders', 5, 'm2', '10.0.0.2', 'app-beta'), row('orders.dlq', 5), row('payments', 15, 'm2', '10.0.0.2', 'app-beta')],
  members: [{ id: 'm1', label: 'Alpha' }, { id: 'm2', label: 'beta' }],
} as unknown as Parameters<typeof matching>[0];
const kept = (q: string) => {
  const set = matching(model, q);
  return set && [...set].sort();
};

test('no query, spaces left out: null', () => {
  assert.equal(matching(model, ''), null);
  assert.equal(matching(model, '   '), null);
});

test('the exact name of a topic keeps it alone, not the ones that hold it; the case counts', () => {
  assert.deepEqual(kept('orders'), ['orders/0', 'orders/5']);
  assert.deepEqual(kept(' orders '), ['orders/0', 'orders/5']);
  assert.deepEqual(kept('Orders'), ['orders.dlq/5', 'orders/0', 'orders/5']);
});

test('« p5 » or « 5 »: this partition, in every topic', () => {
  assert.deepEqual(kept('p5'), ['orders.dlq/5', 'orders/5']);
  assert.deepEqual(kept('5'), ['orders.dlq/5', 'orders/5']);
});

test('else what the topic, the host, the name of the member or its client.id holds, whatever the case', () => {
  assert.deepEqual(kept('DLQ'), ['orders.dlq/5']);
  assert.deepEqual(kept('0.0.1'), ['orders/0']);
  assert.deepEqual(kept('alpha'), ['orders/0']);
  assert.deepEqual(kept('APP-BETA'), ['orders/5', 'payments/15']);
  assert.deepEqual(kept('nothing'), []);
});

// The cases of internal/clusters/group_filter_test.go: the same filter keeps the same partitions on both sides.
test('the same partitions as the server, case by case', () => {
  const topics = ['orders.eu', 'orders.eu.dlq', 'billing.x.c'];
  const members = [
    { id: 'app-1-aaaa9f2c', client: 'app-3', host: '10.0.0.7', instance: 'static-7' },
    { id: 'app-2-bbbb1234', client: 'Worker', host: 'node-b', instance: null },
  ];
  const served = {
    rows: topics.flatMap((t) => [0, 1, 2].map((p) => row(t, p, members[p]?.id ?? null, members[p]?.host ?? null, members[p]?.client ?? null))),
    members: members.map((m) => ({ ...m, label: m.client })),
    topics: topics.map((name) => ({ name, family: name.startsWith('orders') ? 'orders' : 'billing.x' })),
  } as unknown as Parameters<typeof matching>[0];
  const all = (topic: string) => [0, 1, 2].map((p) => `${topic}/${p}`);
  const every = (p: number) => topics.map((t) => `${t}/${p}`);
  for (const [q, want] of [
    [' orders.eu ', all('orders.eu')],
    ['orders', [...all('orders.eu'), ...all('orders.eu.dlq')]],
    ['billing.x', all('billing.x.c')],
    ['p1', every(1)],
    ['2', every(2)],
    ['DLQ', all('orders.eu.dlq')],
    ['10.0.0', every(0)],
    ['worker', every(1)],
    ['app-3 · 9F2C', every(0)],
    ['static-7', every(0)],
    ['nothing of that', []],
    [' · ', [...every(0), ...every(1)]],
  ] as [string, string[]][]) {
    const got = matching(served, q);
    assert.deepEqual(got && [...got].sort(), [...want].sort(), q);
  }
});

// The cases of TestGroupFilterExactNames: a proposal of the field keeps exactly its object.
test('the exact name of a machine, then of a member, keeps its own partitions alone', () => {
  const members = [
    { id: 'c-0001', client: 'app', host: '10.71.22.14' },
    { id: 'c-0002', client: 'app', host: '10.71.22.149' },
    { id: 'c-0001', client: 'webapp', host: 'node-b' },
  ];
  const served = {
    rows: members.map((m, p) => row('orders', p, m.id, m.host, m.client)),
    members: members.map((m) => ({ ...m, instance: null, label: m.client })),
  } as unknown as Parameters<typeof matching>[0];
  for (const [q, want] of [
    ['10.71.22.14', ['orders/0']],
    ['10.71.22.149', ['orders/1']],
    ['10.71.22.1', ['orders/0', 'orders/1']],
    ['app · 0001', ['orders/0']],
    ['APP · 0001', ['orders/0', 'orders/2']],
  ] as [string, string[]][]) {
    const got = matching(served, q);
    assert.deepEqual(got && [...got].sort(), want, q);
  }
});

// A share group: no row names a member, several read a partition; the readers are what the members are assigned.
test('with the members of a share group, a partition is kept when one of its readers is', () => {
  const served = {
    rows: [row('jobs', 0), row('jobs', 1), row('jobs', 2)],
    members: [{ id: 'aaaa0001', instance: null }, { id: 'bbbb0002', instance: 'static-2' }],
  } as unknown as Parameters<typeof matching>[0];
  const readers = [
    { id: 'aaaa0001', client_id: 'worker-1', client_host: '10.0.0.1', assigned: { jobs: [0, 1] } },
    { id: 'bbbb0002', client_id: 'worker-2', client_host: '10.0.0.2', assigned: { jobs: [1] } },
  ];
  const of = (q: string) => [...matching(served, q, readers)!].sort();
  assert.deepEqual(of('10.0.0.2'), ['jobs/1']);
  assert.deepEqual(of('worker-1 · 0001'), ['jobs/0', 'jobs/1']);
  assert.deepEqual(of('static-2'), ['jobs/1']);
  assert.deepEqual(of('worker'), ['jobs/0', 'jobs/1']);
  assert.deepEqual(of('jobs'), ['jobs/0', 'jobs/1', 'jobs/2']);
  assert.deepEqual(of('p2'), ['jobs/2']);
});
