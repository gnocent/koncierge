// The History tab of a consumer group past ten members: who keeps a ribbon of its own, who is a line. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Machine, Member } from '../src/lib/groupModel.ts';
import { crowdAt, crowdHeights, crowdLanes, crowdLayout, crowdSides } from '../src/pages/group/history/crowd.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);

/** `n` members on `hosts` machines; `late` and `idle`: by their rank. */
function machines(n: number, hosts: number, { late = [] as number[], idle = [] as number[] } = {}): Machine[] {
  const members = range(n).map((i) => ({
    id: `m${i}`, client: `app-${i}`, label: `app-${i}`, host: `10.0.0.${i % hosts}`, instance: null, leads: i === 0,
    late: late.includes(i) ? 3 : 0, partitions: idle.includes(i) ? 0 : 6, behindCells: [0, late.includes(i) ? 600 + i : 0],
  })) as unknown as Member[];
  return range(hosts).map((h) => ({ host: `10.0.0.${h}`, members: members.filter((m) => m.host === `10.0.0.${h}`) })) as unknown as Machine[];
}
const ids = (l: { of: Member[] }[]) => l.map((r) => r.of.map((m) => m.id));
const none = new Set<string>();
const colours = () => [{ x: 0, w: 10, paint: 'a' }];

test('a machine in cause: its five members keep a ribbon and a name, the 45 others a line each', () => {
  const c = crowdLanes(machines(50, 10, { late: [4, 14, 24, 34, 44] }), none);
  assert.deepEqual(ids(c.named), [['m4'], ['m14'], ['m24'], ['m34'], ['m44']]);
  assert.equal(c.thin.length, 45);
  const sides = crowdSides(c.named);
  assert.deepEqual(sides, { same: false, groups: [{ host: '10.0.0.4', from: 0, to: 5, machine: false, members: 5, partitions: 30, late: true }] });
});

test('one who left and came back keeps its ribbon; those who only hold, when the others hold nothing', () => {
  assert.deepEqual(ids(crowdLanes(machines(50, 10), new Set(['app-7'])).named), [['m7']]);
  const c = crowdLanes(machines(50, 50, { idle: range(48).map((i) => i + 2) }), none);
  assert.deepEqual(ids(c.named), [['m0'], ['m1']]);
  assert.equal(c.thin.length, 48);
});

test('nobody stands out: a ribbon per machine, its members one under the other, said once when all hold the same', () => {
  const c = crowdLanes(machines(50, 10), none);
  assert.equal(c.named.length, 10);
  assert.equal(c.named[0].of.length, 5);
  assert.equal(c.thin.length, 0);
  assert.equal(crowdSides(c.named).same, true);
  // Too many machines to name: all are lines under one name.
  const wide = crowdLanes(machines(50, 49), none);
  assert.deepEqual([wide.named.length, wide.thin.length], [0, 50]);
});

test('all late: the machines of the first five are named, the others are lines, the worst first', () => {
  const c = crowdLanes(machines(50, 10, { late: range(50) }), none);
  assert.equal(c.named.length, 5);
  assert.equal(c.thin.length, 25);
  assert.equal(c.thin[0].id, 'm49');
});

test('the heights hold for any number of members', () => {
  for (const n of [11, 50, 200]) {
    const c = crowdLanes(machines(n, 10, { late: [1] }), none), h = crowdHeights(c, true);
    assert.ok(h.row >= 16 && h.line > 0 && h.who < 220, `${n}: ${JSON.stringify(h)}`);
  }
});

test('the object under a point: a line of the others, a member of a machine, nothing between', () => {
  const c = crowdLanes(machines(50, 10, { late: [4] }), none);
  const l = crowdLayout({ lanes: c, y0: 100, heights: crowdHeights(c, true), k: 1, culprits: new Set(['m4']), colours });
  assert.equal(crowdAt(l, l.thin!.y + l.thin!.line * 3.5)!.id, l.thin!.of[3].id);
  assert.equal(crowdAt(l, 99), null);
  assert.equal(l.paths.length, 1);
  const even = crowdLanes(machines(50, 10), none);
  const e = crowdLayout({ lanes: even, y0: 100, heights: crowdHeights(even, false), k: 1, culprits: new Set(['m10']), colours });
  assert.equal(crowdAt(e, e.rows[0].y + e.rows[0].h - 4)!.id, 'm40');
  assert.deepEqual(e.marks, [e.rows[0].y + e.rows[0].h / 2]);
});
