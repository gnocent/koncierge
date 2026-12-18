// One definition of « cannot be reached » for the home (unreachable, never joined, failed): band, panel and pill agree. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fleetCounters, fleetPhrase, isLostState, lostCount, type Tr } from '../src/lib/fleetSummary.ts';
import { fleetIndicators } from '../src/lib/fleetIndicators.ts';
import { nowCounts } from '../src/lib/fleetHorizon.ts';
import { fr } from '../src/lib/i18n/home.ts';
import type { Fleet, FleetItem } from '../src/lib/api/home.ts';

const cat = fr as Record<string, string>;
const fill = (s: string, v: Record<string, string | number> = {}) => s.replace(/\{(\w+)\}/g, (_, k) => String(v[k]));
const tr: Tr = { t: (k, v) => fill(cat[k], v), tn: (k, n, v) => fill(cat[`${k}.${n <= 1 ? 'one' : 'other'}`], { ...v, n }) };
const item = (id: string, state: FleetItem['state']) => ({ id, name: id, priority: 1, state, counts: { severe: 0, warn: 0, info: 0, upcoming: 0 } }) as unknown as FleetItem;
const totals = (t: Record<string, number>) => ({ clusters: 2, severe: 0, warn: 0, info: 0, upcoming: 0, unreachable: 0, never: 0, reading: 0, failed: 0, ...t });
const fleet = (items: FleetItem[], t: Record<string, number>) => ({ items, fleet: totals(t), environments: [], actions: { items: [], total: 0 } }) as unknown as Fleet;

test('unreachable, never joined and failed are lost; ok and reading are not', () => {
  assert.deepEqual((['ok', 'unreachable', 'never', 'reading', 'failed'] as const).map(isLostState), [false, true, true, false, true]);
  assert.equal(lostCount(totals({ unreachable: 1, never: 2, failed: 3 })), 6);
  assert.equal(lostCount({ unreachable: 1 }), 1);
});

test('a never-joined cluster alone: the phrase does not say everything is under control, the counter and the indicator say 1', () => {
  const f = fleet([item('a', 'ok'), item('n', 'never')], { never: 1 });
  const p = fleetPhrase(f, tr);
  assert.equal(p.calm, undefined);
  assert.equal(p.now, '1 demande une action maintenant');
  assert.equal(fleetCounters(f).find((c) => c.key === 'unreachable')?.n, 1);
  assert.equal(fleetIndicators(f.fleet, [], f.items).find((i) => i.id === 'unreachable')?.value, 1);
  assert.equal(fleetIndicators(f.fleet, [], f.items).find((i) => i.id === 'unreachable')?.first, 'n');
});

test('the « now » horizon splits the high points from the clusters that cannot be reached', () => {
  const l = (kind: string) => ({ action: { kind, level: 'severe' } }) as never;
  assert.deepEqual(nowCounts([l('disk_full'), l('broker_lost'), l('cluster_unreachable')]), { severe: 2, lost: 1 });
  assert.deepEqual(nowCounts([l('cluster_never'), l('cluster_failed')]), { severe: 0, lost: 2 });
});

test('V6: a reading cluster is neither lost nor read, and is mute', async () => {
  const { clusterLevel } = await import('../src/lib/level.ts');
  const c = { state: 'reading', level: { state: 'mute', cause: 'reading' } } as unknown as FleetItem;
  assert.equal(isLostState(c.state), false);
  assert.notEqual(c.state, 'ok');
  assert.equal(clusterLevel(c).niveau, 'mute');
  assert.equal(clusterLevel({ state: 'ok' } as unknown as FleetItem).niveau, 'mute');
});

test('V6: info problems alone leave the fleet calm and are counted apart; an unreachable cluster asks for action', () => {
  const calm = fleet([item('a', 'ok')], { info: 3, clusters: 1 });
  const p = fleetPhrase(calm, tr);
  assert.equal(p.calm, 'tout est sous contrôle');
  assert.equal(p.watch, undefined);
  assert.equal(p.info, '3 pour info');
  const down = fleet([item('a', 'ok'), item('u', 'unreachable')], { unreachable: 1 });
  assert.equal(fleetPhrase(down, tr).now, '1 demande une action maintenant');
});
