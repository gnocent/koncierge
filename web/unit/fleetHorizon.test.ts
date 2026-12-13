// Unit tests of the horizons of the points of attention: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { groupByHorizon, horizonOf } from '../src/lib/fleetHorizon.ts';
import type { FleetAction, FleetItem } from '../src/lib/api/home.ts';

const act = (cluster: string, kind: string, level: FleetAction['level'], priority = 1, id = `${cluster}-${kind}`) => ({ id, cluster, kind, level, priority }) as unknown as FleetAction;

test('high and unreachable go now, to come goes soon, medium and low go to watch', () => {
  assert.equal(horizonOf(act('a', 'disk_full', 'severe')), 'now');
  assert.equal(horizonOf(act('a', 'cluster_unreachable', 'info')), 'now');
  assert.equal(horizonOf(act('a', 'cert_expiring', 'upcoming')), 'soon');
  assert.equal(horizonOf(act('a', 'growing_lag', 'warn')), 'watch');
  assert.equal(horizonOf(act('a', 'no_reader', 'info')), 'watch');
});

test('inside a horizon: level, then priority of the cluster, the order given kept on a tie', () => {
  const g = groupByHorizon([act('c', 'no_reader', 'info', 1), act('b', 'growing_lag', 'warn', 3), act('a', 'stopped_with_lag', 'warn', 2), act('d', 'members_unbalanced', 'warn', 2, 'later')]);
  assert.deepEqual(g.watch.map((l) => l.action.cluster), ['a', 'd', 'b', 'c']);
  assert.deepEqual(g.now, []);
});

test('an unreachable cluster carries its error and comes first of now', () => {
  const g = groupByHorizon([act('a', 'disk_full', 'severe', 1), act('z', 'cluster_unreachable', 'severe', 5)], [{ id: 'z', error: 'dial tcp: refused' } as FleetItem]);
  assert.equal(g.now[0].action.cluster, 'z');
  assert.equal(g.now[0].error, 'dial tcp: refused');
  assert.equal(g.now[1].error, undefined);
});
