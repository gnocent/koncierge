// Unit tests of the axes of a group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Position } from '../src/lib/api/groups.ts';
import { axisValueOf, groupPositions, lagTier, oldestAgeSeconds, partitionAgeSeconds, pickAxis, stopped, subnetOf, trendOf } from '../src/lib/groupAxes.ts';

const ctx = {
  members: {
    'm-aaaa1111': { client_id: 'app', client_host: '10.1.2.3', rack: 'r1' },
    'm-bbbb2222': { client_id: 'app', client_host: '10.1.2.9' },
    'm-cccc3333': { client_id: 'solo', client_host: 'host.local' },
  },
  brokers: { '1': { rack: 'dc1' }, '2': {} },
};
const pos = (topic: string, partition: number, member?: string, leader?: number): Position => ({ topic, partition, member, leader });

test('subnet: a.b.c.0/24 for an IPv4, empty otherwise', () => {
  assert.equal(subnetOf('10.1.2.3'), '10.1.2.0/24');
  assert.equal(subnetOf('host.local'), '');
  assert.equal(subnetOf('300.1.2.3'), '');
  assert.equal(subnetOf(undefined), '');
  assert.equal(axisValueOf(pos('t', 0, 'm-cccc3333'), 'subnet', ctx), '');
  assert.equal(axisValueOf(pos('t', 0, 'm-aaaa1111'), 'subnet', ctx), '10.1.2.0/24');
});

test('values on the other axes', () => {
  const p = pos('t', 0, 'm-aaaa1111', 1);
  assert.equal(axisValueOf(p, 'client_rack', ctx), 'r1');
  assert.equal(axisValueOf(p, 'broker', ctx), '1');
  assert.equal(axisValueOf(p, 'broker_rack', ctx), 'dc1');
  assert.equal(axisValueOf(pos('t', 0, undefined, 2), 'broker_rack', ctx), '');
  assert.equal(axisValueOf(pos('t', 0), 'member', ctx), '');
});

test('members with the same client id get a suffix', () => {
  const g = groupPositions([pos('t', 0, 'm-aaaa1111'), pos('t', 1, 'm-bbbb2222'), pos('t', 2, 'm-cccc3333')], 'member', ctx);
  assert.deepEqual(g.map((x) => x.label), ['app ·1111', 'app ·2222', 'solo']);
});

test('groups follow the order of the values of the axis', () => {
  const order = { axis: 'topic', values: [{ key: 'b' }, { key: 'a' }], excess: 0, top: '', gap: 0, common: false } as never;
  const g = groupPositions([pos('a', 0), pos('c', 0), pos('b', 0), pos('a', 1)], 'topic', ctx, order);
  assert.deepEqual(g.map((x) => x.key), ['b', 'a', 'c']);
  assert.equal(g[1].positions.length, 2);
});

test('tiers and lag in seconds', () => {
  assert.deepEqual([0, 59, 60, 299, 300, 899, 900, 7199, 7200, 99999].map(lagTier), [0, 0, 1, 1, 2, 2, 3, 3, 4, 4]);
  assert.equal(lagTier(null), null);
});

test('trend and stopped', () => {
  assert.equal(trendOf([0, 0, 0, 0, 1000, 5000]), 'up');
  assert.equal(trendOf([5000, 0, 0, 0, 1000]), 'down');
  assert.equal(trendOf([1000, 0, 0, 0, 1010]), 'flat');
  assert.equal(stopped({ lag: 10, rate: 0 }), true);
  assert.equal(stopped({ lag: 10, rate: 3 }), false);
  assert.equal(stopped({ lag: 0 }), false);
});

test('pickAxis: asked, then default, then topic', () => {
  assert.equal(pickAxis('host', { default_axis: 'member' }), 'host');
  assert.equal(pickAxis('nope', { default_axis: 'member' }), 'member');
  assert.equal(pickAxis('nope', { default_axis: 'weird' }), 'topic');
  assert.equal(pickAxis(null, undefined), 'topic');
});

test('a partition without a leader is the value -1, as the server writes it', () => {
  assert.equal(axisValueOf(pos('t', 0, 'm-aaaa1111'), 'broker', ctx), '-1');
  assert.equal(axisValueOf(pos('t', 0, 'm-aaaa1111', -1), 'broker', ctx), '-1');
});

test('on a dated view (no rate served) nothing is stopped', () => {
  assert.equal(stopped({ lag: 10 }), false);
  assert.equal(stopped({ lag: 10, rate: 0 }), true);
});

test('the age of a position is the served one, whatever the rate', () => {
  const p = { ...pos('t', 0), lag: 600, behind: 240_000 };
  assert.equal(partitionAgeSeconds(p), 240);
  assert.equal(partitionAgeSeconds({ ...p, rate: 1000 }), 240);
});

test('no served age: unknown with a lag, 0 when nothing waits', () => {
  assert.equal(partitionAgeSeconds({ ...pos('t', 0), lag: 600, rate: 10 }), null);
  assert.equal(partitionAgeSeconds({ ...pos('t', 0), lag: 600, behind: null }), null);
  assert.equal(partitionAgeSeconds({ ...pos('t', 0), lag: 0 }), 0);
  assert.equal(partitionAgeSeconds(pos('t', 0)), null); // lag not measured
});

test('the lag in time of several partitions is the oldest age served: 0 up to date, null when none is dated', () => {
  assert.equal(oldestAgeSeconds([{ lag: 0 }], 0), 0);
  assert.equal(oldestAgeSeconds([{ lag: 0 }, { lag: 5, behind: 4000 }, { lag: 9, behind: 90_000 }, { lag: 2, behind: null }], 16), 90);
  assert.equal(oldestAgeSeconds([{ lag: 0 }, { lag: 5, behind: null }], 5), null);
});
