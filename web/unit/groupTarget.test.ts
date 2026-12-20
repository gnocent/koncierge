// Unit tests of the convergence of a consumer-protocol group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { groupTarget, MAX_CELLS } from '../src/lib/groupTarget.ts';
import type { GroupMember } from '../src/lib/api/groups.ts';

const m = (id: string, epoch: number, assigned: Record<string, number[]>, target?: Record<string, number[]>, giveUp?: Record<string, number[]>): GroupMember => ({
  id,
  client_id: id,
  client_host: '/10.0.0.1',
  assigned,
  member_epoch: epoch,
  ...(target ? { target } : {}),
  ...(giveUp ? { to_give_up: giveUp } : {}),
});
const g = (members: GroupMember[], epoch = 42, type = 'consumer', assignment_epoch?: number) => ({ type, epoch, assignment_epoch, members });

// Adapted: the broker reports a member behind as holding only what it keeps, what it must give back arrives in `to_give_up`.
test('a member behind keeps some partitions and must give one back (to_give_up), another awaits it', () => {
  const r = groupTarget(g([m('a-1', 42, { t: [0, 1] }, { t: [0, 1] }), m('a-2', 41, { t: [2, 3] }, { t: [2, 3] }, { t: [4] }), m('a-3', 42, {}, { t: [4] })]))!;
  const [a, b, c] = r.members;
  assert.equal(a.behind, false);
  assert.equal(a.kept, 2);
  assert.equal(b.behind, true);
  assert.equal(b.epochBehind, 1);
  assert.deepEqual([b.kept, b.give, b.await], [2, 1, 0]);
  assert.equal(b.held, 3);
  assert.equal(b.giveUnknown, false);
  assert.equal(b.cells.find((x) => x.kind === 'give')!.partition, 4);
  assert.deepEqual([c.kept, c.give, c.await], [0, 0, 1]);
  assert.equal(c.empty, true);
  assert.equal(c.behind, false, 'a member that only awaits is not behind');
  assert.deepEqual(c.waitingOn, ['a-2']);
  assert.equal(r.converged, 2);
  assert.equal(r.stable, false);
  assert.deepEqual(r.behind.map((x) => x.id), ['a-2']);
});

// Adapted: it affirmed that holding outside the target at the epoch of the group is being behind (the old deduction). A member behind is now
// one whose epoch is under the target epoch; `to_give_up` of a member up to date is not read.
test('at the epoch of the target, a member is not behind, whatever it holds or is said to give back', () => {
  const r = groupTarget(g([m('a', 42, { t: [0, 1] }, { t: [0] }, { t: [5] })]))!;
  assert.equal(r.members[0].epochBehind, 0);
  assert.equal(r.members[0].behind, false);
  assert.equal(r.members[0].give, 0);
});

test('a member behind: something to give back, nothing (`{}`), or not known (field absent)', () => {
  const r = groupTarget(g([
    m('a', 41, { t: [0] }, { t: [0] }, { t: [1] }),
    m('b', 41, { t: [2] }, { t: [2] }, {}),
    m('c', 41, { t: [3] }, { t: [3] }),
  ]))!;
  const [a, b, c] = r.members;
  assert.deepEqual([a.behind, a.give, a.giveUnknown, a.empty], [true, 1, false, false]);
  assert.deepEqual([b.behind, b.give, b.giveUnknown], [true, 0, false]);
  assert.deepEqual([c.behind, c.give, c.giveUnknown], [true, 0, true]);
});

test('a member that awaits: the target less what it keeps', () => {
  const r = groupTarget(g([m('a', 42, { t: [0] }, { t: [0, 1, 2] })]))!;
  assert.deepEqual([r.members[0].kept, r.members[0].give, r.members[0].await], [1, 0, 2]);
});

test('a negative epoch is a member that left, never one behind', () => {
  const r = groupTarget(g([m('a', -1, {}, {}), m('b', -2, { t: [0] }, { t: [0] }), m('c', 42, { t: [1] }, { t: [1] })]))!;
  const [a, b, c] = r.members;
  assert.deepEqual([a.gone, a.behind, a.epochBehind, a.railEpoch], ['left', false, 0, 42]);
  assert.deepEqual([b.gone, b.behind, b.epochBehind], ['static', false, 0]);
  assert.equal(c.gone, undefined);
  assert.equal(r.stable, true);
});

test('the epoch is counted against assignment_epoch, or the epoch of the group when it is absent', () => {
  // The target is not computed again yet: the members are at its epoch, nobody is behind.
  const idle = groupTarget(g([m('a', 41, { t: [0] }, { t: [0] }), m('b', 41, {}, {})], 42, 'consumer', 41))!;
  assert.equal(idle.epoch, 41);
  assert.equal(idle.stable, true);
  // Absent: the epoch of the group stands.
  const absent = groupTarget(g([m('a', 41, { t: [0] }, { t: [0] }, {})]))!;
  assert.equal(absent.epoch, 42);
  assert.equal(absent.members[0].epochBehind, 1);
  // A member above the target epoch sits on it, not past it.
  assert.equal(groupTarget(g([m('a', 42, {}, {})], 42, 'consumer', 41))!.members[0].railEpoch, 41);
});

test('tokens are numbered in name order, whatever the order given', () => {
  const r = groupTarget(g([m('x-10', 42, {}, {}), m('x-2', 42, {}, {}), m('x-1', 42, {}, {})]))!;
  assert.deepEqual(r.members.map((x) => [x.id, x.token]), [['x-1', 1], ['x-2', 2], ['x-10', 3]]);
});

test('a stable group', () => {
  const r = groupTarget(g([m('a', 42, { t: [0] }, { t: [0] }), m('b', 42, { t: [1] }, { t: [1] })]))!;
  assert.equal(r.stable, true);
  assert.equal(r.converged, 2);
  assert.deepEqual(r.behind, []);
});

test('a member that must give up everything', () => {
  const r = groupTarget(g([m('a', 41, {}, {}, { t: [0, 1] }), m('b', 42, {}, { t: [0, 1] })]))!;
  const a = r.members[0];
  assert.equal(a.giveAll, true);
  assert.equal(a.give, 2);
  assert.equal(a.epochBehind, 1);
  assert.equal(r.members[1].giveAll, false);
  assert.deepEqual(r.members[1].waitingOn, ['a']);
});

test('behind by several epochs', () => {
  const r = groupTarget(g([m('a', 39, { t: [0] }, { t: [0] }), m('b', 41, { t: [1] }, { t: [1] })]))!;
  assert.deepEqual(r.members.map((x) => x.epochBehind), [3, 1]);
  assert.deepEqual(r.behind.map((x) => x.id), ['a', 'b']);
});

test('past 48 cells, a bar in three segments', () => {
  const held = Array.from({ length: 49 }, (_, i) => i);
  const r = groupTarget(g([m('a', 41, { t: held.slice(0, 40) }, { t: held.slice(0, 40) }, { t: held.slice(40) })]))!;
  const a = r.members[0];
  assert.equal(MAX_CELLS, 48);
  assert.equal(a.bar, true);
  assert.deepEqual([a.kept, a.give, a.await], [40, 9, 0]);
  const small = groupTarget(g([m('a', 42, { t: held.slice(0, 48) }, { t: held.slice(0, 48) })]))!;
  assert.equal(small.members[0].bar, false);
});

test('a classic or a share group, or a group without member: nothing to show', () => {
  assert.equal(groupTarget({ type: 'classic', members: [{ id: 'a', client_id: 'a', client_host: '', assigned: { t: [0] } }] }), null);
  assert.equal(groupTarget({ members: [{ id: 'a', client_id: 'a', client_host: '' }] }), null);
  assert.equal(groupTarget(g([m('a', 7, {})], 7, 'share')), null);
  assert.equal(groupTarget(g([])), null);
  assert.equal(groupTarget({ type: 'consumer', members: null }), null);
});
