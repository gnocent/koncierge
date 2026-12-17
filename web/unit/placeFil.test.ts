// Unit tests of the model of the first view of a rack or of a machine: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { placeBrokers, members, peers, sumCells, placeFil, type PlaceFilInput } from '../src/lib/placeFil.ts';
import type { Grid } from '../src/lib/api/flow.ts';

type C = (number | null)[];
const mb = (id: number, lost = false) => ({ id, lost, leaders: 0 });
// 3 racks of 4 brokers, 2 machines per rack: ids 1-4 in r1 (m1: 1,2; m2: 3,4), 5-8 in r2, 9-12 in r3.
const map = (names = ['r1', 'r2', 'r3'], lostId = 0) => ({
  racks: names.map((name, r) => ({ name, lost: false, machines: [0, 1].map((m) => ({ name: `m${r * 2 + m + 1}`, lost: false, brokers: [0, 1].map((k) => mb(r * 4 + m * 2 + k + 1, r * 4 + m * 2 + k + 1 === lostId)) })) })),
}) as never;
const grid = (byKey: Record<string, C>, cols = 3): Grid => ({ kind: 'broker_metric', from: 100, step: 60, cols, speed: true, rows: Object.entries(byKey).map(([key, cells]) => ({ key, cells })) }) as unknown as Grid;

test('placeBrokers: every broker with its machine and rack, in map order', () => {
  const b = placeBrokers(map());
  assert.equal(b.length, 12);
  assert.deepEqual(b[0], { id: 1, machine: 'm1', rack: 'r1', lost: false });
  assert.deepEqual(b[11], { id: 12, machine: 'm6', rack: 'r3', lost: false });
});

test('members: the brokers of a rack, of a machine, of an unknown name', () => {
  const b = placeBrokers(map());
  assert.deepEqual(members(b, { scope: 'rack', name: 'r2' }).map((x) => x.id), [5, 6, 7, 8]);
  assert.deepEqual(members(b, { scope: 'machine', name: 'm3' }).map((x) => x.id), [5, 6]);
  assert.deepEqual(members(b, { scope: 'rack', name: 'zz' }), []);
});

test('peers: all the racks, all the machines, in map order', () => {
  const b = placeBrokers(map());
  assert.deepEqual(peers(b, 'rack').map((p) => [p.name, p.ids.length]), [['r1', 4], ['r2', 4], ['r3', 4]]);
  assert.deepEqual(peers(b, 'machine').map((p) => p.name), ['m1', 'm2', 'm3', 'm4', 'm5', 'm6']);
  assert.deepEqual(peers(b, 'machine')[1].ids, [3, 4]);
});

test('no rack declared: one rack with an empty name', () => {
  const b = placeBrokers({ racks: [{ name: '', lost: false, machines: [{ name: 'm1', lost: false, brokers: [mb(1), mb(2)] }] }] } as never);
  assert.deepEqual(peers(b, 'rack'), [{ name: '', ids: [1, 2] }]);
  assert.deepEqual(members(b, { scope: 'rack', name: '' }).map((x) => x.id), [1, 2]);
});

test('a lost broker stays in the ensembles, flagged lost', () => {
  const b = placeBrokers(map(undefined, 6));
  assert.equal(b.find((x) => x.id === 6)?.lost, true);
  assert.deepEqual(members(b, { scope: 'machine', name: 'm3' }).map((x) => [x.id, x.lost]), [[5, false], [6, true]]);
});

test('sumCells: sums per column, empty columns stay null, valued counts', () => {
  const g = grid({ '1|bytes_in': [1, null, null], '2|bytes_in': [2, 5, null], '3|bytes_in': [null, null, null] });
  const s = sumCells(g, ['1|bytes_in', '2|bytes_in', '3|bytes_in', '9|bytes_in']);
  assert.deepEqual(s.cells, [3, 5, null]);
  assert.deepEqual(s.valued, [2, 1, 0]);
  assert.deepEqual(sumCells(null, ['1|bytes_in']), { cells: [], valued: [] });
  assert.deepEqual(sumCells(g, []).cells, [null, null, null]);
});

// A cluster from a list of [rack, machine, ids]; every broker writes its own id per column, unless `w` says otherwise.
type Spec = [string, string, number[]][];
const build = (spec: Spec) => placeBrokers({ racks: [...new Set(spec.map((s) => s[0]))].map((name) => ({ name, lost: false, machines: spec.filter((s) => s[0] === name).map(([, m, ids]) => ({ name: m, lost: false, brokers: ids.map((id) => mb(id)) })) })) } as never);
const wg = (ids: number[], f: (id: number) => C = (id) => [id, id, id]) => grid(Object.fromEntries(ids.map((id) => [`${id}|bytes_in`, f(id)])));
const fil = (spec: Spec, ref: PlaceFilInput['ref'], o: Partial<PlaceFilInput> = {}) => {
  const brokers = build(spec), ids = brokers.map((b) => b.id);
  return placeFil({ ref, brokers, written: wg(ids), read: null, replicated: null, outOfIsr: null, ...o });
};
const three: Spec = [['r1', 'm1', [1, 2]], ['r1', 'm2', [3, 4]], ['r2', 'm3', [5, 6]], ['r2', 'm4', [7, 8]], ['r3', 'm5', [9, 10]], ['r3', 'm6', [11, 12]]];

test('placeFil: 4 brokers -> mode broker, grouped by machine, sums and moments', () => {
  const f = fil(three, { scope: 'rack', name: 'r1' });
  assert.equal(f.rows.mode, 'broker');
  assert.deepEqual(f.rows.groups.map((g) => [g.machine, g.rows.map((r) => r.id)]), [['m1', [1, 2]], ['m2', [3, 4]]]);
  assert.equal(f.rows.rest, 0);
  assert.equal(f.rows.max, 4);
  assert.deepEqual(f.written, [10, 10, 10]);
  assert.equal(f.writtenNow, 10);
  assert.deepEqual([f.from, f.step, f.cols], [100, 60, 3]);
});

test('placeFil: 32 brokers on 8 machines -> mode machine with the busiest broker of each', () => {
  const spec: Spec = Array.from({ length: 8 }, (_, m) => ['r1', `m${m + 1}`, [1, 2, 3, 4].map((k) => m * 4 + k)]);
  const f = fil(spec, { scope: 'rack', name: 'r1' });
  assert.equal(f.rows.mode, 'machine');
  assert.equal(f.rows.rest, 0);
  const rows = f.rows.groups.flatMap((g) => g.rows);
  assert.equal(rows.length, 8);
  assert.deepEqual(rows[0], { machine: 'm1', cells: [10, 10, 10], now: 10, top: { id: 4, now: 4 } });
  assert.equal(f.rows.max, 29 + 30 + 31 + 32);
  // Every broker stays known one by one, whatever the lines shown.
  assert.equal(f.each.length, 32);
  assert.deepEqual(f.each[31], { id: 32, cells: [32, 32, 32], now: 32 });
});

test('placeFil: 12 machines of one broker -> mode machine, 8 lines, rest 4, the busiest kept in map order', () => {
  const spec: Spec = Array.from({ length: 12 }, (_, m) => ['r1', `m${m + 1}`, [m + 1]]);
  const f = fil(spec, { scope: 'rack', name: 'r1' });
  assert.equal(f.rows.mode, 'machine');
  assert.deepEqual(f.rows.groups.map((x) => x.machine), ['m5', 'm6', 'm7', 'm8', 'm9', 'm10', 'm11', 'm12']);
  assert.equal(f.rows.rest, 4);
  assert.equal(f.rows.max, 12);
  assert.deepEqual(f.rows.groups[0].rows[0].top, { id: 5, now: 5 });
});

test('placeFil: a machine of 12 brokers stays in mode broker, 8 lines, rest 4', () => {
  const ids = Array.from({ length: 12 }, (_, k) => k + 1);
  const f = fil([['r1', 'm1', ids]], { scope: 'machine', name: 'm1' });
  assert.equal(f.rows.mode, 'broker');
  assert.equal(f.rows.groups[0].rows.length, 8);
  assert.equal(f.rows.rest, 4);
  assert.deepEqual(f.rows.groups[0].rows.map((r) => r.id), [5, 6, 7, 8, 9, 10, 11, 12]);
});

test('placeFil: racks states, shares, leaders; machine scope has none', () => {
  const f = fil(three, { scope: 'rack', name: 'r2' }, { leaders: { 5: 2, 6: 3, 7: 1 } });
  assert.equal(f.racks?.state, 'ok');
  assert.deepEqual(f.racks?.rows.map((r) => [r.name, r.own, r.leaders]), [['r1', false, 0], ['r2', true, 6], ['r3', false, 0]]);
  assert.equal(f.racks?.rows[1].shareNow, 26 / 78);
  assert.equal(f.share.now, 26 / 78);
  assert.equal(f.share.brokers, 1 / 3);
  assert.equal(fil(three, { scope: 'machine', name: 'm3' }).racks, null);
  const u = fil([['', 'm1', [1, 2]], ['', 'm2', [3]]], { scope: 'rack', name: '' });
  assert.deepEqual(u.racks, { state: 'undeclared', rows: [] });
  const a = fil([['r1', 'm1', [1, 2]]], { scope: 'rack', name: 'r1' });
  assert.deepEqual(a.racks, { state: 'alone', rows: [] });
  assert.equal(a.standing, null);
});

test('placeFil: read not measured, then measured', () => {
  const ids = [1, 2, 3, 4];
  const none = fil(three, { scope: 'rack', name: 'r1' }, { read: grid({ '1|bytes_out': [null, null, null] }) });
  assert.equal(none.readState, 'unmeasured');
  assert.equal(none.readNow, null);
  assert.equal(fil(three, { scope: 'rack', name: 'r1' }).readState, 'unmeasured');
  const ok = fil(three, { scope: 'rack', name: 'r1' }, { read: grid(Object.fromEntries(ids.map((id) => [`${id}|bytes_out`, [0, 0, 0]]))) });
  assert.equal(ok.readState, 'ok');
  assert.equal(ok.readNow, 0);
});

test('placeFil: mean of the racks skips a rack without value in the column', () => {
  const ids = Array.from({ length: 12 }, (_, k) => k + 1);
  const w = wg(ids, (id) => (id >= 9 ? [null, null, null] : [id, id, id]));
  const f = fil(three, { scope: 'rack', name: 'r1' }, { written: w });
  assert.equal(f.mean.n, 3);
  assert.deepEqual(f.mean.written, [(10 + 26) / 2, (10 + 26) / 2, (10 + 26) / 2]);
});

test('placeFil: standing of a rack and of a machine', () => {
  const skew = (id: number): C => (id <= 4 ? [30, 30, 30] : [10, 10, 10]);
  const ids = Array.from({ length: 12 }, (_, k) => k + 1);
  const w = wg(ids, skew);
  // r1 writes 120 of 240 (r2: 40, r3: 40 -> total 200): share 0.6 against 1/3.
  const r = fil(three, { scope: 'rack', name: 'r1' }, { written: w });
  assert.equal(r.standing?.share, 120 / 200);
  assert.equal(r.standing?.expected, 1 / 3);
  assert.ok(Math.abs(r.standing!.gap - (0.6 * 3 - 1)) < 1e-12);
  // m1 and m2 write 60 each in r1: share 0.5 of its rack against 1/2.
  const m = fil(three, { scope: 'machine', name: 'm1' }, { written: w });
  assert.deepEqual([m.standing?.share, m.standing?.expected, m.standing?.gap], [0.5, 0.5, 0]);
  // Nothing written: no standing.
  assert.equal(fil(three, { scope: 'rack', name: 'r1' }, { written: wg([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12], () => [0, 0, 0]) }).standing, null);
});
