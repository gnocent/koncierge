// Unit tests of what the Members tab says of the share of the work: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Balance, BalanceMember, GroupDetail, GroupMember, Position } from '../src/lib/api/groups.ts';
import { en, fr } from '../src/lib/i18n/groupMembers.ts';
import { memberShare } from '../src/lib/memberShare.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const member = (id: string, host: string, partitions: number[] = [], over: Partial<GroupMember> = {}): GroupMember => ({ id, client_id: `c-${id}`, client_host: host, assigned: partitions.length ? { t: partitions } : {}, ...over });
const pos = (partition: number, m: string | undefined, over: Partial<Position> = {}): Position => ({ topic: 't', partition, member: m, lag: 0, rate: 10, produced: 10, behind: 0, ...over });
const total = (m: GroupMember, over: Partial<BalanceMember> = {}): BalanceMember => {
  const n = Object.values(m.assigned ?? {}).flat().length;
  return { id: m.id, partitions: n, rate: 10 * n, read: 10 * n, lag: 0, behind_ms: 0, ...over };
};

function group(members: GroupMember[], balance: Partial<Balance> = {}, extra: Record<string, unknown> = {}, grp: Record<string, unknown> = {}): GroupDetail {
  return {
    summary: { name: 'g' },
    group: { name: 'g', state: 'Stable', members, ...grp },
    positions: [],
    positions_total: members.reduce((a, m) => a + Object.values(m.assigned ?? {}).flat().length, 0),
    balance: { state: 'balanced', members: members.map((m) => total(m)), ...balance },
    ...extra,
  } as unknown as GroupDetail;
}

test('2 000 partitions on 50 members and 10 machines, one of them late: totals of the balance, machines and racks in the order of their names', () => {
  const members = range(50).map((i) => member(`m${i}`, `host-${Math.floor(i / 5) + 1}`, range(40).map((p) => i * 40 + p), { rack: `r${(Math.floor(i / 5) % 2) + 1}` }));
  const balance = members.map((m) => (m.client_host === 'host-3' ? total(m, { read: 100, lag: 5000, behind_ms: 120_000 }) : total(m)));
  const page = range(100).map((p) => pos(p, `m${Math.floor(p / 40)}`));
  const s = memberShare(group(members, { members: balance, fair_rate: 400 }, { positions: page, positions_total: 2000 }));
  assert.equal(s.partial, false);
  assert.equal(s.members.length, 50);
  assert.deepEqual([s.members[0].partitions, s.members[0].produced, s.members[0].read, s.members[0].late], [40, 400, 400, false]);
  assert.deepEqual(s.fair, { partitions: 40, produced: 400 });
  assert.deepEqual(s.machines.map((m) => m.host), range(10).map((i) => `host-${i + 1}`));
  const slow = s.machines[2];
  assert.deepEqual([slow.rack, slow.members.length, slow.partitions, slow.read, slow.lag, slow.late], ['r1', 5, 200, 500, 25000, true]);
  assert.deepEqual(s.racks.map((r) => [r.rack, r.machines.length]), [['r1', 5], ['r2', 5]]);
  assert.deepEqual(s.verdict, { code: 'someLate', values: { n: 5, total: 50 } });
});

test('48 members of 50 without a partition: counted, named, and the majority', () => {
  const members = range(50).map((i) => member(`m${i}`, 'h', i < 2 ? [i] : []));
  const s = memberShare(group(members, { state: 'idle' }));
  assert.equal(s.idle.count, 48);
  assert.equal(s.idle.names[0], 'c-m2');
  assert.equal(s.idle.most, true);
  assert.equal(s.verdict.code, 'ok');
  assert.deepEqual([s.members[2].partitions, s.members[2].lag, s.members[2].late], [0, 0, false]);
});

test('no member', () => {
  const s = memberShare(group([], { state: 'no_member', members: undefined }, { positions: [pos(0, undefined)], positions_total: 1 }, { members: null }));
  assert.deepEqual([s.members, s.machines, s.racks], [[], [], []]);
  assert.deepEqual(s.fair, { partitions: null, produced: null });
  assert.deepEqual(s.verdict, { code: 'noMember', values: {} });
  assert.deepEqual(s.idle, { count: 0, names: [], most: false });
});

test('no member because the coordinator is lost is not "no member"', () => {
  const s = memberShare(group([], {}, { coord_lost: { since: 1, cause: 'aside' } }));
  assert.equal(s.verdict.code, 'notMeasured');
});

test('KIP-848 converging: who waits, who gives back, who blocks', () => {
  const a = member('a', 'h1', [0, 1], { member_epoch: 4, target: { t: [0] }, to_give_up: { t: [1] } });
  const b = member('b', 'h2', [], { member_epoch: 5, target: { t: [1] } });
  const s = memberShare(group([a, b], {}, { lagging: { a: 111 } }, { epoch: 5 }));
  assert.equal(s.epoch, 5);
  assert.deepEqual([s.members[0].behindEpoch, s.members[0].laggingSince, s.members[0].toGiveUp], [true, 111, [{ topic: 't', partition: 1 }]]);
  assert.deepEqual([s.members[1].behindEpoch, s.members[1].waits, s.members[1].toGiveUp], [false, [{ topic: 't', partition: 1 }], []]);
  assert.deepEqual(s.verdict, { code: 'blocking', values: { from: 'c-a', to: 'c-b', partition: 1, n: 1 } });
});

test('a member behind whose part to give back is not known is not said to give back nothing', () => {
  const a = member('a', 'h1', [0], { member_epoch: 4 });
  const s = memberShare(group([a], {}, {}, { epoch: 4, assignment_epoch: 5 }));
  assert.equal(s.members[0].behindEpoch, true);
  assert.equal(s.members[0].toGiveUp, null);
});

test('every member behind; one alone too', () => {
  const late = (m: GroupMember) => total(m, { behind_ms: 60_000 });
  const two = [member('a', 'h1', [0]), member('b', 'h2', [1])];
  assert.deepEqual(memberShare(group(two, { members: two.map(late) })).verdict, { code: 'noneKeeps', values: { n: 2 } });
  assert.deepEqual(memberShare(group([two[0]], { members: [late(two[0])] })).verdict, { code: 'noneKeeps', values: { n: 1 } });
});

test('unbalanced and nobody late: who is above the fair share, and by how much', () => {
  const two = [member('a', 'h1', [0, 1, 2]), member('b', 'h2', [3])];
  const s = memberShare(group(two, { state: 'unbalanced', fair_rate: 20 }));
  assert.deepEqual(s.verdict, { code: 'unbalanced', values: { n: 1, member: 'c-a', percent: 50 } });
});

test('no balance: a whole page is enough, a partial one is said partial, and what is not measured is null', () => {
  const a = member('a', 'h1', [0, 1]);
  const none = { state: 'unmeasured' as const, members: undefined };
  const whole = memberShare(group([a], none, { positions: [pos(0, 'a'), pos(1, 'a', { lag: 3, behind: 70_000 })] }));
  assert.deepEqual([whole.partial, whole.members[0].partial, whole.members[0].produced, whole.members[0].lag, whole.members[0].late], [false, false, 20, 3, true]);
  const part = memberShare(group([a], none, { positions: [pos(0, 'a')] }));
  assert.deepEqual([part.partial, part.members[0].partial, part.members[0].partitions, part.members[0].late], [true, true, 2, null]);
  assert.equal(part.verdict.code, 'notMeasured');
  const unknown = memberShare(group([a], none, { positions: [pos(0, 'a'), pos(1, 'a', { rate: undefined, lag: undefined, behind: null })] }));
  assert.deepEqual([unknown.members[0].read, unknown.members[0].lag, unknown.members[0].late, unknown.fair.produced], [null, null, null, 20]);
});

test('a machine whose members declare no rack goes without a rack, last', () => {
  const s = memberShare(group([member('a', 'h1', [0]), member('b', 'h2', [1], { rack: 'r1' })]));
  assert.deepEqual(s.racks.map((r) => [r.rack, r.machines.map((m) => m.host)]), [['r1', ['h2']], [null, ['h1']]]);
});

test('every verdict has its sentence in both languages', () => {
  const keys = ['noMember', 'blocking', 'noneKeeps.one', 'noneKeeps.other', 'someLate.one', 'someLate.other', 'unbalanced.one', 'unbalanced.other', 'uneven', 'ok', 'notMeasured'];
  for (const c of [fr, en] as Record<string, string>[]) assert.deepEqual(Object.keys(c).sort(), keys.map((k) => `gmembers.verdict.${k}`).sort());
});
