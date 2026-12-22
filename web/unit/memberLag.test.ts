// Unit tests of the figures of the members: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { LagGrid, Position } from '../src/lib/api/groups.ts';
import { hostShares, memberLagSeries, memberShares } from '../src/lib/memberLag.ts';

const grid = (rows: [number, (number | null)[]][], from = 1000): LagGrid =>
  ({ group: 'g', topic: 't', from, step: 3600, hours: 3, rows: rows.map(([partition, cells]) => ({ partition, max: 0, cells })) }) as unknown as LagGrid;
const pos = (partition: number, member?: string, rate?: number, lag?: number): Position => ({ topic: 't', partition, member, rate, lag });
const ctx = {
  members: {
    a: { client_id: 'c', client_host: 'h1', rack: 'r1' },
    b: { client_id: 'c', client_host: 'h1', rack: 'r2' },
    c: { client_id: 'c', client_host: 'h2' },
  },
  brokers: {},
};

test('series: sum per column, null only when all its partitions are unknown', () => {
  const s = memberLagSeries([grid([[0, [1, null, null]], [1, [2, 5, null]], [2, [9, 9, 9]]])], [pos(0, 'a'), pos(1, 'a'), pos(2, 'b'), pos(3)]);
  assert.deepEqual(s.get('a')?.cells, [3, 5, null]);
  assert.deepEqual(s.get('b')?.cells, [9, 9, 9]);
  assert.equal(s.size, 2);
});

test('series: a member whose partitions are not in the grid has null columns; another start shifts', () => {
  const s = memberLagSeries([grid([[0, [1, 1, 1]]]), { ...grid([[1, [4, 4, 4]]], 1000 + 3600), topic: 'u' }], [pos(0, 'a'), { topic: 'u', partition: 1, member: 'b' }, pos(5, 'c')]);
  assert.deepEqual(s.get('b')?.cells, [null, 4, 4]);
  assert.deepEqual(s.get('c')?.cells, [null, null, null]);
});

test('shares by member: partitions, rate, lag, equal share; unknown rate is absent, not 0', () => {
  const m = memberShares([pos(0, 'a', 3, 10), pos(1, 'a', 1, 0), pos(2, 'b', 4, 10)]);
  assert.equal(m.get('a')?.partitions, 2 / 3);
  assert.equal(m.get('a')?.rate, 0.5);
  assert.equal(m.get('b')?.lag, 0.5);
  assert.equal(m.get('a')?.equal, 0.5);
  const u = memberShares([pos(0, 'a', undefined, 4), pos(1, 'b')]);
  assert.equal(u.get('a')?.rate, undefined);
  assert.equal(u.get('b')?.lag, undefined);
});

test('shares by machine: members, parts, racks that differ', () => {
  const h = hostShares([pos(0, 'a', 1, 2), pos(1, 'b', 1, 2), pos(2, 'c', 2, 4)], ctx);
  assert.deepEqual(h.get('h1')?.members, ['a', 'b']);
  assert.equal(h.get('h1')?.rate, 0.5);
  assert.equal(h.get('h1')?.racksDiffer, true);
  assert.equal(h.get('h2')?.racksDiffer, false);
  assert.equal(hostShares([pos(0, 'a')], ctx).get('h1')?.rate, undefined);
});

test('the equal share counts every member of the group, an idle one included', () => {
  const m = memberShares([pos(0, 'a', 3, 10), pos(1, 'b', 1, 5), pos(2, 'c', 2, 5)], 4);
  assert.equal(m.get('a')!.equal, 0.25);
  assert.equal(memberShares([pos(0, 'a', 3, 10)]).get('a')!.equal, 1);
});
