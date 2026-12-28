// Unit tests of the day of a consumer group (Activity): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import { layout, REFERENCE, story, TOP } from '../src/lib/groupDay.ts';
import { groupModel } from '../src/lib/groupModel.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const AT = 2_000_000;

/** `n` partitions on `count` members, one a machine; `age(p)`: seconds of lag. */
function model(n: number, age: (p: number) => number = () => 0, count = 4, perHost = 1) {
  const members = range(count).map((i) => ({ id: `m${i}`, client_id: `app-consumer-${i}`, client_host: `10.0.${Math.floor(i / perHost)}.1` }));
  const positions = range(n).map((p) => ({ topic: 't', partition: p, member: members[p % count].id, leader: 1, lag: age(p) ? 100 + p : 0, rate: 4, produced: 5, behind: age(p) * 1000 }));
  const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members }, positions, positions_total: n, topics: [{ topic: 't', partitions: n, lag: 0 }], brokers: [{ id: 1 }], roles: {} } as unknown as GroupDetail;
  return groupModel({ detail, grids: {}, at: AT * 1000 });
}
test('a manual consumer group is never folded by reader: its one reader has no name', () => {
  const positions = range(12).map((p) => ({ topic: 't', partition: p, lag: 100, rate: 4, produced: 5, behind: 600_000 }));
  const detail = { at: AT * 1000, summary: { name: 'g', coordination: 'manual', active: 'active' }, group: { name: 'g', state: 'Empty', members: [] }, positions, positions_total: 12, topics: [{ topic: 't', partitions: 12, lag: 0 }], brokers: [{ id: 1 }], roles: {} } as unknown as GroupDetail;
  const m = groupModel({ detail, grids: {}, at: AT * 1000 });
  const s = story(m, []);
  assert.equal(s.fold, null);
  assert.deepEqual(s.owners, []);
  assert.equal(layout(m, s, 300).folded, false);
});

const turn = (at: number, over: Record<string, unknown> = {}) => ({ type: 'group_rebalanced', ts_hi: at * 1000, details: { duration_ms: 3000, left: ['m1'], joined: ['m2'], counted: !over.baseline, ...over } });

test('the bands never pass the height given, and a late partition keeps 23 px', () => {
  for (const h of [568, 612, 792])
    for (const n of [1, 6, 24, 48])
      for (const age of [() => 0, () => 600, (p: number) => (p % 2 ? 600 : 0), (p: number) => 100 * (p + 1)])
        for (const count of [1, 4, 30]) {
          const m = model(n, age, count);
          const l = layout(m, story(m, [turn(AT - 60)]), h);
          const bands = l.flux + l.topics * (l.topic + 4) - 4 + (l.machines ? 18 + l.machines * (l.machine + 5) - 5 : 46) + (l.folded ? 18 : 0) + (l.turns ? l.turns + 11 : 0) + l.nLate * l.late + (l.nLate && l.nCalm ? 5 : 0) + l.nCalm * l.calm + l.tank + 44;
          assert.ok(Math.abs(bands - l.height) < 1e-6);
          assert.ok(TOP + bands <= h, `${h} ${n} ${count}: ${bands}`);
          if (m.total.late) assert.ok(l.nLate > 0 && l.late >= 23, `${h} ${n}: ${l.nLate} lines of ${l.late}`);
        }
});

test('short of room, the bands give way before an object leaves the drawing', () => {
  const m = model(12, (p) => (p < 3 ? 600 : 0), 8, 2);
  const l = layout(m, story(m, [turn(AT - 60)]), REFERENCE);
  assert.deepEqual([l.fits, l.folded, l.machines, l.nLate, l.nCalm, l.topics], [true, false, 4, 3, 9, 1]);
  assert.ok(l.tank >= 56 && l.calm >= 2.3 && l.turns >= 22 && l.flux >= 84 && l.machine >= 35);
  assert.ok(TOP + l.height <= REFERENCE);
});

test('without a rebalance there is no band for them', () => {
  const m = model(6);
  assert.equal(layout(m, story(m, []), 612).turns, 0);
  assert.ok(layout(m, story(m, [turn(AT - 60)]), 612).turns >= 32);
});

test('the rebalances of the period: baselines and older ones are left out, the share of the time they took', () => {
  const m = model(6);
  const s = story(m, [turn(AT - 100), turn(AT - 90_000), turn(AT - 50, { baseline: true }), turn(AT - 200), { type: 'group_state_changed', ts_hi: AT * 1000, details: {} }]);
  assert.deepEqual(s.turns.map((t) => [t.at, t.durationMs, t.left, t.joined]), [[AT - 200, 3000, ['m1'], ['m2']], [AT - 100, 3000, ['m1'], ['m2']]]);
  assert.equal(s.busy, 6 / 86_400);
});

test('nearly all late of the same age: one line a member, one a machine past six; not when the ages differ', () => {
  const same = model(12, () => 600);
  const s = story(same, []);
  assert.deepEqual(s.fold?.map((f) => [f.kind, f.label, f.rows.length, f.pace]), range(4).map((i) => ['member', `app-consumer-${i}`, 3, 3]));
  assert.equal(layout(same, s, 612).folded, true);
  assert.equal(story(model(16, () => 600, 8), []).fold?.[0].kind, 'host');
  assert.equal(story(model(12, (p) => (p ? 600 : 9000)), []).fold, null);
  assert.equal(story(model(6, () => 600), []).fold, null);
});

test('the partitions no member reads and those past the end of the log are told apart', () => {
  const m = model(2);
  m.rows[0].member = null;
  m.rows[1].past = 5;
  const s = story(m, []);
  assert.deepEqual([s.alone.map((r) => r.partition), s.past.map((r) => r.partition), s.spell, s.mark], [[0], [1], null, null]);
});

test('the last lag: its peak, its most, and the mark at its beginning when it is known', () => {
  const m = model(1);
  const cells = m.total.behindCells.map((_, i) => (i < 10 ? 0 : i < 20 ? i * 100 : 0));
  Object.assign(m, { spell: { since: m.win.from + 10 * m.win.step, until: m.win.from + 20 * m.win.step, open: false } });
  m.total.behindCells = cells;
  m.total.lagCells = cells.map((v) => (v ?? 0) * 2);
  const s = story(m, []);
  assert.deepEqual([s.spell?.peak, s.spell?.most, s.mark], [1900, 3800, m.win.from + 9000]);
});

test('the rebalances that count are not those drawn; a duration that is a bound makes the time stopped a floor', () => {
  const m = model(6);
  const s = story(m, [turn(AT - 100, { counted: false }), turn(AT - 200), turn(AT - 300)]);
  assert.deepEqual([s.turns.length, s.counted], [3, 2]);
  assert.equal(s.busyAtLeast, true);
  const exact = (at: number) => ({ ...turn(at), details: { ...turn(at).details, duration_bound: false } });
  assert.equal(story(m, [exact(AT - 100), exact(AT - 200)]).busyAtLeast, false);
  assert.deepEqual(s.turns.map((e) => e.bound), [true, true, true]);
});
