// The geometry of the drawing of the Description tab of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerFlow, FlowGroup, FlowRow } from '../src/lib/api/brokerFlow';
import { plan, type Box } from '../src/pages/broker/description/plan.ts';

const row = (i: number, parts = 5): FlowRow => ({ name: `topic-${i}`, leads: 2, copies: parts - 2, size: 1000 - i, messages: 10, bytes: 1000 / (i + 1), copied_in: 5, copied_out: 9, parts: Array.from({ length: parts }, (_, id) => ({ id, leads: id < 2, messages: id ? 1 : 50 })), ...(i ? {} : { hot: { partition: 0, messages: 50, share: 0.9 } }) });
const group = (i: number, more: Partial<FlowGroup> = {}): FlowGroup => ({ name: `group-${i}`, bytes: 100, from: [{ row: `topic-${i % 10}`, bytes: 100 }], ...more });
const flow = (rows: number, groups: number, more: Partial<BrokerFlow> = {}): BrokerFlow => ({
  at: 1, live: true, racks: ['a', 'b', 'c'], by: 'topic', disk_limits: { warn: 85, bad: 95 },
  rows: Array.from({ length: rows }, (_, i) => row(i)), groups: Array.from({ length: groups }, (_, i) => group(i)),
  copied_in: [{ rack: 'b', bytes: 70, first: 10 }, { rack: 'c', bytes: 90, first: 20 }], copied_out: [{ rack: 'b', bytes: 900, first: 800 }, { rack: 'c', bytes: 900, first: 800 }],
  disks: [{ dir: '/d', total: 2000, used: 600 }], ...more,
});

const over = (a: Box, b: Box) => a.x0 < b.x1 - 0.5 && b.x0 < a.x1 - 0.5 && a.y0 < b.y1 - 0.5 && b.y0 < a.y1 - 0.5;
function sound(p: ReturnType<typeof plan>) {
  const boxes = [p.band, p.first?.box, p.others?.box, p.disk.box, p.producers, ...p.groups.map((g) => g.box), p.more?.box, ...p.got.map((r) => r.box), ...p.sent.map((r) => r.box)].filter((b): b is Box => !!b);
  for (const [i, a] of boxes.entries()) {
    assert.ok(a.x0 >= 0 && a.x1 <= p.w && a.y0 >= 0 && a.y1 <= p.minH + 0.5 && a.x1 > a.x0 && a.y1 > a.y0, `box ${i} ${JSON.stringify(a)}`);
    for (const b of boxes.slice(i + 1)) assert.ok(!over(a, b), `${JSON.stringify(a)} over ${JSON.stringify(b)}`);
  }
  for (const list of [p.first?.chips ?? [], ...(p.others?.lines.map((l) => l.chips) ?? [])]) list.forEach((c, i) => i && assert.ok(c.x >= list[i - 1].x + list[i - 1].w, 'chips'));
  for (const c of p.first?.chips ?? []) assert.ok(c.x + c.w <= p.first!.box.x1, 'a chip out of its box');
}

test('ten topics and seven consumer groups, 1131 and 971 px: nothing overlaps', () => {
  for (const w of [1131, 971]) {
    const p = plan({ flow: flow(10, 7), w, h: 576, chosen: null });
    sound(p);
    assert.equal(p.narrow, w < 1131);
    assert.equal(p.others!.lines.length, 9);
    assert.equal(p.groups.length, 7);
    assert.ok(p.ribbons.every((r) => r.w >= 1.6 && r.d));
  }
});

test('24 consumer groups: those that hold, the others counted', () => {
  const p = plan({ flow: flow(10, 24, { groups_others: { count: 7, late: 1, bytes: 50 } }), w: 971, h: 576, chosen: null });
  sound(p);
  assert.ok(p.groups.length >= 8);
  assert.deepEqual([p.groups.length + p.more!.count, p.more!.late, p.more!.bytes], [31, 1, 50 + 100 * (24 - p.groups.length)]);
});

test('a single topic, and none', () => {
  const one = plan({ flow: flow(1, 1), w: 971, h: 576, chosen: null });
  sound(one);
  assert.equal(one.others, null);
  const none = plan({ flow: flow(0, 0, { copied_in: [], copied_out: [] }), w: 971, h: 576, chosen: null });
  sound(none);
  assert.deepEqual([none.first, none.others, none.ribbons.length], [null, null, 0]);
});

test('one scale; a stopped group is cut, the chosen one drawn last, rates not kept draw nothing', () => {
  const stopped = group(1, { verdict: 'stopped' });
  const p = plan({ flow: flow(3, 0, { groups: [group(0), stopped, group(2, { bytes: undefined, from: [] })], read_unknown: 'rack_aware' }), w: 1131, h: 576, chosen: { kind: 'group', name: 'group-0' } });
  assert.deepEqual(p.cuts.map((c) => c.name), ['group-1']);
  assert.equal(p.ribbons.at(-1)!.on, true);
  assert.ok(p.ribbons.some((r) => r.unknown));
  const sized = p.ribbons.filter((r) => !r.unknown && r.w > 1.6);
  for (const r of sized) assert.ok(Math.abs(r.w / r.bytes! - p.scale) < 1e-9);
  assert.equal(plan({ flow: flow(3, 2, { rates: 'not_kept' }), w: 1131, h: 576, chosen: null }).ribbons.length, 0);
});

test('several disks: a line each, six at most, the fullest first', () => {
  const disks = Array.from({ length: 12 }, (_, i) => ({ dir: `/d${i}`, total: 100, used: i }));
  const p = plan({ flow: flow(10, 7, { disks }), w: 971, h: 700, chosen: null });
  sound(p);
  assert.deepEqual([p.disk.lines.map((l) => l.disk.dir), p.disk.more], [['/d11', '/d10', '/d9', '/d8', '/d7'], 7]);
});

test('several disks in a short window: fewer lines, the drawing still holds in it; never under three', () => {
  const disks = Array.from({ length: 9 }, (_, i) => ({ dir: `/d${i}`, total: 100, used: i }));
  const p = plan({ flow: flow(10, 7, { disks }), w: 1131, h: 576, chosen: null });
  sound(p);
  assert.deepEqual([p.minH, p.disk.lines.map((l) => l.disk.dir), p.disk.more], [576, ['/d8', '/d7', '/d6'], 6]);
  const low = plan({ flow: flow(10, 7, { disks }), w: 1131, h: 480, chosen: null });
  assert.deepEqual([low.disk.lines.length, low.disk.more], [2, 7]);
  // A few disks keep their lines when they fit.
  assert.deepEqual([plan({ flow: flow(10, 7, { disks: disks.slice(0, 4) }), w: 1131, h: 576, chosen: null }).disk.lines.length], [4]);
});

test('a sum of floors is a floor', () => {
  const of = (more: Partial<BrokerFlow>) => plan({ flow: flow(10, 24, more), w: 971, h: 576, chosen: null }).more!.partial;
  assert.equal(of({}), false);
  assert.equal(of({ groups_others: { count: 7, late: 1, bytes: 50, partial: true } }), true);
  assert.equal(of({ groups: Array.from({ length: 24 }, (_, i) => group(i, { partial: i === 23 })) }), true);
});

test('nothing measured in the folded rows, or a group that reads unknown bytes: a ribbon « unknown »', () => {
  const others = { count: 3, leads: 4, copies: 0 };
  const p = plan({ flow: flow(3, 0, { others }), w: 1131, h: 576, chosen: null });
  assert.deepEqual(p.ribbons.filter((r) => r.kind === 'written' && r.row === null).map((r) => r.unknown), [true]);
  const family = plan({ flow: flow(1, 0, { by: 'family', others }), w: 1131, h: 576, chosen: null });
  assert.deepEqual(family.ribbons.filter((r) => r.kind === 'written' && r.row === null).map((r) => r.unknown), [true]);
  const q = plan({ flow: flow(3, 0, { groups: [group(0, { bytes: undefined, from: undefined, messages: 4 }), group(1, { bytes: 0, from: undefined, messages: 0 })] }), w: 1131, h: 576, chosen: null });
  assert.deepEqual(q.ribbons.filter((r) => r.kind === 'read').map((r) => [r.to, r.unknown]), [['group-0', true]]);
});
