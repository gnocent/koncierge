// The geometry of the drawing of the Description tab of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { memberShare } = await import('../src/lib/memberShare.ts');
const { plan } = await import('../src/pages/group/description/plan.ts');

const AT = 2_000_000;
type P = { m?: number; topic?: string; rack?: string | null; produced?: number | null; past?: number };
interface O { w?: number; h?: number; name?: string; racks?: (string | null)[]; hosts?: (i: number) => string; epoch?: number; members?: Record<number, object>; chosen?: { kind: 'member' | 'host' | 'topic' | 'partition'; key: string } }
const RACKS = ['a', 'b', 'c'];
const spread = (n: number, members: number, topics = 1): P[] => Array.from({ length: n }, (_, i) => ({ m: members ? i % members : undefined, topic: `t${i % topics}` }));

function draw(members: number, parts: P[], o: O = {}) {
  const rackOf = (i: number) => (o.racks ? o.racks[i % o.racks.length] : RACKS[i % 3]);
  const numbers = parts.map((p, j) => parts.slice(0, j).filter((q) => (q.topic ?? 't') === (p.topic ?? 't')).length);
  const held = (i: number) => Object.fromEntries([...new Set(parts.map((p) => p.topic ?? 't'))].map((t) => [t, parts.flatMap((p, j) => (p.m === i && (p.topic ?? 't') === t ? [numbers[j]] : []))]));
  const list = Array.from({ length: members }, (_, i) => ({ id: `m${i}`, client_id: `app-${String(i).padStart(2, '0')}`, client_host: o.hosts?.(i) ?? `10.0.0.${i >> 1}`, ...(rackOf(i >> 1) ? { rack: rackOf(i >> 1) } : {}), assigned: held(i), ...(o.epoch !== undefined ? { member_epoch: o.epoch, target: held(i) } : {}), ...o.members?.[i] }));
  const positions = parts.map((p, j) => ({ topic: p.topic ?? 't', partition: numbers[j], member: p.m === undefined ? undefined : `m${p.m}`, leader: 1 + (j % 3), produced: p.produced === null ? undefined : (p.produced ?? 4), rate: 3, lag: 0, behind: 0, beyond_end: p.past }));
  const brokers = [1, 2, 3].map((id) => ({ id, rack: RACKS[id - 1] }));
  const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: o.name ?? 'g', state: 'Stable', members: list, ...(o.epoch !== undefined ? { assignment_epoch: o.epoch } : {}) }, positions, positions_total: parts.length, brokers, roles: { coordinator: { id: 1, coordinated: 2 } }, balance: { state: 'balanced', members: [] } } as unknown as GroupDetail;
  const model = groupModel({ detail, grids: {}, at: AT * 1000 });
  return plan({ model, share: memberShare(detail), group: detail, w: o.w ?? 1131, h: o.h ?? 580, chosen: o.chosen ?? null });
}
type Plan = ReturnType<typeof draw>;
const EPS = 1e-6;
const seats = (p: Plan) => p.lanes.flatMap((l) => l.machines.flatMap((m) => m.seats));

/** Boxes one under the other, inside their frame. */
function stacked(l: { y0: number; y1: number }[], y0: number, y1: number, what: string) {
  let at = y0;
  for (const b of [...l].sort((a, b) => a.y0 - b.y0)) {
    assert.ok(b.y0 >= at - EPS, `${what} overlap: ${b.y0} < ${at}`);
    assert.ok(b.y1 <= y1 + EPS, `${what} out: ${b.y1} > ${y1}`);
    at = b.y1;
  }
}
const chipBoxes = (l: { x: number; y: number; w: number; h: number }[]) => l.map((c) => ({ x0: c.x, x1: c.x + c.w, y0: c.y - c.h / 2, y1: c.y + c.h / 2 }));
function apartBoxes(l: { x0: number; x1: number; y0: number; y1: number }[], what: string) {
  for (let i = 0; i < l.length; i++)
    for (let j = i + 1; j < l.length; j++) assert.ok(l[i].x1 <= l[j].x0 + EPS || l[j].x1 <= l[i].x0 + EPS || l[i].y1 <= l[j].y0 + EPS || l[j].y1 <= l[i].y0 + EPS, `${what} ${i} ${j}`);
}

function sound(p: Plan) {
  assert.ok(p.minH >= p.foot);
  assert.ok(!JSON.stringify(p).includes('NaN') && !/null null|undefined/.test(p.ribbons.map((r) => r.d).join()));
  stacked(p.lanes, p.top, p.foot, 'lanes');
  for (const l of p.lanes) {
    const chips = chipBoxes(l.sources);
    apartBoxes(chips, 'sources');
    for (const c of chips) assert.ok(c.y0 >= l.y0 - EPS && c.y1 <= l.y1 + EPS && c.x0 >= p.x.l0 && c.x1 <= p.x.l1 + EPS, `source out ${c.y0} ${c.y1} ${l.y0} ${l.y1}`);
    stacked(l.machines, l.y0, l.y1, 'machines');
    for (const m of l.machines) {
      assert.ok(m.x0 >= p.x.r0 && m.x1 <= p.x.r1);
      stacked(m.seats, m.y0, m.y1, 'seats');
      for (const s of m.seats) {
        const own = chipBoxes(s.chips);
        apartBoxes(own, 'chips');
        for (const c of own) assert.ok(c.y0 >= s.y0 - EPS && c.y1 <= s.y1 + EPS && c.x0 >= s.x0 && c.x1 <= s.name.x, `chip out ${c.x1} ${s.name.x}`);
      }
    }
  }
  for (const side of ['in', 'out'] as const) {
    const l = p.ribbons.filter((r) => r[side] !== null).sort((a, b) => a[side]! - b[side]!);
    for (const r of l) assert.ok(r[side]! - r.w / 2 >= p.core.waist[0] - EPS && r[side]! + r.w / 2 <= p.core.waist[1] + EPS, `${side} out of the waist`);
    for (let i = 1; i < l.length; i++) assert.ok(l[i][side]! - l[i].w / 2 >= l[i - 1][side]! + l[i - 1].w / 2 - EPS, `${side} overlap`);
  }
  stacked(p.topics.flatMap((t) => [t.head, t.body]), p.top, p.foot, 'topics');
  // One scale for every ribbon.
  if (!p.idle) for (const r of p.ribbons) if (r.kind !== 'past' && r.produced !== null) assert.ok(Math.abs(r.w - Math.max(2, r.produced * p.scale)) < EPS, `scale ${r.w}`);
}

test('the columns at the three widths', () => {
  const at = (w: number) => Object.values(draw(2, spread(4, 2), { w }).x).map((v) => Math.round(v));
  assert.deepEqual(at(971), [14, 156, 176, 312, 346, 571, 605, 957]);
  assert.deepEqual(at(1131), [14, 166, 200, 346, 410, 664, 728, 1117]);
  assert.deepEqual(at(1611), [14, 190, 248, 418, 564, 1034, 1179, 1597]);
  assert.equal(draw(2, spread(4, 2), { w: 390 }).w, 900);
});

test('nothing goes out nor covers: 12 to 48 partitions, one and four topics, the three widths', () => {
  for (const n of [12, 16, 17, 48])
    for (const topics of [1, 4])
      for (const w of [971, 1131, 1611]) {
        const p = draw(5, spread(n, 5, topics), { w });
        assert.equal(p.tight, n > 16);
        assert.equal(p.lanes.flatMap((l) => l.sources).length, n);
        assert.equal(seats(p).flatMap((s) => s.chips).length, n);
        assert.equal(p.topics.length, topics);
        assert.ok(p.feeds.length >= topics);
        sound(p);
      }
});

test('the ordinary drawing holds in the card, one ribbon by partition; in a grid, one by rack, topic and member', () => {
  const p = draw(4, spread(12, 4));
  assert.equal(p.minH, 580);
  assert.equal(p.ribbons.length, 12);
  assert.ok(draw(5, spread(48, 5)).ribbons.length <= 15);
});

test('a partition that receives far more than the others leaves the grid', () => {
  const parts = spread(24, 3);
  parts[0].produced = 100;
  const p = draw(3, parts);
  const out = p.lanes.flatMap((l) => l.sources).filter((s) => s.hot);
  assert.deepEqual(out.map((s) => s.row.partition), [0]);
  assert.ok(out[0].text);
  assert.ok(p.ribbons.some((r) => r.rows.length === 1 && r.rows[0].partition === 0));
  sound(p);
});

test('no member: the partitions stay, their ribbons stop in the consumer group', () => {
  for (const n of [12, 48]) {
    const p = draw(0, spread(n, 0));
    assert.ok(p.nobody);
    assert.equal(p.lanes.flatMap((l) => l.machines).length, 0);
    assert.ok(p.ribbons.every((r) => r.kind === 'unread' && r.out === null && r.stop));
    assert.deepEqual([p.core.cross, p.core.of], [0, n]);
    sound(p);
  }
});

test('partitions without reader among members', () => {
  const parts = spread(20, 4);
  parts[3].m = undefined;
  parts[9].m = undefined;
  const p = draw(4, parts);
  assert.equal(p.ribbons.filter((r) => r.kind === 'unread').flatMap((r) => r.rows).length, 2);
  sound(p);
});

test('a machine on two racks: drawn in each, tied when the lanes follow', () => {
  const p = draw(2, spread(6, 2), { hosts: () => 'h', members: { 0: { rack: 'a' }, 1: { rack: 'b' } } });
  const panels = p.lanes.flatMap((l) => l.machines);
  assert.deepEqual(panels.map((m) => [m.machine.host, m.part, m.also.length]), [['h', true, 0], ['h', true, 0]]);
  assert.equal(p.ties.length, 1);
  assert.equal(p.ties[0].racks, 2);
  sound(p);
});

test('a machine on two racks that are not next to each other says it instead', () => {
  const p = draw(4, spread(8, 4), { hosts: (i) => (i === 1 ? 'other' : i === 3 ? 'last' : 'h'), members: { 0: { rack: 'a' }, 1: { rack: 'b' }, 2: { rack: 'c' }, 3: { rack: 'b' } } });
  assert.equal(p.ties.length, 0);
  assert.deepEqual(p.lanes.flatMap((l) => l.machines).filter((m) => m.machine.host === 'h').map((m) => m.also), [['c'], ['a']]);
  sound(p);
});

test('KIP-848: one partition awaited and one to give back, in both densities', () => {
  for (const n of [6, 24]) {
    const parts = spread(n, 2);
    parts[3].m = undefined;
    const p = draw(2, parts, { epoch: 7, members: { 0: { member_epoch: 6, to_give_up: { t0: [3] }, assigned: { t0: parts.flatMap((x, j) => (x.m === 0 ? [j] : [])) } }, 1: { target: { t0: [...parts.flatMap((x, j) => (x.m === 1 ? [j] : [])), 3] } } } });
    const hows = seats(p).flatMap((s) => s.chips).filter((c) => c.row.partition === 3).map((c) => c.how).sort();
    assert.deepEqual(hows, ['keeps', 'waits']);
    const waits = p.ribbons.filter((r) => r.kind === 'waits');
    assert.equal(waits.length, 1);
    assert.ok(waits[0].dash);
    assert.ok(seats(p).find((s) => s.keeps)?.member.id === 'm0');
    sound(p);
  }
});

test('an unknown rack has its lane, at the end, and the count of the other racks is not said', () => {
  const p = draw(4, spread(12, 4), { members: { 2: { rack: undefined } } });
  assert.equal(p.lanes.at(-1)!.rack, null);
  assert.equal(p.core.cross, null);
  sound(p);
  assert.equal(typeof draw(4, spread(12, 4)).core.cross, 'number');
});

test('after the end of the log; nothing produced; a rate not measured stays null', () => {
  const parts = spread(8, 2);
  parts[0].past = 5;
  parts[1].produced = null;
  const p = draw(2, parts);
  assert.ok(p.ribbons.some((r) => r.kind === 'past' && r.w === 2.5));
  assert.ok(p.ribbons.some((r) => r.produced === null));
  assert.ok(p.topics[0].past);
  const still = draw(2, spread(8, 2).map((x) => ({ ...x, produced: 0 })));
  assert.ok(still.idle && still.ribbons.every((r) => r.w === 6));
  sound(still);
});

test('a very long name of consumer group holds on two lines', () => {
  const p = draw(2, spread(4, 2), { name: 'x'.repeat(200) });
  assert.equal(p.core.name.length, 2);
  assert.ok(p.core.name[1].endsWith('…'));
  sound(p);
});

test('what is chosen is marked from end to end and drawn last', () => {
  for (const chosen of [{ kind: 'member', key: 'm1' }, { kind: 'host', key: '10.0.0.0' }, { kind: 'partition', key: 't0/2' }, { kind: 'topic', key: 't0' }] as const) {
    const p = draw(4, spread(12, 4), { chosen });
    const on = p.ribbons.filter((r) => r.on);
    assert.ok(on.length);
    assert.deepEqual(p.ribbons.slice(-on.length), on);
  }
  assert.ok(seats(draw(4, spread(12, 4), { chosen: { kind: 'member', key: 'm1' } })).find((s) => s.member.id === 'm1')!.on);
});

test('48 members do not hold: the drawing is higher than the card', () => {
  const p = draw(48, spread(48, 48));
  assert.ok(p.minH > 580, String(p.minH));
  assert.equal(seats(p).length, 48);
  sound(p);
});
