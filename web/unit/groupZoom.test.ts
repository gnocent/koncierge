// From the whole of a large consumer group to a part of it: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readChoice } from '../src/lib/groupChoice.ts';
import { matching } from '../src/lib/groupFilter.ts';
import type { GroupModel, Row } from '../src/lib/groupModel.ts';
import { worstOf, zoomOf } from '../src/lib/groupZoom.ts';

const row = (topic: string, partition: number, o: Partial<Row> = {}): Row =>
  ({ key: `${topic}|${partition}`, topic, partition, member: 'app-0000-aaaa', client: 'app', host: 'h1', lag: 0, behind: 0, late: false, open: false, ...o }) as Row;

const rows = [
  row('cdc.billing.a', 0, { late: true, behind: 7100, lag: 10 }),
  row('cdc.billing.a', 1, { late: true, behind: 7140, lag: 5, open: true }),
  row('cdc.billing.b', 0, { member: 'app-0000-bbbb', host: 'h2' }),
  row('cdc.orders.c', 0, { member: 'app-0000-bbbb', host: 'h2', late: true, behind: 90, lag: 900 }),
];
const model = (o: object = {}): GroupModel =>
  ({
    crowd: true,
    rows,
    topics: [{ name: 'cdc.billing.a', family: 'cdc.billing' }, { name: 'cdc.billing.b', family: 'cdc.billing' }, { name: 'cdc.orders.c', family: 'cdc.orders' }],
    members: [{ id: 'app-0000-aaaa', client: 'app', instance: null }, { id: 'app-0000-bbbb', client: 'app', instance: null }],
    machines: [{ host: 'h1' }, { host: 'h2' }],
    ...o,
  }) as unknown as GroupModel;

test('the filter of an object keeps its partitions and no other', () => {
  const kept = (c: Parameters<typeof zoomOf>[0]) => [...matching(model(), zoomOf(c, model())!)!];
  assert.deepEqual(kept({ kind: 'host', key: 'h1' }), ['cdc.billing.a/0', 'cdc.billing.a/1']);
  assert.deepEqual(kept({ kind: 'member', key: 'app-0000-bbbb' }), ['cdc.billing.b/0', 'cdc.orders.c/0']);
  assert.deepEqual(kept({ kind: 'topic', key: 'cdc.billing.a' }), ['cdc.billing.a/0', 'cdc.billing.a/1']);
  assert.deepEqual(kept({ kind: 'family', key: 'cdc.billing' }), ['cdc.billing.a/0', 'cdc.billing.a/1', 'cdc.billing.b/0']);
});

test('no way to an object that is alone already, to a partition, nor to one without a partition; a small group is zoomed as a large one', () => {
  assert.equal(zoomOf({ kind: 'host', key: 'h1' }, model({ machines: [{ host: 'h1' }] })), null);
  assert.equal(zoomOf({ kind: 'host', key: '' }, model()), null);
  assert.equal(zoomOf({ kind: 'family', key: 'cdc.billing' }, model({ topics: [{ name: 'cdc.billing.a', family: 'cdc.billing' }] })), null);
  assert.equal(zoomOf({ kind: 'partition', key: 'cdc.billing.a/0' }, model()), null);
  assert.equal(zoomOf({ kind: 'host', key: 'h1' }, model({ crowd: false })), 'h1');
  assert.equal(zoomOf({ kind: 'topic', key: 'cdc.billing.a' }, model({ crowd: false, topics: [{ name: 'cdc.billing.a', family: null }] })), null);
  assert.equal(zoomOf({ kind: 'host', key: 'h3' }, model({ machines: [{ host: 'h1', rows }, { host: 'h3', rows: [] }] })), null);
});

test('the topics that wait the most, once each, without their common beginning; the partitions of a single topic', () => {
  assert.deepEqual(worstOf(rows), { one: false, items: [{ key: 'cdc.billing.a', name: 'billing.a', behind: 7140, open: true }, { key: 'cdc.orders.c', name: 'orders.c', behind: 90, open: false }] });
  assert.deepEqual(worstOf(rows.slice(0, 2), 1), { one: true, items: [{ key: 'cdc.billing.a|1', name: 'p1', behind: 7140, open: true }] });
  assert.deepEqual(worstOf([rows[2]]).items, []);
});

test('a family is a choice of a large group only', () => {
  assert.deepEqual(readChoice('family:cdc.billing', model()), { kind: 'family', key: 'cdc.billing' });
  assert.equal(readChoice('family:cdc.other', model()), null);
  assert.equal(readChoice('family:cdc.billing', model({ crowd: false })), null);
});
