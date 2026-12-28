// The address of the settings and the five figures at their head: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addressOf, clusterFacts, figures, gone, moves, removedFamilies, runsDefault, untouched, waitingClusters } from '../src/pages/settings/facts.ts';

const say = (key: string, p: Record<string, string | number> = {}) => `${key}${Object.values(p).length ? `:${Object.values(p).join('/')}` : ''}`;
const count = (key: string, n: number) => `${key}:${n}`;
const sections = [
  { key: 'clusters', where: 'database', present: true },
  { key: 'teams', where: 'database', present: true, state: 'applied', count: 2 },
  { key: 'masking', where: 'database', present: false },
  { key: 'server', where: 'file', reason: 'bootstrap', present: true },
];

test('the address: unknown values fall back, what is asked is kept', () => {
  assert.deepEqual(addressOf(new URLSearchParams('view=nope')), { view: 'sections', section: null, yaml: false, edit: null, lu: null });
  assert.deepEqual(addressOf(new URLSearchParams('view=versions&section=teams&line=3&edit=a&lu=team:x')), { view: 'versions', section: 'teams', yaml: true, edit: 'a', lu: 'team:x' });
  assert.equal(addressOf(new URLSearchParams('tab=yaml')).yaml, true);
});

test('the figures say what runs', () => {
  const clusters = [{ actions: { enabled: true, security: true, approval: ['offsets'] } }, { actions: { enabled: true } }, {}];
  const f = figures({ clusters, teams: [{}, {}, {}], sections }, say, count);
  assert.deepEqual(f.map((i) => i.valeur), ['settingsFrame.fig.clusters:3', 'settingsFrame.fig.security:1', 'settingsFrame.fig.approval:1', 'settingsFrame.fig.teams:3', 'settingsFrame.fig.default:1/3']);
  assert.equal(f[0].libelle, 'settingsFrame.fig.write:2');
});

test('a section that could not be read is not measured, never zero', () => {
  const f = figures({ sections }, say, count);
  assert.deepEqual(f.map((i) => !!i.indisponible), [true, true, true, false, false]);
  assert.equal(f[3].valeur, 'settingsFrame.fig.teams:2');
});

test('the approvals a version takes away, cluster by cluster', () => {
  const w = [{ kind: 'approval_family_removed', detail: 'a: offsets' }, { kind: 'cluster_guard_removed', detail: 'b' }, { kind: 'approval_family_removed', detail: 'a: security' }];
  assert.deepEqual(removedFamilies(w), [{ cluster: 'a', families: ['offsets', 'security'] }]);
  assert.deepEqual(removedFamilies([]), []);
});

test('what waits for a restart: a change of anything the column shows, a cluster added, a cluster removed but still followed', () => {
  const run = [{ id: 'a', bootstrap: ['h1:9092'] }, { id: 'b' }];
  const written = [{ id: 'a', bootstrap: ['h2:9092'], tls: { enabled: true } }, { id: 'c' }];
  assert.deepEqual(moves(clusterFacts(run[0]), clusterFacts(written[0])).map((m) => m.k), ['tls', 'brokers']);
  assert.deepEqual(gone(run, written).map((c) => c.id), ['b']);
  assert.equal(waitingClusters(run, written), 3);
  assert.equal(waitingClusters(run, []), 2);
  assert.equal(waitingClusters(run, run), 0);
});

test('every field the column of a cluster shows is compared between what is saved and what runs', () => {
  const base = clusterFacts({ id: 'a' });
  const other = (v: unknown) => (typeof v === 'boolean' ? !v : typeof v === 'number' ? v + 1 : Array.isArray(v) ? [...v, 'x'] : `${v}x`);
  // `id` is what a cluster is found by: another one is a cluster removed and one added.
  for (const k of Object.keys(base).filter((k) => k !== 'id') as (keyof typeof base)[]) {
    assert.notEqual(moves(base, { ...base, [k]: other(base[k]) }).length, 0, `${k} is shown and not compared`);
  }
});

test('at its default is what runs, not only what is saved', () => {
  // Removed and waiting for a restart: it still runs, nothing says "at its default".
  assert.equal(untouched({ present: false, state: 'pending' }), false);
  assert.equal(untouched({ present: false, state: 'applied' }), true);
  assert.equal(untouched({ present: false }), true);
  assert.equal(runsDefault({ present: false, state: 'pending' }, { url: 'x' }), false);
  // Added and waiting: what runs is still the default.
  assert.equal(runsDefault({ present: true, state: 'pending' }, null), true);
  assert.equal(runsDefault({ present: true, state: 'pending' }, undefined), undefined);
  const held = [{ key: 'masking', where: 'database', present: false, state: 'pending' }, { key: 'export', where: 'database', present: true, state: 'pending' }, { key: 'assistant', where: 'database', present: false, state: 'applied' }];
  const f = (inForce: Record<string, unknown>) => figures({ sections: held, inForce }, say, count)[4];
  assert.equal(f({ masking: { rules: [] }, export: null }).valeur, 'settingsFrame.fig.default:2/3');
  assert.equal(f({ masking: { rules: [] } }).indisponible, true);
});
