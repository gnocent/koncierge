// The geometry of a cluster on the fleet: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { FleetLevelSlot, FleetTopology } from '../src/lib/api/home';
import { diskTone, ribbon, runs, shape } from '../src/pages/fleet/shape.ts';

const topology = (...racks: number[]): FleetTopology => ({ racks: racks.map((n, i) => ({ name: `r${i}`, hosts: [{ name: 'h', brokers: Array.from({ length: n }, (_, j) => ({ id: j, online: true })) }] })) });

test('every broker is in its rack, and no two on each other', () => {
  for (const [racks, box] of [[[3, 3, 3], { x: 10, y: 20, w: 240, h: 90 }], [[4], { x: 0, y: 0, w: 120, h: 40 }], [[12, 12, 12], { x: 0, y: 0, w: 150, h: 60 }]] as const) {
    const out = shape(topology(...racks), box, 18);
    assert.equal(out.length, racks.length);
    out.forEach((r, i) => {
      assert.equal(r.brokers.length, racks[i]);
      assert.ok(r.x >= box.x && r.x + r.w <= box.x + box.w + 0.01);
      for (const b of r.brokers) assert.ok(b.x >= r.x - 0.01 && b.x + b.w <= r.x + r.w + 0.01 && b.y >= r.y - 0.01 && b.y + b.h <= r.y + r.h + 0.01);
      for (const a of r.brokers) for (const b of r.brokers) if (a !== b) assert.ok(a.x + a.w <= b.x + 0.01 || b.x + b.w <= a.x + 0.01 || a.y + a.h <= b.y + 0.01 || b.y + b.h <= a.y + 0.01);
    });
  }
});

test('the disks: amber from 85 %, red from 95 %, not measured is its own', () => {
  assert.deepEqual([84, 85, 95, undefined].map(diskTone), ['ok', 'warn', 'bad', 'unknown']);
});

test('a ribbon grows as the root of the rate', () => {
  assert.deepEqual([ribbon(100, 100, 30), ribbon(25, 100, 30), ribbon(0.001, 100, 30), ribbon(0, 100, 30), ribbon(undefined, 100, 30)], [30, 15, 2, 0, null]);
});

test('the slots of one tone are one run', () => {
  const slots: FleetLevelSlot[] = [{ level: '' }, { level: 'low' }, { level: 'medium' }, { level: 'high' }, { level: 'unreachable' }, { level: '', no_history: true }];
  assert.deepEqual(runs(slots, 0, 60), [{ x: 0, w: 20, tone: 'ok' }, { x: 20, w: 10, tone: 'warn' }, { x: 30, w: 20, tone: 'bad' }, { x: 50, w: 10, tone: 'none' }]);
  assert.deepEqual(runs([], 0, 60), []);
});

test('the band of health says in its bubble that the consumer groups are not in it', async () => {
  const { fr, en } = await import('../src/lib/i18n/fleetBoard.ts');
  for (const k of ['park.band.24h', 'park.band.7d'] as const) {
    assert.match(fr[k], /sans les consumer groups, le pire de chaque (demi-heure|créneau)$/);
    assert.match(en[k], /without the consumer groups, the worst of each (half hour|slot)$/);
  }
});
