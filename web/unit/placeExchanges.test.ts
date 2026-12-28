// Unit tests of the drawing of the exchanges: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Exchanges } from '../src/lib/api/home.ts';
import { measuredRate, fold, layout, OTHERS, type Box, type Line, type Row } from '../src/pages/place/map/exchanges.ts';

function data(racks = 3, families = 12, groups = 12): Exchanges {
  const names = Array.from({ length: racks }, (_, i) => `r${i}`);
  return {
    at: 0,
    live: true,
    unit: 'bytes',
    total: { in: 3e6 * families, read: 1e6 },
    families: Array.from({ length: families }, (_, i) => ({ name: `f${i}`, topics: 1, rate: 3e6 })),
    groups: Array.from({ length: groups }, (_, i) => ({ name: `g${i}`, groups: 1, rate: 1e5, state: 'ok' as const })),
    racks: names.map((name, i) => ({ name, rate: (3e6 * families) / racks, brokers: [{ id: i, rate: 1 }] })),
    to_rack: names.flatMap((rack) => Array.from({ length: families }, (_, i) => ({ family: `f${i}`, rack, rate: 3e6 / racks }))),
    from_rack: names.flatMap((rack) => Array.from({ length: groups }, (_, i) => ({ group: `g${i}`, rack, rate: 1e5 / racks }))),
    copies: names.flatMap((from) => names.map((to) => ({ from, to, rate: 2e6 }))),
  };
}
const rows = (d: Exchanges, per: number) => new Map<string, Row[]>(d.racks.map((r) => [r.name, Array.from({ length: per }, (_, i) => ({ id: `${r.name}-${i}`, label: `b${i}`, rate: 1 }))]));
const apart = (l: Box[]) => l.every((a, i) => l.slice(i + 1).every((b) => a.y + a.h <= b.y + 0.01 || b.y + b.h <= a.y + 0.01 || a.x + a.w <= b.x + 0.01 || b.x + b.w <= a.x + 0.01));
const inside = (a: Box, b: Box) => a.x >= b.x - 0.01 && a.y >= b.y - 0.01 && a.x + a.w <= b.x + b.w + 0.01 && a.y + a.h <= b.y + b.h + 0.01;

for (const [name, d, per, w, h] of [
  ['3 racks', data(), 4, 1100, 520],
  ['9 racks', data(9), 3, 1100, 520],
  ['a crowd', data(3, 13, 13), 40, 1100, 520],
  ['narrow', data(), 4, 390, 400],
] as const) {
  test(`${name}: nothing overlaps nor leaves the drawing`, () => {
    const got = layout(d, rows(d, per), w, h);
    const all = { x: 0, y: 0, w: got.width, h: got.height };
    for (const list of [got.families, got.racks, [...got.groups, ...got.copies]]) {
      assert.ok(apart(list));
      assert.ok(list.every((b) => inside(b, all)));
    }
    assert.ok(got.racks.every((r) => apart(r.rows) && r.rows.every((x) => inside(x, r))));
    // One scale: every ribbon as thick as its rate, and held by both its ends.
    const scale = got.ribbons.filter((r) => r.points[0].w > 0.8).map((r) => r.points[0].w / r.rate);
    assert.ok(Math.max(...scale) - Math.min(...scale) < 1e-9);
    for (const r of got.racks) {
      const into = got.ribbons.filter((x) => x.kind === 'produced' && x.to === r.name);
      assert.ok(into.reduce((a, x) => a + x.rate * Math.min(...scale), 0) <= r.h);
    }
  });
}

test('a copy says whether it leaves its rack', () => {
  const got = layout(data(), rows(data(), 4), 1100, 520);
  const copies = got.ribbons.filter((r) => r.kind === 'copy');
  assert.equal(copies.filter((r) => r.crosses).length, 6);
  assert.equal(copies.filter((r) => !r.crosses).length, 3);
  assert.equal(got.copies[0].rate, 6e6);
  assert.equal(got.copies[0].crossing, 4e6);
});

test('what is not measured has no ribbon and no figure', () => {
  const d = data(2, 2, 1);
  d.total = {};
  d.families = d.families.map((f) => ({ name: f.name, topics: 1, unmeasured: 3 }));
  d.racks = d.racks.map((r) => ({ name: r.name, brokers: [] }));
  d.groups = [{ name: 'g0', groups: 1 }];
  d.to_rack = d.from_rack = d.copies = [];
  const got = layout(d, new Map(), 1100, 520);
  assert.deepEqual(got.ribbons, []);
  assert.ok(got.families.every((f) => f.rate === undefined));
  assert.ok(got.racks.every((r) => r.rate === undefined && r.share === undefined));
  assert.ok(got.copies.every((c) => c.rate === undefined));
});

test('the lines that do not fit are gathered with the others, their ribbons too', () => {
  const line = (id: string, rate?: number, others = false): Line => ({ id, name: id, others, count: others ? 5 : 1, rate, unmeasured: 0 });
  const got = fold([line('a', 9), line('b', 5), line('c', 2), line(OTHERS, 1, true)], 3);
  assert.deepEqual(got.map((l) => [l.id, l.count, l.rate]), [['a', 1, 9], ['b', 1, 5], [OTHERS, 6, 3]]);
  assert.equal(fold([line('a'), line('b'), line('c')], 2)[1].rate, undefined);
  const d = data(3, 40, 40);
  const drawn = layout(d, rows(d, 4), 1100, 520);
  assert.ok(drawn.families.length < 40);
  const into = drawn.ribbons.filter((r) => r.kind === 'produced').reduce((a, r) => a + r.rate, 0);
  assert.ok(Math.abs(into - 40 * 3e6) < 1);
});

test('a sum of 0 with partitions out of it was not measured', () => {
  assert.equal(measuredRate(0, 12), undefined);
  assert.equal(measuredRate(0), 0);
  assert.equal(measuredRate(5, 12), 5);
  assert.equal(measuredRate(undefined, 12), undefined);
});
