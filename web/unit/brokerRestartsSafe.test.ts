// The drawing of « why it can stop »: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { RestartReady } from '../src/lib/api/operations';
import { safe, type Placed, type Rect } from '../src/pages/broker/restarts/safe.ts';

const box = { width: 1420, top: 60, bottom: 460 };
const placed = (n: number, racks: number, perMachine = 1): Placed[] => Array.from({ length: n }, (_, i) => ({ id: i + 1, rack: `r${i % racks}`, machine: `m${i % racks}-${Math.floor(i / racks / perMachine)}` }));
const ready = (more: Partial<RestartReady> = {}): RestartReady => ({ unit: '1', kind: 'broker', brokers: [1], at: 9, ready: { verdict: 'yes', reasons: [], quorum: 'kept', counts: {} }, ...more });
const inside = (r: Rect, o: Rect) => r.x >= o.x - 0.01 && r.y >= o.y - 0.01 && r.x + r.w <= o.x + o.w + 0.01 && r.y + r.h <= o.y + o.h + 0.01;

test('the far racks on both sides, the rack mates under the broker', () => {
  const others = [{ broker: 2, copies: 9, late: 0, takes: 4 }, { broker: 3, copies: 3, late: 1 }];
  const got = safe(ready({ others, stopped: [{ broker: 5 }] }), placed(9, 3), box);
  assert.deepEqual(got.zones.map((z) => [z.rack, z.side]), [['r1', 0], ['r2', 1]]);
  assert.deepEqual(got.home.mates.map((m) => m.id), [4, 7]);
  const rows = got.zones.flatMap((z) => z.rows);
  const of = (id: number) => rows.find((r) => r.ids[0] === id)!;
  assert.deepEqual([of(2).state, of(3).state, of(5).state, of(6).state], ['ok', 'late', 'stopped', 'none']);
  assert.ok(of(2).ribbon!.w > of(3).ribbon!.w);
  assert.equal(of(2).takes, 4);
  assert.equal(of(3).takes, undefined);
  assert.equal(of(6).ribbon, undefined);
  for (const z of got.zones) for (const r of z.rows) assert.ok(inside(r, z));
});

test('copies not told are unknown, never up to date', () => {
  const rows = safe(ready(), placed(6, 3), box).zones.flatMap((z) => z.rows);
  assert.deepEqual([...new Set(rows.map((r) => r.state))], ['unknown']);
  assert.equal(rows[0].copies, undefined);
});

test('a crowd is drawn by machine and stays inside its zones', () => {
  const got = safe(ready({ others: [] }), placed(96, 5, 4), box);
  assert.ok(got.crowd);
  assert.equal(got.zones.length, 4);
  assert.ok(got.zones[0].rows[0].ids.length > 1);
  for (const z of got.zones) {
    assert.ok(inside(z, { x: 0, y: box.top, w: box.width, h: box.bottom - box.top }));
    for (const r of z.rows) assert.ok(inside(r, z) && r.h > 0);
  }
  for (const m of got.home.mates) assert.ok(inside(m, got.home));
});
