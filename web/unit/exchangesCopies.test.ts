// The copies between racks say how many replicas they carry and how many are late: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Exchanges } from '../src/lib/api/home.ts';
import { layout, type Row } from '../src/pages/place/map/exchanges.ts';

const base = (copies: Exchanges['copies']): Exchanges => ({
  at: 0, live: true, unit: 'bytes',
  total: { in: 100 },
  families: [{ name: 'f', topics: 1, rate: 100 }],
  groups: [{ name: 'g', groups: 1, rate: 50 }],
  racks: ['a', 'b', 'c'].map((name) => ({ name, rate: 30, brokers: [{ id: name.charCodeAt(0), rate: 30 }] })),
  to_rack: ['a', 'b', 'c'].map((rack) => ({ family: 'f', rack, rate: 30 })),
  from_rack: [{ group: 'g', rack: 'a', rate: 50 }],
  copies,
});
const rows = (d: Exchanges) => new Map<string, Row[]>(d.racks.map((r) => [r.name, r.brokers.map((b) => ({ id: String(b.id), label: String(b.id), rate: b.rate }))]));
const draw = (d: Exchanges) => layout(d, rows(d), 1280, 700);

test('a rack and a ribbon take the copies of the links that reach them, and those that are late', () => {
  const d = base([
    { from: 'a', to: 'b', rate: 10, copies: 40, out_of_sync: 0 },
    { from: 'a', to: 'c', rate: 10, copies: 30, out_of_sync: 5 },
    { from: 'b', to: 'c', rate: 10, copies: 20, out_of_sync: 3 },
  ]);
  const out = draw(d);
  const box = (r: string) => out.copies.find((c) => c.rack === r)!;
  assert.deepEqual([box('b').copies, box('b').late], [40, 0]);
  assert.deepEqual([box('c').copies, box('c').late], [50, 8]);
  const copy = out.ribbons.filter((r) => r.kind === 'copy');
  assert.deepEqual(copy.map((r) => [r.to, r.late]).sort(), [['b', 0], ['c', 3], ['c', 5]].sort());
});

test('with everything in sync, or an older server, nothing is late', () => {
  for (const copies of [[{ from: 'a', to: 'b', rate: 10, copies: 40, out_of_sync: 0 }], [{ from: 'a', to: 'b', rate: 10 }]]) {
    const out = draw(base(copies));
    assert.ok(out.copies.every((c) => c.late === 0));
    assert.ok(out.ribbons.every((r) => r.late === 0));
  }
});

test('a late link without a rate is counted, drawn without a rate, and the rate of its rack is a floor', () => {
  const out = draw(base([
    { from: 'a', to: 'b', rate: 10, copies: 40, out_of_sync: 0 },
    { from: 'c', to: 'b', copies: 12, out_of_sync: 8 },
    { from: 'a', to: 'c', copies: 5, out_of_sync: 0 },
  ]));
  const box = (r: string) => out.copies.find((c) => c.rack === r)!;
  assert.deepEqual([box('b').copies, box('b').late, box('b').rate, box('b').partial], [52, 8, 10, true]);
  // Nothing of c is measured: not a 0.
  assert.deepEqual([box('c').copies, box('c').rate, box('c').partial], [5, undefined, false]);
  const dashed = out.ribbons.filter((r) => r.kind === 'copy' && r.rate === undefined);
  assert.deepEqual(dashed.map((r) => [r.from, r.to, r.copies, r.late]), [['c', 'b', 12, 8]]);
  assert.ok(dashed[0].points.every((p) => p.w <= 0.8));
});

test('a link measured at 0 is measured: its rack says 0, and a late one keeps its dashed ribbon', () => {
  const out = draw(base([{ from: 'a', to: 'b', rate: 0, copies: 10, out_of_sync: 2 }]));
  assert.equal(out.copies.find((c) => c.rack === 'b')!.rate, 0);
  assert.deepEqual(out.ribbons.filter((r) => r.kind === 'copy').map((r) => [r.to, r.late]), [['b', 2]]);
});
