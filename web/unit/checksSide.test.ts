// Unit tests of the column on the right of Contrôles: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { match } from '../src/lib/routes.ts';
import { advice, familyRule, groupedBy, lines, linksOf, shown, whole } from '../src/pages/checks/side.ts';
import type { Context } from '../src/pages/checks/shape.ts';
import type { CheckFinding, ChecksFull } from '../src/lib/api/checks.ts';

const x: Context = { words: { t: (k) => k, tn: (k) => k }, clock: String, duration: String };
const finding: CheckFinding = { check: 'broker_config_differs', severity: 'warn', scope: 'broker', objects: ['2'], total: 1, expected: '8', found: '16', key: 'num.io.threads', values: [{ value: '16', objects: ['2'], total: 1 }] };
const report = (findings: CheckFinding[], config: 'read' | 'unread' = 'read') =>
  ({ at: 1, findings, checks: [], population: { brokers: [{ id: 1, rack: '', config, apart: [] }, { id: 2, rack: '', config: 'read', apart: ['broker_config_differs'] }], families: [], topics: [] } }) as unknown as ChecksFull;
const none = { control: null, lu: null };

test('the address wins when it is known, else the worst is shown', () => {
  assert.deepEqual(shown(report([finding]), none), { kind: 'broker', id: 2 });
  assert.deepEqual(shown(report([finding]), { control: 'auto_create', lu: null }), { kind: 'control', check: 'auto_create' });
  assert.deepEqual(shown(report([finding]), { control: null, lu: { kind: 'topic', name: 'gone' } }), { kind: 'broker', id: 2 });
});

test('the advice: an old reading, then a broker not read, when nothing grave is found; else the worst finding', () => {
  const told: CheckFinding = { ...finding, severity: 'info' };
  assert.equal(advice(report([told], 'unread'), x, true).texte, 'cb.todo.stale');
  assert.equal(advice(report([told], 'unread'), x, false).texte, 'cb.todo.blind');
  assert.equal(advice(report([finding], 'unread'), x, true).texte, 'cb.todo.align');
  assert.equal(advice(report([finding]), x, false).texte, 'cb.todo.align');
  assert.equal(advice(report([]), x, false).texte, 'cb.todo.none');
});

test('the whole list of a check and the lines of the export', () => {
  assert.deepEqual(whole(report([finding], 'unread'), 'broker_config_differs', x), [
    { label: 'cb.broker', value: 'cb.unread', lu: 'broker:1' },
    { label: 'cb.broker', value: 'num.io.threads = 16', lu: 'broker:2' },
  ]);
  assert.equal(lines(report([finding]))[0].objects, '2');
});

test('the ways out lead to screens: the settings of a broker, the drift, the configuration of a topic', () => {
  const r = report([], 'read');
  r.population.families = [{ name: 'orders', state: 'apart' }] as ChecksFull['population']['families'];
  r.population.topics = [{ name: 'a.b', family: 0 }] as ChecksFull['population']['topics'];
  const to = (s: Parameters<typeof linksOf>[1]) => linksOf(r, s, '/c/k').map((l) => [l.key, l.path, l.query?.tab ?? l.query?.lu ?? l.query?.cluster]);
  assert.deepEqual(to({ kind: 'broker', id: 2 }), [['cb.side.itsSettings', '/c/k/b/2', 'config'], ['cb.side.drift', '/c/k/spread', undefined]]);
  assert.deepEqual(to({ kind: 'topic', name: 'a.b' }), [['cb.side.itsConfig', '/c/k/t/a.b', 'config']]);
  r.findings = [{ ...finding, check: 'family_outlier', scope: 'topic', family: 'orders', objects: ['a.b'] }];
  assert.deepEqual(to({ kind: 'topic', name: 'a.b' })[1], ['cb.side.itsFamily', '/c/k/checks', 'family:orders']);
  const blind = report([], 'unread');
  assert.deepEqual(linksOf(blind, { kind: 'broker', id: 1 }, '/c/k').map((l) => l.path), ['/c/k/b/1', '/koncierge/health']);
  for (const s of [{ kind: 'broker', id: 2 }, { kind: 'topic', name: 'a.b' }, { kind: 'family', name: 'orders' }, { kind: 'control', check: 'family_outlier' }] as const)
    for (const l of linksOf(r, s, '/c/k')) assert.notEqual(match(l.path).name, 'notfound', l.path);
});

test('the rule of the families: from five topics, how many are compared, else the largest one', () => {
  const r = report([]);
  const of = (l: [string, number][]) => {
    r.population.families = l.map(([state, topics]) => ({ name: 'f', state, topics })) as ChecksFull['population']['families'];
    return familyRule(r, x).map((v) => v.label);
  };
  assert.deepEqual(of([['same', 9], ['small', 2]]), ['cb.side.from', 'cb.side.compared', 'cb.side.majority']);
  assert.deepEqual(of([['small', 2]]), ['cb.side.from', 'cb.side.biggest', 'cb.side.majority']);
  // Nothing to flag and nothing chosen: the rule alone, without the list.
  assert.deepEqual(shown(report([]), none), { kind: 'control', check: 'family_outlier', quiet: true });
});

test('a family says how its topics were gathered: by a declared rule, or by their name', () => {
  const words = { t: (k: string, v?: Record<string, string>) => `${k} ${v?.name ?? ''}`.trim(), tn: (k: string) => k };
  assert.equal(groupedBy({ name: 'orders.*', declared: true }, words), 'cb.side.byRule orders.*');
  assert.equal(groupedBy({ name: 'orders.new', declared: false }, words), 'cb.side.byName');
});
