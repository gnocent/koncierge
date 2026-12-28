// The geometry of the way of the messages to their partitions and their readers: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { waitOf, wayOf, type WayGroup, type WayInput, type WayPartition } from '../src/pages/messages/produce/frame.ts';

const parts = (n: number, racks: (string | null)[] = ['a', 'b', 'c']): WayPartition[] => Array.from({ length: n }, (_, i) => ({ id: i, broker: i % 12, rack: racks[i % racks.length] }));
const group = (name: string, extra: Partial<WayGroup> = {}): WayGroup => ({ name, ahead: new Map(Array.from({ length: 500 }, (_, i) => [i, 0])), rate: 3, members: [{ host: 'h1', member: '1', rack: 'a' }], ...extra });
const input = (extra: Partial<WayInput> = {}): WayInput => ({
  width: 960,
  height: 640,
  partitions: parts(12),
  from: [{ partition: 10, y: 90 }],
  groups: [group('g1'), group('g2')],
  ...extra,
});

const inside = (f: ReturnType<typeof wayOf>) => {
  for (const c of f.zones.flatMap((z) => z.cells)) assert.ok(c.y >= 0 && c.y + c.h <= f.height + 0.5 && c.x + c.w <= f.width, `cell ${c.id} out`);
  for (const b of f.boxes) assert.ok(b.y >= 0 && b.y + b.h <= f.height + 0.5 && b.x + b.w <= f.width + 0.5, `box out: ${b.y + b.h} of ${f.height}`);
};

test('one message: its partition is aimed at, one ribbon to it and one to each consumer group', () => {
  const f = wayOf(input());
  inside(f);
  assert.equal(f.grid, false);
  assert.deepEqual(f.zones.map((z) => z.rack), ['a', 'b', 'c']);
  assert.deepEqual(f.zones.flatMap((z) => z.cells).filter((c) => c.hits).map((c) => c.id), [10]);
  assert.equal(f.ribbons.filter((r) => r.to === 'partition').length, 1);
  assert.equal(f.ribbons.filter((r) => r.to === 'group').length, 2);
  assert.equal(f.boxes.length, 2);
  assert.equal(f.others, null);
});

test('three messages on three partitions', () => {
  const f = wayOf(input({ from: [{ partition: 1, y: 40 }, { partition: 10, y: 90 }, { partition: 2, y: 140 }] }));
  inside(f);
  assert.equal(f.hit, 3);
  assert.equal(f.ribbons.filter((r) => r.to === 'partition').length, 3);
  assert.equal(f.ribbons.filter((r) => r.to === 'group').length, 6);
});

test('a hundred messages on 500 partitions: a grid by rack, few ribbons, forty consumer groups in a list', () => {
  const from = Array.from({ length: 100 }, (_, i) => ({ partition: (i * 137 + 29) % 500, y: 40 + i }));
  const f = wayOf(input({ partitions: parts(500), from, groups: Array.from({ length: 40 }, (_, i) => group(`g${i}`, i === 7 ? { ahead: new Map(from.map((x) => [x.partition, 90000])) } : {})) }));
  inside(f);
  assert.equal(f.grid, true);
  assert.equal(f.zones.flatMap((z) => z.cells).length, 500);
  assert.ok(f.ribbons.filter((r) => r.to === 'partition').length <= 5);
  assert.equal(f.boxes[0].group.name, 'g7');
  assert.ok(f.others);
  assert.equal(f.boxes.length + f.others.total, 40);
  assert.equal(f.others.names.length + f.others.more, f.others.total);
  assert.ok(f.others.y + f.others.h <= f.height + 0.5);
});

test('no rack: one zone, not named', () => {
  const f = wayOf(input({ partitions: parts(12, [null]) }));
  inside(f);
  assert.deepEqual(f.zones.map((z) => z.rack), [null]);
});

test('a wait that is not known is not an empty queue', () => {
  assert.deepEqual(waitOf(group('g', { ahead: new Map() }), [10]), { kind: 'unknown', ahead: null });
  assert.deepEqual(waitOf(group('g', { ahead: new Map([[10, null]]) }), [10]), { kind: 'unknown', ahead: null });
  assert.deepEqual(waitOf(group('g', { rate: null, ahead: new Map([[10, 500]]) }), [10]), { kind: 'unknown', ahead: 500 });
  assert.deepEqual(waitOf(group('g', { rate: null }), [10]), { kind: 'now', ahead: 0 });
  assert.deepEqual(waitOf(group('g', { ahead: new Map([[10, 5400]]) }), [10]), { kind: 'in', ahead: 5400, seconds: 1800, partition: 10 });
  assert.deepEqual(waitOf(group('g', { ahead: new Map([[10, 30]]) }), [10]), { kind: 'now', ahead: 30 });
});

test('a refused partition is stopped before it: no ribbon to it, none from it to a consumer group', () => {
  const f = wayOf(input({ stop: [10] }));
  assert.equal(f.ribbons.filter((r) => r.to === 'partition').length, 0);
  assert.equal(f.stops.length, 1);
  assert.equal(f.ribbons.filter((r) => r.to === 'group').length, 0);
});

test('nothing leaves as it is: the refused partition stays aimed at, and its consumer groups are told', () => {
  const f = wayOf(input({ stop: [10], would: true }));
  assert.equal(f.hit, 1);
  assert.equal(f.stops.length, 1);
  assert.equal(f.ribbons.filter((r) => r.to === 'partition').length, 0);
  assert.equal(f.ribbons.filter((r) => r.to === 'group').length, 2);
});

test('no key yet: nothing is aimed at, the consumer groups are still drawn', () => {
  const f = wayOf(input({ from: [] }));
  assert.equal(f.hit, 0);
  assert.equal(f.ribbons.length, 0);
  assert.equal(f.boxes.length, 2);
});

test('a narrow frame keeps the least width: the drawing scrolls', () => {
  assert.equal(wayOf(input({ width: 300 })).width, 560);
});
