// The fullest disk of a cluster and its health band: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { FleetLevelSlot, FleetTopology } from '../src/lib/api/home';
import { fullest, runs } from '../src/pages/fleet/shape.ts';

test('the gauge of a cluster is its fullest disk, none when no disk is known', () => {
  const of = (...disks: (number | undefined)[]): FleetTopology => ({ racks: [{ name: 'r', hosts: [{ name: 'h', brokers: disks.map((disk, id) => ({ id, online: true, disk })) }] }] });
  assert.equal(fullest(of(40, 96, undefined)), 96);
  assert.equal(fullest(of(undefined)), null);
  // A broker that is offline leaves its last disk out; none online, none said.
  const gone = (...rows: { disk: number; online: boolean }[]): FleetTopology => ({ racks: [{ name: 'r', hosts: [{ name: 'h', brokers: rows.map((r, id) => ({ id, ...r })) }] }] });
  assert.equal(fullest(gone({ disk: 99, online: false }, { disk: 40, online: true })), 40);
  assert.equal(fullest(gone({ disk: 99, online: false })), null);
  assert.equal(fullest(undefined), null);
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
