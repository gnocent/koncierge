// The racks of a card as boxes in boxes: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { FleetTopology } from '../src/lib/api/home';
import { params, racks } from '../src/pages/fleet/racks.ts';

type Spec = { name: string; hosts: number[] };
const topology = (...specs: Spec[]): FleetTopology => {
  let id = 0;
  return { racks: specs.map((r) => ({ name: r.name, hosts: r.hosts.map((n, j) => ({ name: `${r.name}-h${j}`, brokers: Array.from({ length: n }, () => ({ id: id++, online: true })) })) })) };
};
const three = topology({ name: 'kafka-a', hosts: [2, 2] }, { name: 'kafka-b', hosts: [2, 2] }, { name: 'kafka-c', hosts: [2, 2] });
const small = { max: 11, rackMax: 48 };
const inside = (a: { x: number; y: number; w: number; h: number }, b: { x: number; y: number; z: number }) => b.x >= a.x - 0.01 && b.y >= a.y - 0.01 && b.x + b.z <= a.x + a.w + 0.01 && b.y + b.z <= a.y + a.h + 0.01;

test('every broker is in its machine, every machine in its rack, and the racks in the box', () => {
  for (const [t, W, H, o] of [[three, 130, 66, small], [three, 200, 91, { max: 15, rackMax: 62 }], [three, 300, 130, { ...params('l', 700), whole: true }]] as const) {
    const r = racks(t, W, H, o);
    assert.equal(r.racks.length, 3);
    for (const rack of r.racks) {
      assert.ok(rack.x >= 0 && rack.x + rack.w <= W + 0.01 && rack.y >= 0 && rack.y + rack.h <= r.height + 0.01);
      assert.equal(rack.machines.length, 2);
      assert.equal(rack.brokers.length, 4);
      for (const b of rack.brokers) assert.ok(rack.machines.some((m) => inside(m, b)));
      for (const m of rack.machines) assert.ok(m.x >= rack.x && m.x + m.w <= rack.x + rack.w + 0.01);
    }
  }
});

test('too many brokers for the box: the machines fold and the brokers stay in their rack', () => {
  const big = topology({ name: 'a', hosts: [12, 12, 12] }, { name: 'b', hosts: [12, 12, 12] });
  const r = racks(big, 100, 45, small);
  for (const rack of r.racks) {
    assert.deepEqual([rack.machines.length, rack.brokers.length], [0, 36]);
    for (const b of rack.brokers) assert.ok(inside(rack, b));
  }
});

test('the racks that do not fit are « + n », the ones drawn keep a name', () => {
  const ten = topology(...Array.from({ length: 10 }, (_, i) => ({ name: `kafka-r${i}`, hosts: [1] })));
  const r = racks(ten, 130, 45, small);
  assert.ok(r.more && r.more.n > 1 && r.racks.length + r.more.n === 10);
  assert.ok(r.racks.every((x) => x.label));
});

test('the names lose what they share, whole in the big card, cut to the width', () => {
  assert.deepEqual(racks(three, 130, 66, small).racks.map((r) => r.label), ['a', 'b', 'c']);
  assert.deepEqual(racks(three, 300, 130, { whole: true, max: 25, rackMax: 120 }).racks.map((r) => r.label), ['kafka-a', 'kafka-b', 'kafka-c']);
  const cut = racks(three, 130, 66, { ...small, fit: (s, a) => `${s}@${Math.round(a)}` });
  assert.ok(cut.racks.every((r) => /@\d+$/.test(r.label!)));
});

test('one rack, or racks without a name: no name is made up', () => {
  const one = racks(topology({ name: 'zone-1', hosts: [3] }), 130, 66, small);
  assert.equal(one.racks[0].label, 'zone-1');
  const bare = racks(topology({ name: '', hosts: [3] }), 130, 66, small);
  assert.equal(bare.racks[0].label, null);
  const mixed = racks(topology({ name: 'a', hosts: [1] }, { name: '', hosts: [1] }), 130, 66, small);
  assert.deepEqual(mixed.racks.map((r) => r.label), ['a', null]);
});

test('no topology, or no broker: the box is empty', () => {
  assert.equal(racks(undefined, 100, 50).empty, true);
  assert.equal(racks({ racks: [] }, 100, 50).empty, true);
  assert.equal(racks({ racks: [{ name: 'a', hosts: [{ name: 'h', brokers: [] }] }] }, 100, 50).empty, true);
});

test('the tone of a broker: its disk by the objective of the cluster, stopped on its own', () => {
  const t: FleetTopology = { racks: [{ name: 'a', hosts: [{ name: 'h', brokers: [{ id: 0, online: true, disk: 84 }, { id: 1, online: true, disk: 85 }, { id: 2, online: true, disk: 95 }, { id: 3, online: false, disk: 99 }, { id: 4, online: true }] }] }] };
  const tones = (objective?: number) => racks(t, 200, 90, { objective }).racks[0].brokers.map((b) => b.tone);
  assert.deepEqual(tones(), ['ok', 'warn', 'bad', 'down', 'ok']);
  assert.deepEqual(tones(0.7).slice(0, 2), ['warn', 'warn']);
});

test('numbers and gauge only in the big card, on brokers wide enough, read and up', () => {
  const t = topology({ name: 'a', hosts: [2] });
  const withDisk: FleetTopology = { racks: [{ name: 'a', hosts: [{ name: 'h', brokers: [{ id: 1, online: true, disk: 40 }, { id: 2, online: true, disk: 50 }] }] }] };
  assert.ok(racks(t, 300, 130, small).racks[0].brokers.every((b) => !b.label && !b.gauge));
  const whole = racks(withDisk, 300, 130, { whole: true, max: 34, rackMax: 156 }).racks[0].brokers;
  assert.ok(whole.every((b) => b.label && b.gauge));
  assert.ok(racks(withDisk, 300, 130, { whole: true, max: 34, rackMax: 156, lost: true }).racks[0].brokers.every((b) => !b.label && !b.gauge));
});
