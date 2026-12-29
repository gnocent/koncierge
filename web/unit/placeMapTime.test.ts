// Unit tests of the map over time: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Facts } from '../src/pages/place/board/facts.ts';
import { airLines, columnAt, moments, timeLayout } from '../src/pages/place/map/time.ts';

const broker = (id: number, over: object = {}) => ({ id, rack: '', machine: 'm', lost: false, disk: '', cells: {}, map: { out_of_isr: 0 }, ...over });
function facts(n: number, racks = 3, over: Record<number, object> = {}) {
  const brokers = Array.from({ length: n }, (_, i) => broker(i + 1, over[i + 1]));
  return { brokers, racks: Array.from({ length: racks }, (_, r) => ({ name: `r${r}`, machines: [{ name: `m${r}`, brokers: brokers.filter((_, i) => i % racks === r) }] })) } as unknown as Facts;
}
const grid = (ids: number[], suffixes: string[], cells: (number | null)[]) => ({ from: 0, step: 10, cols: cells.length, rows: ids.flatMap((i) => suffixes.map((s) => ({ key: s ? `${i}|${s}` : String(i), cells }))) });
const grids = (ids: number[], cells: (number | null)[] = [1, 2, null, 4]) => ({ rates: grid(ids, ['bytes_in', 'bytes_out'], cells), diskRatio: grid(ids, [''], cells.map((v) => v && v / 10)) }) as never;
const layout = (f: Facts, g: never, axis: 'flow' | 'disk' = 'flow', width = 1400, q = '') => timeLayout({ facts: f, grids: g, axis, unit: 'bytes', width, height: 700, q });
const ids = (n: number) => Array.from({ length: n }, (_, i) => i + 1);

test('one column up to 14 brokers, a hole cuts the curve, what is not measured draws nothing', () => {
  const d = layout(facts(12), grids(ids(11)));
  assert.equal(d.columns.length, 1);
  const rows = d.columns[0].racks.flatMap((r) => r.rows);
  assert.equal(rows.length, 12);
  assert.equal(rows[0].shapes.length, 4);
  assert.deepEqual([rows.find((r) => r.b.id === 12)!.shapes.length, rows.find((r) => r.b.id === 12)!.unmeasured], [0, true]);
  for (const [a, b] of rows.slice(1).map((r, i) => [rows[i], r])) assert.ok(a.cy + a.h / 2 <= b.cy - b.h / 2 + 0.01, 'lines overlap');
  assert.ok(d.columns[0].racks.at(-1)!.y + d.columns[0].racks.at(-1)!.h <= d.low + 1);
});

test('a broker that does more has a taller line; the disk is drawn under its ceiling', () => {
  const g = { rates: { from: 0, step: 10, cols: 1, rows: [{ key: '1|bytes_in', cells: [100] }, { key: '2|bytes_in', cells: [10] }] } } as never;
  const rows = layout(facts(2, 1), g).columns[0].racks[0].rows;
  assert.ok(rows[0].h > 3 * rows[1].h);
  const disk = layout(facts(2, 1), grids(ids(2)), 'disk').columns[0].racks[0].rows[0];
  assert.ok(disk.full !== undefined && disk.full < disk.cy);
});

test('an absent broker is hatched from its departure', () => {
  const d = layout(facts(3, 3, { 2: { lost: true, lot: { lost_since: 20_000 } } }), grids([1, 3]));
  const [c] = d.columns;
  const row = c.racks[1].rows[0];
  assert.equal(row.gone, c.x0 + (c.x1 - c.x0) / 2);
});

test('a crowd: three columns, lines too low for a curve turn into stripes, the filter keeps one broker', () => {
  const d = layout(facts(96), grids(ids(96)));
  assert.equal(d.columns.length, 3);
  assert.equal(d.wavy, false);
  const row = d.columns[0].racks[0].rows[0];
  assert.deepEqual([row.shapes.length, row.stripes.length], [0, 6]);
  assert.equal(layout(facts(96), grids(ids(96)), 'flow', 1400, '47').shown, 1);
  assert.equal(layout(facts(96), grids(ids(96)), 'flow', 390).columns.length, 1);
});

test('moments of work: clipped to the window, an open one runs to now, an older one is left out', () => {
  const m = moments([{ from: -5, to: 50, title: 'a' }, { from: 80, open: true, title: 'b' }, { from: 1, to: 2, title: 'c' }], 10, 110, 0, 200);
  assert.deepEqual(m.map((x) => [x.title, x.x, x.w]), [['a', 0, 80], ['b', 140, 60]]);
});

test('what was not collected yet at the start of the window is told', () => {
  const [c] = layout(facts(1, 1), grids([1], [null, null, 3, 4])).columns;
  assert.equal(c.racks[0].rows[0].blind, c.x0 + (c.x1 - c.x0) / 2);
});

test('the column under the pointer: its start and each curve, a hole as null, nothing outside the lines', () => {
  const of: Parameters<typeof columnAt>[0] = [['up', [1, null, 3, 4]], ['down', [5, 6, 7, 8]]];
  assert.deepEqual(columnAt(of, 100, 10, 0.3), { t: 110, values: [['up', null], ['down', 6]] });
  assert.deepEqual(columnAt(of, 100, 10, 0.99), { t: 130, values: [['up', 4], ['down', 8]] });
  assert.equal(columnAt(of, 100, 10, -0.01), null);
  assert.equal(columnAt(of, 100, 10, 1), null);
});

test('few brokers: the lines move apart, a curve stops at 110, and the whole stands a third down', () => {
  const d = layout(facts(3, 1), grids(ids(3)));
  const [r] = d.columns[0].racks;
  assert.ok(r.rows.every((x) => x.h <= 110 + 20));
  assert.equal(r.rows[1].cy - r.rows[0].cy, (r.rows[0].h + r.rows[1].h) / 2);
  const above = r.y - 14, under = 700 - 54 - (r.y + r.h);
  assert.ok(above > 0 && Math.abs(under - 2 * above) < 1, `${above} ${under}`);
  assert.equal(d.low, r.y + r.h);
});

test('uneven brokers: the lines of the rates take together the height of those of the disk, on one scale', () => {
  const load = (id: number) => (id === 3 ? 100 : id === 7 ? 0 : 10);
  const g = { rates: { from: 0, step: 10, cols: 1, rows: ids(12).flatMap((i) => ['bytes_in', 'bytes_out'].map((k) => ({ key: `${i}|${k}`, cells: [load(i)] }))) }, diskRatio: grid(ids(12), [''], [0.2]) } as never;
  const [flow, disk] = (['flow', 'disk'] as const).map((axis) => layout(facts(12), g, axis));
  const tall = (d: ReturnType<typeof layout>) => d.columns[0].racks.flatMap((r) => r.rows).reduce((n, r) => n + r.h, 0);
  assert.ok(Math.abs(tall(flow) - tall(disk)) < 1, `${tall(flow)} ${tall(disk)}`);
  assert.ok(Math.abs(flow.low - disk.low) < 1);
  const rows = flow.columns[0].racks.flatMap((r) => r.rows), h = (id: number) => rows.find((r) => r.b.id === id)!.h;
  assert.ok(h(3) > 4 * h(1) && h(7) >= 20);
});

test('a quiet broker shown alone, or brokers that all do nothing: the lines of the rates are as tall as those of the disk', () => {
  const load = (id: number, quiet = 1) => (id === 3 ? 100 : quiet);
  const g = (quiet: number, busy = true) => ({ rates: { from: 0, step: 10, cols: 1, rows: ids(12).flatMap((i) => ['bytes_in', 'bytes_out'].map((k) => ({ key: `${i}|${k}`, cells: [busy ? load(i, quiet) : 0] }))) }, diskRatio: grid(ids(12), [''], [0.2]) }) as never;
  const tall = (d: ReturnType<typeof layout>) => d.columns[0].racks.flatMap((r) => r.rows).map((r) => Math.round(r.h));
  assert.deepEqual(tall(layout(facts(12), g(1), 'flow', 1400, '10')), tall(layout(facts(12), g(1), 'disk', 1400, '10')));
  assert.deepEqual(tall(layout(facts(12), g(0, false))), tall(layout(facts(12), g(0, false), 'disk')));
});

test('a full column keeps its whole room', () => {
  assert.deepEqual(airLines(39, 12, 3), { gap: 0, line: 39, between: 10 });
  assert.deepEqual(airLines(200, 6, 2), { gap: 20, line: 110, between: 22 });
});

test('on the axis Write each broker is amber from its own date, the common one only when it has none', () => {
  const cells = [1, 1, 1, 1, 1, 1];
  const rows = [1, 2, 3].flatMap((i) => ['produce_queue_ms', 'produce_remote_ms', 'bytes_in'].map((k) => ({ key: `${i}|${k}`, cells })));
  const g = { metrics: { from: 0, step: 10, cols: 6, rows }, rates: { from: 0, step: 10, cols: 6, rows } } as never;
  const writes = { since: 20_000, brokers: [{ id: 1, state: 'slow', step: 'copies', since: 20_000 }, { id: 2, state: 'slow', step: 'copies', since: 40_000 }, { id: 3, state: 'slow', step: 'copies' }] } as never;
  const out = timeLayout({ facts: facts(3, 1), grids: g, axis: 'write', unit: 'bytes', width: 1400, height: 700, q: '', writes });
  const start = (id: number) => Number(out.columns[0].racks[0].rows.find((r) => r.b.id === id)!.write!.stack.find((s) => s.amber)!.area.slice(1).split(' ')[0]);
  assert.ok(start(1) < start(2), 'broker 2 is slow later');
  assert.equal(start(3), start(1), 'no own date: the common one');
});
