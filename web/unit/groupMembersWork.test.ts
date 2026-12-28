// The facts of the share of the work that the Members tab draws: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { memberShare } = await import('../src/lib/memberShare.ts');
const { arrived, concentration, work } = await import('../src/pages/group/members/work.ts');

const AT = 2_000_000;
type P = { m?: number; produced?: number | null; lag?: number; late?: boolean; leader?: number };
function build(n: number, parts: P[], o: { balance?: string; epoch?: number; members?: Record<number, object>; over?: boolean; events?: object[] } = {}) {
  const members = Array.from({ length: n }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.0.${i}`, assigned: { t: parts.flatMap((p, j) => (p.m === i ? [j] : [])) }, ...(o.epoch !== undefined ? { member_epoch: o.epoch, target: { t: parts.flatMap((p, j) => (p.m === i ? [j] : [])) } } : {}), ...o.members?.[i] }));
  const positions = parts.map((p, j) => ({ topic: 't', partition: j, member: p.m === undefined ? undefined : `m${p.m}`, leader: p.leader ?? 1, produced: p.produced === null ? undefined : (p.produced ?? 10), rate: 8, lag: p.lag ?? 0, behind: p.late ? 600_000 : 0 }));
  const brokers = [...new Set(positions.map((p) => p.leader))].map((id) => ({ id, rack: 'a' }));
  const detail = { at: AT * 1000, summary: { name: 'g', ...(o.over ? { rebalances: { over: true } } : {}) }, group: { name: 'g', state: 'Stable', members, ...(o.epoch !== undefined ? { assignment_epoch: o.epoch } : {}) }, positions, positions_total: parts.length, brokers, roles: {}, balance: { state: o.balance ?? 'balanced', members: [] } } as unknown as GroupDetail;
  const model = groupModel({ detail, grids: {}, at: AT * 1000 });
  const share = memberShare(detail);
  return { model, share, w: work({ model, share, group: detail, events: (o.events ?? []) as never }) };
}

test('shared by messages: the fair share of each, and the first partition without anything at fault', () => {
  const { w } = build(2, [{ m: 0 }, { m: 1 }]);
  assert.deepEqual([w.base, w.fair.messages, w.fair.partitions, w.epoch, w.idle, w.uneven], ['messages', 10, 1, null, false, false]);
  assert.equal(w.shown?.partition, 0);
  assert.deepEqual([w.slow, w.over, w.hot, w.orphans, w.moves, w.restless], [[], [], [], [], [], null]);
});

test('a rate that is not measured is not zero: no fair share of messages, the axis counts partitions', () => {
  const { w } = build(2, [{ m: 0 }, { m: 1, produced: null }]);
  assert.deepEqual([w.fair.messages, w.base, w.idle], [null, 'partitions', false]);
});

test('nothing produced: idle, counted in partitions', () => {
  const { w } = build(2, [{ m: 0, produced: 0 }, { m: 1, produced: 0 }]);
  assert.deepEqual([w.idle, w.base], [true, 'partitions']);
});

test('the slow members, and the most lagging partition is shown', () => {
  const { w } = build(2, [{ m: 0 }, { m: 1, late: true, lag: 5 }, { m: 1, late: true, lag: 50 }]);
  assert.deepEqual(w.slow.map((m) => m.id), ['m1']);
  assert.equal(w.shown?.partition, 2);
});

test('above its share only when the balance says so; a hot partition produces over four times the mean', () => {
  const parts = [{ m: 0, produced: 100 }, ...Array.from({ length: 9 }, () => ({ m: 1, produced: 1 }))];
  assert.deepEqual(build(2, parts).w.over, []);
  const { w } = build(2, parts, { balance: 'unbalanced' });
  assert.deepEqual([w.uneven, w.over.map((m) => m.id), w.hot.map((r) => r.partition), w.shown?.partition], [true, ['m0'], [0], 0]);
});

test('the heavy broker serves more than four partitions and twice the mean', () => {
  const parts = [...Array.from({ length: 8 }, () => ({ m: 0, leader: 1 })), { m: 0, leader: 2 }, { m: 0, leader: 3 }];
  assert.equal(build(1, parts).w.heavy?.id, 1);
  assert.equal(build(1, parts.slice(4)).w.heavy, null);
});

test('KIP-848 that converges: who gives back what to whom, counted in partitions', () => {
  const { w } = build(2, [{ m: 0 }, { m: 0 }], { epoch: 7, members: { 0: { member_epoch: 6, to_give_up: { t: [1] } }, 1: { target: { t: [1] } } } });
  assert.equal(w.epoch, 7);
  assert.deepEqual(w.moves.map((v) => [v.row.partition, v.from?.id, v.to.id]), [[1, 'm0', 'm1']]);
  assert.deepEqual([w.gives.get('m0')?.map((r) => r.partition), w.waits.get('m1')?.map((r) => r.partition), w.unknown.size, w.base, w.shown?.partition, w.orphans.length], [[1], [1], 0, 'partitions', 1, 0]);
});

test('behind the epoch without saying what it gives back: unknown', () => {
  const { w } = build(1, [{ m: 0 }], { epoch: 7, members: { 0: { member_epoch: 6 } } });
  assert.deepEqual([[...w.unknown], w.base], [['m0'], 'partitions']);
});

test('a member that leaves and comes back: rebalances counted over their hours; the partitions without reader', () => {
  const events = [0, 1, 2].map((i) => ({ type: 'group_rebalanced', ts_hi: (AT - 7200 + i * 3600) * 1000, details: { left: i ? ['m1'] : [], counted: true } }));
  const { w } = build(2, [{ m: 0 }, { m: 1 }, {}], { over: true, events });
  assert.deepEqual([w.restless?.n, w.restless?.hours, w.restless?.left, w.restless?.member?.id], [3, 2, 2, 'm1']);
  assert.deepEqual(w.orphans.map((r) => r.partition), [2]);
  assert.equal(w.shown?.partition, 1);
});

test('no member: nothing to divide, every partition waits for nobody', () => {
  const { w } = build(0, [{}, {}]);
  assert.deepEqual([w.fair.messages, w.fair.partitions, w.base, w.orphans.length, w.slow, w.over], [null, null, 'partitions', 2, [], []]);
});

test('arrived: when the member joined, in seconds', () => {
  const { model } = build(1, [{ m: 0 }]);
  const e = (ts: number, joined: string[]) => ({ type: 'group_members_changed', ts_hi: ts * 1000, details: { joined } });
  assert.equal(arrived(model.members[0], [e(30, ['m0']), e(20, ['m0']), e(10, ['x'])]), 20);
  assert.equal(arrived(model.members[0], []), null);
});

test('the few partitions that carry half of the read rate, and none from a reading that is not whole', () => {
  const rows = [90, 5, 5, 5, 5, 5, 5, 5].map((read, partition) => ({ topic: 't', partition, read }));
  const c = concentration(rows, 8)!;
  assert.deepEqual(c.parts.map((p) => p.partition), [0]);
  assert.equal(c.share, 0.72);
  assert.equal(concentration(rows, 9), null);
  assert.equal(concentration([{ ...rows[0], read: null }, ...rows.slice(1)], 8), null);
  assert.equal(concentration(rows.map((r) => ({ ...r, read: 5 })), 8), null);
});
