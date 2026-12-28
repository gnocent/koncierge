// The geometry of the drawing of the Members tab: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { memberShare } = await import('../src/lib/memberShare.ts');
const { work } = await import('../src/pages/group/members/work.ts');
const { membersFrame } = await import('../src/pages/group/members/frame.ts');

const AT = 2_000_000;
type P = { m?: number; produced?: number | null; late?: boolean; leader?: number };
const spread = (n: number, members: number, o: Partial<P> = {}): P[] => Array.from({ length: n }, (_, i) => ({ m: i % members, leader: 1 + (i % 6), ...o }));
function draw(n: number, parts: P[], o: { w?: number; h?: number; epoch?: number; members?: Record<number, object>; chosen?: { kind: 'partition'; key: string } } = {}) {
  const held = (i: number) => ({ t: parts.flatMap((p, j) => (p.m === i ? [j] : [])) });
  const members = Array.from({ length: n }, (_, i) => ({ id: `m${i}`, client_id: `app-${String(i).padStart(2, '0')}`, client_host: `10.0.0.${i >> 1}`, rack: 'a', assigned: held(i), ...(o.epoch !== undefined ? { member_epoch: o.epoch, target: held(i) } : {}), ...o.members?.[i] }));
  const positions = parts.map((p, j) => ({ topic: 't', partition: j, member: p.m === undefined ? undefined : `m${p.m}`, leader: p.leader ?? 1, produced: p.produced === null ? undefined : (p.produced ?? 4), rate: 3, lag: p.late ? 9 : 0, behind: p.late ? 600_000 : 0 }));
  const brokers = [...new Set(positions.map((p) => p.leader))].map((id) => ({ id, rack: id % 2 ? 'a' : 'b' }));
  const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members, ...(o.epoch !== undefined ? { assignment_epoch: o.epoch } : {}) }, positions, positions_total: parts.length, brokers, roles: {}, balance: { state: 'balanced', members: [] } } as unknown as GroupDetail;
  const model = groupModel({ detail, grids: {}, at: AT * 1000 });
  const w = work({ model, share: memberShare(detail), group: detail, events: [] });
  return { w, f: membersFrame({ model, work: w, base: w.base, chosen: o.chosen ?? null, w: o.w ?? 1131, h: o.h ?? 579 }) };
}
type Frame = ReturnType<typeof draw>['f'];
const lines = (f: Frame) => f.machines.flatMap((m) => m.lines);
const finite = (v: unknown): boolean => (typeof v === 'number' ? Number.isFinite(v) : v && typeof v === 'object' ? Object.entries(v).every(([k, x]) => k === 'row' || k === 'member' || k === 'machine' || k === 'rows' || k === 'broker' || k === 'move' || finite(x)) : true);

/** No ribbon covers another on the same side (both ends of a ribbon are `w` thick: the sides carry the same). */
function ribbonsApart(f: Frame) {
  for (const side of ['y0', 'y1'] as const) {
    const l = [...f.ribbons].sort((a, b) => a[side] - b[side]);
    for (let i = 1; i < l.length; i++) assert.ok(l[i][side] >= l[i - 1][side] + l[i - 1].w - 1e-6, `${side} ${i}`);
  }
}

test('the columns at the three widths', () => {
  for (const [w, m0] of [[971, 208], [1131, 240], [1611, 336]]) {
    const { f } = draw(4, spread(12, 4), { w });
    assert.deepEqual(f.x, { b0: 14, b1: 158, m0, s0: m0 + 168, s1: w - 307, v0: w - 296, h0: w - 165, h1: w - 14 });
  }
});

test('one line of the fair share for every row, and the segments of a member stay in the bar', () => {
  const { w, f } = draw(4, spread(10, 4));
  assert.ok(Math.abs(f.fairX! - (f.x.s0 + w.fair.messages! * f.px)) < 1e-6);
  for (const l of lines(f)) {
    assert.equal(l.parts[0].x, f.x.s0);
    assert.ok(l.x1 <= f.x.s1 + 1e-6);
    for (let i = 1; i < l.parts.length; i++) assert.ok(l.parts[i].x >= l.parts[i - 1].x1);
  }
});

test('ribbons: apart on both sides; late, hot and chosen ones alone, drawn from the calmest to the worst', () => {
  const parts = spread(24, 4);
  parts[5] = { ...parts[5], late: true };
  parts[6] = { ...parts[6], produced: 200 };
  const { f } = draw(4, parts, { chosen: { kind: 'partition', key: 't/1' } });
  ribbonsApart(f);
  assert.deepEqual([...new Set(f.ribbons.map((r) => r.tone))], ['plain', 'hot', 'late']);
  assert.ok(f.ribbons.some((r) => r.rows.length === 1 && r.rows[0].partition === 1));
  assert.ok(finite(f));
});

test('a name the line of the fair share would cross steps aside', () => {
  // Wide bars, the line falls a few px after the start of the second segment of a member: its name goes after it.
  const { f } = draw(2, [{ m: 0, produced: 9 }, { m: 0, produced: 9 }, { m: 1, produced: 2 }]);
  const [first, second] = lines(f)[0].parts;
  assert.ok(first.x < f.fairX! && second.x < f.fairX!);
  assert.equal(first.tx, first.x + 8);
  assert.equal(second.say, 'full');
  assert.notEqual(second.tx, second.x + 8);
  assert.ok(second.tx >= f.fairX! + 8 || second.tx <= f.fairX! - 40);
});

test('1, 4, 14 and 40 members: the machines fill the height, rows never under 34 px, a drawing taller than the card beyond what it holds', () => {
  for (const n of [1, 4, 14, 40]) {
    const { f } = draw(n, spread(Math.max(n, 12), n));
    const gaps = 12 * (f.machines.length - 1);
    assert.ok(f.rowH >= 34, `${n}: ${f.rowH}`);
    assert.equal(f.machines[0].y0, 40);
    assert.ok(Math.abs(f.machines.at(-1)!.y1 - f.foot) < 1e-6);
    assert.equal(f.tight, f.rowH < 48);
    assert.equal(f.barH, f.tight ? f.rowH - 10 : Math.min(Math.round((f.foot - 40) / 9.3), f.rowH - 22));
    assert.equal(f.h, Math.max(579, 40 + 14 + 34 * n + gaps));
    assert.equal(f.h > 579, n >= 14);
    ribbonsApart(f);
  }
});

test('beyond 14 brokers a rack is one box', () => {
  const { f } = draw(4, spread(32, 4).map((p, i) => ({ ...p, leader: 1 + (i % 16) })));
  assert.deepEqual(f.racks.map((r) => [r.rack, r.n, r.brokers.length]), [['a', 8, 0], ['b', 8, 0]]);
  assert.ok(f.ribbons.every((r) => r.broker === null));
  ribbonsApart(f);
});

test('convergence: an arrow from the partition given back to the one awaited, and no row without reader', () => {
  const { f } = draw(2, [{ m: 0 }, { m: 0 }], { epoch: 7, members: { 0: { member_epoch: 6, to_give_up: { t: [1] } }, 1: { target: { t: [1] } } } });
  const [from, to] = lines(f);
  const given = from.parts.find((p) => p.how === 'gives')!, awaited = to.parts.find((p) => p.how === 'waits')!;
  assert.equal(f.arrows.length, 1);
  assert.ok(f.arrows[0].x0 >= given.x && f.arrows[0].x0 <= given.x1 && f.arrows[0].x1 >= awaited.x && f.arrows[0].x1 <= awaited.x1);
  assert.ok(f.arrows[0].y1 > f.arrows[0].y0);
  assert.equal(f.orphans, null);
  assert.equal(f.ribbons.filter((r) => r.tone === 'waited').length, 1);
});

test('the partitions without reader have their row at the foot', () => {
  const { f } = draw(2, [{ m: 0 }, { m: 1 }, {}]);
  assert.deepEqual(f.orphans!.rows.map((r) => r.partition), [2]);
  assert.ok(f.orphans!.y0 >= f.machines.at(-1)!.y1 && Math.abs(f.orphans!.y1 - f.foot) < 1e-6);
});

test('no member: no panel and no division by zero', () => {
  const { f } = draw(0, [{}, {}]);
  assert.deepEqual([f.machines, f.ribbons, f.arrows, f.fairX, f.orphans], [[], [], [], null, null]);
  assert.ok(finite(f));
});

test('a rate not measured: counted in partitions, a segment each', () => {
  const { f } = draw(2, [{ m: 0, produced: null }, { m: 1 }]);
  const [a, b] = lines(f).map((l) => l.parts[0]);
  assert.ok(Math.abs(a.x1 - a.x - (b.x1 - b.x)) < 1e-6 && a.x1 > a.x);
  assert.equal(a.done, null);
  assert.ok(finite(f));
});
