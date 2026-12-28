import test from 'node:test';
import assert from 'node:assert/strict';
import type { ReplicaPeer, ReplicaRow } from '../src/lib/api/home';
import { lineOf } from '../src/pages/broker/replicas/facts.ts';
import { columns, exchanges, flank, layRows, layTiles, racksOf, replicasOf, ribbons, wrapName } from '../src/pages/broker/replicas/frame.ts';

const row = (id: number, more: Partial<ReplicaRow> = {}): ReplicaRow => ({ id, role: 'leader', leader: 1, others: [2], left: 2, size: 10, ...more });
const line = (topic: string, replicas: ReplicaRow[]) => lineOf({ topic, family: topic, replicas });
const peer = (id: number, rack: string): ReplicaPeer => ({ id, rack, machine: `m${id}`, replicas: 1 });

test('a tile is as wide as what it weighs, and wraps', () => {
  const lines = layTiles([row(0, { size: 100 }), row(1, { size: 0 }), row(2, { size: undefined })], 120, 'size', 100, 80);
  assert.deepEqual(lines.map((l) => l.map((t) => t.w)), [[80, 28], [28]]);
});

test('a long name takes two lines at most, both within the room', () => {
  const measure = (s: string) => s.length * 10;
  assert.deepEqual(wrapName('orders', 100, measure), ['orders']);
  const two = wrapName('web.clickstream.raw.events.v1', 100, measure);
  assert.equal(two.length, 2);
  assert.equal(two[0], 'web.');
  assert.ok(two.every((s) => measure(s) <= 100));
});

test('what does not fit goes into one last row, and no replica is lost', () => {
  const lines = Array.from({ length: 20 }, (_, i) => line(`t${i}`, [row(0), row(1, { role: 'follower' })]));
  const { rows, bottom } = layRows(lines, columns(1100), 'size', 500, (n) => [n]);
  assert.ok(rows.at(-1)!.rest!.length > 0);
  assert.equal(rows.flatMap(replicasOf).length, 40);
  assert.ok(bottom <= 500 - 58 + 1);
});

test('copies come from their leader, leaders go to the others; gone, to the one that leads now', () => {
  const lines = [line('a', [row(0, { others: [2, 3] }), row(1, { role: 'follower', leader: 4, others: [4] })])];
  const up = exchanges(lines, false);
  assert.deepEqual([[...up.sends.keys()], [...up.gets.keys()]], [[4], [2, 3]]);
  assert.deepEqual([...exchanges(lines, true).gets.keys()], [1]);
});

test('the own rack is drawn only when it shares, and each ribbon ends on its row', () => {
  const lines = [line('a', [row(0)])];
  const racks = racksOf([peer(1, 'x'), peer(2, 'y'), peer(3, 'x')], 1);
  const { gets } = exchanges(lines, false);
  const side = flank(racks, gets, { x: 900, w: 126, left: false, foot: 500, every: true, big: false });
  assert.deepEqual(side.zones.map((z) => z.rack), ['y']);
  const laid = layRows(lines, columns(1100), 'size', 500, (n) => [n]);
  const [way] = ribbons(side.boxes, gets, laid.rows, { left: false, edge: 800, big: false });
  assert.equal(way.points[0].y, laid.rows[0].y + laid.rows[0].h / 2);
  assert.equal(way.points[1].x, side.boxes[0].x);
});
