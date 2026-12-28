// The geometry of the drawing of the Lag tab: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { story } = await import('../src/lib/groupDay.ts');
const { lagFrame } = await import('../src/pages/group/lag/frame.ts');

const AT = 2_000_000;
const AXES = ['host', 'member', 'client_rack', 'broker', 'broker_rack', 'subnet', 'topic'] as const;
const range = (n: number) => Array.from({ length: n }, (_, i) => i);
interface O { late?: number[]; past?: number[]; members?: number; topics?: number; w?: number; h?: number; chosen?: string; rises?: number | null }

function draw(n: number, axis: (typeof AXES)[number], o: O = {}) {
  const count = o.members ?? 4;
  const members = range(count).map((i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.0.${i >> 1}`, rack: `r${i % 3}` }));
  const positions = range(n).map((p) => ({ topic: `t${p % (o.topics ?? 1)}`, partition: p, member: count ? `m${p % count}` : undefined, leader: 1 + (p % 6), produced: 1 + p, rate: 3, lag: o.late?.includes(p) ? 900 : 0, behind: o.late?.includes(p) ? 600_000 : 0, beyond_end: o.past?.includes(p) ? 4 : undefined }));
  const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members }, positions, positions_total: n, brokers: range(6).map((i) => ({ id: i + 1, rack: `b${i % 3}` })), roles: {} } as unknown as GroupDetail;
  const model = groupModel({ detail, grids: {}, at: AT * 1000 });
  return lagFrame({ model, story: story(model, []), axis, w: o.w ?? 1131, h: o.h ?? 535, chosen: o.chosen ? { kind: 'partition', key: o.chosen } : null, rises: o.rises ?? null, past: false, offsetMin: 0 });
}
type Frame = ReturnType<typeof draw>;

/** Boxes of a same column, from top to bottom: inside the drawing, none over another. */
function apart(boxes: { y: number; h: number }[], f: Frame, what: string) {
  const l = [...boxes].sort((a, b) => a.y - b.y);
  l.forEach((b, i) => {
    assert.ok(b.h >= 0 && b.y >= 38 - 1e-6 && b.y + b.h <= f.h - 28 + 1e-6, `${what} ${i} out: ${b.y} ${b.h}`);
    if (i) assert.ok(b.y >= l[i - 1].y + l[i - 1].h - 1e-6, `${what} ${i} over`);
  });
}
function holds(f: Frame, n: number) {
  assert.equal(f.lines.length, n);
  apart(f.lines.map((l) => ({ y: l.c - l.h / 2, h: l.h })), f, 'line');
  apart(f.members, f, 'member');
  apart(f.values, f, 'value');
  apart(f.names.map((m) => ({ y: m.c - m.h / 2, h: m.h })), f, 'name');
  // The ribbons that arrive on a same side never cover each other (1.2 px is the least width, 0.8 of it is taken off).
  for (const from of ['line', 'member'] as const) {
    const l = f.ribbons.filter((r) => r.from === from).sort((a, b) => a.y1 - b.y1);
    for (let i = 1; i < l.length; i++) if (l[i].x1 === l[i - 1].x1) assert.ok(l[i].y1 >= l[i - 1].y1 + l[i - 1].w1 - 1e-6, `${from} ribbon ${i}`);
  }
  assert.ok(f.hoursY <= f.h);
}

test('the columns at the three widths', () => {
  for (const w of [971, 1131, 1611]) {
    const { x } = draw(12, 'host', { w });
    const all = [x.l0, x.l1, x.p0, x.p1, x.a0, x.a1, x.m0!, x.m1!, x.h0, x.h1];
    assert.ok(all.every((v, i) => !i || v >= all[i - 1]), `${w}`);
    assert.deepEqual([x.l0, x.l1 - x.l0, Math.round(x.h1)], [14, 128, w - 14]);
    assert.ok(x.a1 - x.a0 > 150);
    const b = draw(12, 'broker', { w }).x;
    assert.deepEqual([b.m0, b.l1 - b.l0, Math.round(b.h1)], [null, 162, w - 14]);
  }
  assert.equal(draw(12, 'host', { w: 971 }).x.h1 - draw(12, 'host', { w: 971 }).x.h0, 224);
  assert.ok(Math.abs(draw(12, 'host', { w: 1611 }).x.p1 - draw(12, 'host', { w: 1611 }).x.p0 - (136 + 0.02 * 480)) < 1e-6);
});

test('nothing leaves the drawing or covers another, on every axis', () => {
  const cases: [number, O][] = [[12, { late: [0, 4, 8], members: 8 }], [48, { members: 5 }], [12, { late: range(12) }], [12, {}], [6, { late: range(6), members: 0 }], [48, { topics: 2, past: range(48).filter((p) => p % 2 === 0), members: 4 }], [48, { members: 48 }]];
  for (const [n, o] of cases)
    for (const axis of AXES)
      for (const h of [300, 535, 800]) holds(draw(n, axis, { ...o, h }), n);
});

test('the height never goes under 420', () => {
  assert.deepEqual([draw(12, 'host', { h: 300 }).h, draw(12, 'host', { h: 300 }).minH, draw(12, 'host', { h: 700 }).h], [420, 420, 700]);
});

test('the two sides of an axis: members on the side of the readers only', () => {
  const client = draw(12, 'host', { late: [0], members: 8 });
  assert.deepEqual([client.side, client.members.length, client.empty], ['client', 8, null]);
  const broker = draw(12, 'broker', { late: [0], members: 8 });
  assert.deepEqual([broker.side, broker.members.length], ['broker', 0]);
  assert.ok(broker.ribbons.some((r) => r.from === 'source'));
  const nobody = draw(6, 'broker', { late: range(6), members: 0 });
  assert.equal(nobody.stubs.length, 6);
  assert.ok(nobody.empty);
});

test('thin lines up to date: one name for those of a same state in a value, with the topics when several', () => {
  assert.equal(draw(12, 'host').names.length, 0);
  const f = draw(48, 'host', { topics: 2, past: [0, 4] });
  assert.equal(f.named, false);
  assert.deepEqual(uniqueStates(f), ['ok', 'past']);
  const past = f.names.find((n) => n.state === 'past')!;
  assert.deepEqual([past.partitions, past.topics], [[0, 4], ['t0']]);
  assert.ok(f.names.some((n) => n.topics.length === 2 && n.partitions === null));
});
const uniqueStates = (f: Frame) => [...new Set(f.names.map((n) => n.state))].sort();

test('the value that carries the lag: large and red only when the axis explains it', () => {
  const f = draw(12, 'member', { late: [0, 4, 8] });
  assert.deepEqual(f.values.map((v) => v.red), [true, false, false, false]);
  assert.equal(f.values[0].kind, 'fault');
  assert.ok(draw(12, 'member', { late: [0] }).values.every((v) => !v.red));
});

test('ribbons from the calmest to the gravest, the chosen one last', () => {
  const f = draw(12, 'host', { late: [0], past: [1] });
  const rank = f.ribbons.map((r) => ({ ok: 0, unknown: 0, past: 1, late: 2 })[r.state]);
  assert.deepEqual(rank, [...rank].sort());
  const picked = draw(12, 'host', { late: [0], chosen: 't0/3' });
  assert.equal(picked.ribbons.at(-1)!.row.partition, 3);
  assert.deepEqual(picked.lines.filter((l) => l.chosen).map((l) => l.row.partition), [3]);
});

test('one scale for the areas, and no mark for a moment out of the period', () => {
  const f = draw(12, 'host', { late: [0, 4], rises: AT - 3600 });
  // No grid: nothing is measured over the period.
  assert.equal(f.areaK, 0);
  assert.deepEqual(f.marks.map((m) => m.kind), ['rises']);
  assert.ok(f.marks[0].x > f.x.a0 && f.marks[0].x <= f.x.a1);
  // Its words are on a line of their own, under the heads and over every curve; without a mark the lines keep that room.
  assert.ok(f.marks[0].ty > 30 && f.marks[0].ty < f.lines[0].c - f.lines[0].h / 2, `${f.marks[0].ty} ${f.lines[0].c}`);
  assert.ok(f.lines[0].c > draw(12, 'host', { late: [0, 4] }).lines[0].c);
  assert.deepEqual(draw(12, 'host', { late: [0], rises: AT - 2 * 86_400 }).marks, []);
  assert.deepEqual(draw(12, 'host', { rises: AT - 3600 }).marks, []);
});
