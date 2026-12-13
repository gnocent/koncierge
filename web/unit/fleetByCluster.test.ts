// Unit tests of the grouping by cluster of the points of attention: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { groupByCluster, levelTotals, type ActionLevel } from '../src/lib/fleetByCluster.ts';
import type { FleetAction, FleetItem } from '../src/lib/api/home.ts';

const act = (cluster: string, kind: string, level: FleetAction['level'], id = `${cluster}-${kind}`) => ({ id, cluster, kind, level, priority: 1 }) as unknown as FleetAction;
const item = (id: string) => ({ id, name: id }) as FleetItem;

test('one group per cluster with points, in the order of the clusters given', () => {
  const g = groupByCluster([act('b', 'growing_lag', 'warn'), act('a', 'disk_full', 'severe')], [item('a'), item('quiet'), item('b')]);
  assert.deepEqual(g.map((x) => x.item.id), ['a', 'b']);
});

test('inside a group: unreachable first, then by level, the order given kept on a tie', () => {
  const g = groupByCluster([act('a', 'no_reader', 'info'), act('a', 'growing_lag', 'warn', 'w1'), act('a', 'cert_expiring', 'upcoming'), act('a', 'disk_full', 'severe'), act('a', 'members_unbalanced', 'warn', 'w2')], [item('a')]);
  assert.deepEqual(g[0].lines.map((l) => l.kind), ['disk_full', 'cert_expiring', 'growing_lag', 'members_unbalanced', 'no_reader']);
  const u = groupByCluster([act('a', 'disk_full', 'severe'), act('a', 'cluster_unreachable', 'info')], [item('a')]);
  assert.equal(u[0].lines[0].kind, 'cluster_unreachable');
});

test('unfolded by default for a high point or an unreachable cluster, folded otherwise', () => {
  const g = groupByCluster([act('a', 'disk_full', 'severe'), act('b', 'growing_lag', 'warn'), act('c', 'cert_expiring', 'upcoming'), act('d', 'cluster_never', 'info')], [item('a'), item('b'), item('c'), item('d')]);
  assert.deepEqual(g.map((x) => x.openByDefault), [true, false, false, true]);
  assert.equal(g[3].unseen, true);
});

test('the filter keeps the levels asked, drops the groups left empty, keeps the counts and the default of the whole', () => {
  const acts = [act('a', 'disk_full', 'severe'), act('a', 'growing_lag', 'warn'), act('b', 'no_reader', 'info'), act('z', 'cluster_unreachable', 'info')];
  const g = groupByCluster(acts, [item('a'), item('b'), item('z')], new Set<ActionLevel>(['warn']));
  assert.deepEqual(g.map((x) => x.item.id), ['a', 'z']);
  assert.deepEqual(g[0].lines.map((l) => l.kind), ['growing_lag']);
  assert.equal(g[0].counts.severe, 1);
  assert.equal(g[0].openByDefault, true);
  assert.deepEqual(groupByCluster(acts, [item('a')], new Set()).map((x) => x.item.id), []);
});

test('totals by level', () => {
  assert.deepEqual(levelTotals([act('a', 'x', 'severe'), act('b', 'y', 'severe'), act('b', 'z', 'info')]), { severe: 2, upcoming: 0, warn: 0, info: 1 });
});
