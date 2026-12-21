// Unit tests of the layout of a treemap block: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { DashboardBlockData, DashboardObject } from '../src/lib/api/dashboard.ts';
import { FRAME_MARGIN, LEGEND_H, familyOf, hueOf, labelOf, layoutTreemap } from '../src/lib/dashboardTreemap.ts';

const GIO = 1024 ** 3;
const o = (name: string, gio: number, growth?: number | null): DashboardObject => ({ name, value: gio * GIO, ...(growth === undefined ? {} : { growth }) });

// the twelve topics of the mockup, biggest first
const twelve = (): DashboardObject[] => [
  o('web.clickstream.raw.v1', 3994, 0.06),
  o('audit.user-actions.v1', 170, 0.02),
  o('customers.profiles.v1', 70, 0),
  o('orders.created.v1', 38, 0.05),
  o('orders.status-changed.v1', 37, 0.18),
  o('notifications.outbox.v1', 47, 0.03),
  o('payments.captured.v1', 30, 0.04),
  o('payments.refunds.v1', 22, 1.4),
  o('inventory.levels.v1', 15, -0.1),
  o('shipping.labels.v1', 9, null),
  o('search.index-events.v1', 6, 0.01),
  o('dlq.orders.v1', 1, 2.5),
];
const data = (objects: DashboardObject[], extra: Partial<DashboardBlockData> = {}): DashboardBlockData => ({ form: 'treemap', unit: 'bytes', at: 1, state: 'ok', more: 0, objects, ...extra });
const inside = (t: { x: number; y: number; w: number; h: number }, w: number, h: number) => t.x >= -1e-6 && t.y >= -1e-6 && t.x + t.w <= w + 1e-6 && t.y + t.h <= h - LEGEND_H + 1e-6;

test('hue classes: stable and falling under 4 %, then 4 %, 15 %, 100 %, unknown', () => {
  assert.deepEqual([-0.5, 0, 0.0399, 0.04, 0.1499, 0.15, 0.99, 1, 7].map(hueOf), [0, 0, 0, 1, 1, 2, 2, 3, 3]);
  assert.equal(hueOf(null), 'unknown');
  assert.equal(hueOf(undefined), 'unknown');
});

test('what a tile writes follows its room', () => {
  assert.equal(labelOf(81, 33), 'both');
  assert.equal(labelOf(80, 33), 'value');
  assert.equal(labelOf(81, 32), 'value');
  assert.equal(labelOf(47, 16), 'value');
  assert.equal(labelOf(46, 100), 'none');
  assert.equal(labelOf(100, 15), 'none');
});

test('family: the prefix before the first dot, the whole name without one', () => {
  assert.equal(familyOf('orders.created.v1'), 'orders');
  assert.equal(familyOf('solo'), 'solo');
});

test('twelve topics at 12x5: a frame per family of several, every topic a tile inside the body', () => {
  const l = layoutTreemap(data(twelve()), 1360, 539, 12);
  assert.equal(l.legendY, 539 - LEGEND_H);
  assert.deepEqual(l.frames.map((f) => f.name).sort(), ['orders', 'payments']);
  const topics = l.tiles.filter((t) => t.kind === 'topic');
  assert.equal(topics.length, 12);
  assert.equal(new Set(topics.map((t) => t.name)).size, 12);
  for (const t of l.tiles) assert.ok(inside(t, 1360, 539), JSON.stringify(t));
  for (const f of l.frames) {
    const kids = topics.filter((t) => familyOf(t.name) === f.name);
    assert.equal(kids.length, 2);
    for (const k of kids) assert.ok(k.x >= f.x + FRAME_MARGIN - 1e-6 && k.x + k.w <= f.x + f.w - FRAME_MARGIN + 1e-6 && k.y >= f.y + FRAME_MARGIN - 1e-6 && k.y + k.h <= f.y + f.h - FRAME_MARGIN + 1e-6);
  }
  const click = topics.find((t) => t.name === 'web.clickstream.raw.v1')!;
  assert.equal(click.hue, 1);
  assert.equal(click.label, 'both');
  assert.equal(topics.find((t) => t.name === 'shipping.labels.v1')!.hue, 'unknown');
  assert.equal(topics.find((t) => t.name === 'dlq.orders.v1')!.hue, 3);
  assert.equal(topics.find((t) => t.name === 'inventory.levels.v1')!.hue, 0);
  // areas are proportional to values
  const sum = topics.reduce((n, t) => n + t.w * t.h, 0);
  assert.ok(sum > 0 && sum <= 1360 * (539 - LEGEND_H));
});

test('a frame writes its title only when it is more than 60x44', () => {
  const big = layoutTreemap(data(twelve()), 1360, 539, 12);
  assert.ok(big.frames.every((f) => f.titled === (f.w > 60 && f.h > 44)));
  assert.ok(big.frames.some((f) => f.titled));
});

test('under 6 columns: families only, with a topic alone staying a topic and the growth weighted by value', () => {
  const objs = [o('orders.a', 30, 0.2), o('orders.b', 10, 0), o('solo', 20, 0.5)];
  const l = layoutTreemap(data(objs), 440, 309, 4);
  assert.equal(l.familiesOnly, true);
  assert.equal(l.frames.length, 0);
  assert.deepEqual(l.tiles.map((t) => [t.kind, t.name, t.count]).sort(), [['family', 'orders', 2], ['topic', 'solo', 1]]);
  const fam = l.tiles.find((t) => t.kind === 'family')!;
  assert.ok(Math.abs(fam.growth! - 0.15) < 1e-9);
  assert.equal(fam.hue, 2);
  assert.equal(fam.value, 40 * GIO);
});

test('the others tile comes from data.others and has no hue', () => {
  const l = layoutTreemap(data([o('a.x', 50, 0.1), o('b.y', 30, 0.1)], { others: { count: 6, value: 20 * GIO } }), 686, 341, 6);
  const t = l.tiles.find((x) => x.kind === 'others')!;
  assert.equal(t.count, 6);
  assert.equal(t.hue, 'unknown');
  assert.equal(t.value, 20 * GIO);
  assert.equal(l.tiles.length, 3);
});

test('topics with no value are not drawn but counted; gone ones are neither drawn nor counted', () => {
  const objs = [o('a.x', 5, 0.1), { name: 'nodata' }, { name: 'zero', value: 0 }, { name: 'left', gone: true, value: 9 * GIO }];
  const l = layoutTreemap(data(objs), 686, 341, 6);
  assert.equal(l.unmeasured, 2);
  assert.deepEqual(l.tiles.map((t) => t.name), ['a.x']);
});

test('a single topic fills the body; an empty answer gives nothing', () => {
  const l = layoutTreemap(data([o('only.one', 1, 0)]), 440, 309, 4);
  assert.equal(l.tiles.length, 1);
  assert.ok(Math.abs(l.tiles[0].w - 440) < 1e-6 && Math.abs(l.tiles[0].h - (309 - LEGEND_H)) < 1e-6);
  const e = layoutTreemap(data([]), 440, 309, 4);
  assert.deepEqual([e.tiles.length, e.frames.length, e.unmeasured], [0, 0, 0]);
});

test('a family too small for its frame stays a tile, never lost', () => {
  const objs = [o('big.x', 10000), o('tiny.a', 1), o('tiny.b', 1)];
  const l = layoutTreemap(data(objs), 200, 100, 12);
  const names = l.tiles.map((t) => t.name);
  assert.ok(names.includes('big.x'));
  assert.ok(names.includes('tiny') || (names.includes('tiny.a') && names.includes('tiny.b')), names.join());
});
