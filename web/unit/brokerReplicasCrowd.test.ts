import assert from 'node:assert/strict';
import test from 'node:test';
import type { ReplicaRow, ReplicaTopic } from '../src/lib/api/home';
import { flank, racksOf } from '../src/pages/broker/replicas/frame.ts';
import { depthOf, familiesOf, layCrowd, outcomeOf, squaresOf } from '../src/pages/broker/replicas/crowd.ts';

const row = (id: number, more: Partial<ReplicaRow> = {}): ReplicaRow => ({ id, role: 'leader', others: [2], left: 2, size: 10, rate: 1, ...more });
const topic = (name: string, family: string, replicas: ReplicaRow[]): ReplicaTopic => ({ topic: name, family, min_isr: 2, replicas });
const many = (n: number, more: Partial<ReplicaRow> = {}) => Array.from({ length: n }, (_, i) => row(i, more));

test('a family gathers its topics; those that lag come first, then the heaviest', () => {
  const f = familiesOf(
    [topic('a.x', 'a', [row(0)]), topic('b.x', 'b', [row(0, { size: 100 })]), topic('a.y', 'a', [row(0, { role: 'follower' })]), topic('c.x', 'c', [row(0, { role: 'out_of_isr', size: 1 })])],
    'size',
  );
  assert.deepEqual(f.map((g) => g.name), ['c', 'b', 'a']);
  assert.deepEqual([f[2].topics, f[2].leads.length, f[2].copies.length, f[2].size], [2, 1, 1, 20]);
  assert.equal(f[0].late, 1);
});

test('as many families by name as there is room, the others in one row, one square per replica', () => {
  const f = familiesOf(Array.from({ length: 40 }, (_, i) => topic(`f${i}.t`, `f${i}`, many(30))), 'size');
  const laid = layCrowd(f, 200, 120, 400);
  assert.equal(laid.per, 1);
  assert.ok(laid.rows.length >= 7 && laid.rows.length <= 11);
  const rest = laid.rows.at(-1)!;
  assert.equal(rest.rest, 40 - (laid.rows.length - 1));
  assert.equal(laid.rows.reduce((a, r) => a + r.family.leads.length, 0), 1200);
  assert.ok(laid.rows.reduce((a, r) => a + r.h, 0) <= 401);
});

test('when the smallest squares do not hold, one stands for several replicas', () => {
  const f = familiesOf(Array.from({ length: 30 }, (_, i) => topic(`f${i}.t`, `f${i}`, many(400))), 'size');
  const laid = layCrowd(f, 100, 80, 380);
  assert.equal(laid.q, 4);
  assert.ok(laid.per > 1);
  assert.ok(laid.rows.reduce((a, r) => a + r.h, 0) <= 381);
});

test('the squares of a row: the late first, then the heaviest; a square of several is late if one is', () => {
  const list = [row(0, { size: 1 }), row(1, { size: 9 }), row(2, { size: 2, role: 'out_of_isr' })];
  assert.deepEqual(squaresOf(list, 'size', 1).map((s) => s.r.id), [2, 1, 0]);
  assert.deepEqual(squaresOf(list, 'size', 2).map((s) => [s.r.id, s.late]), [[2, true], [0, false]]);
});

test('the darker the heavier, a fall counts as a rise, unknown stays faint', () => {
  const depth = depthOf([row(0, { growth: -100 }), row(1, { growth: 25 })], 'growth');
  assert.equal(depth(row(0, { growth: -100 })), 1);
  assert.ok(depth(row(1, { growth: 25 })) < 1);
  assert.equal(depth(row(2, { growth: undefined })), 0.16);
});

test('what is left of a row without the broker', () => {
  assert.deepEqual(outcomeOf([row(0, { left: 1, after: 'closed' }), row(1, { left: 0, after: 'offline' }), row(2)]), { offline: 1, closed: 1, left: 0 });
});

test('the boxes of a hundred brokers never cover one another', () => {
  const peers = Array.from({ length: 96 }, (_, i) => ({ id: i + 1, rack: `r${i % 3}`, machine: 'm', replicas: 1 }));
  const shared = new Map(peers.map((p) => [p.id, [{ topic: 't', r: row(0) }]]));
  for (const list of [shared, new Map([...shared].slice(0, 30))]) {
    const { boxes } = flank(racksOf(peers, 1), list, { w: 126, left: true, foot: 500, every: true, big: false, x: 14 });
    for (const a of boxes) assert.ok(!boxes.some((b) => b !== a && Math.abs(a.x - b.x) < a.w && Math.abs(a.cy - b.cy) < (a.h + b.h) / 2), `box ${a.id}`);
  }
});
