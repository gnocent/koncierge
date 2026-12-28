// Unit tests of what Contrôles must never say: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { advice, shown } from '../src/pages/checks/side.ts';
import { apart } from '../src/pages/checks/families.ts';
import { pill, rowSaid, tileOf, underRacks, verdict, type Context } from '../src/pages/checks/shape.ts';
import type { CheckFinding, CheckStatus, ChecksFull, PopulationBroker } from '../src/lib/api/checks.ts';

const say = (k: string, v?: Record<string, unknown>) => `${k} ${Object.values(v ?? {}).join(' ')}`.trim();
const x: Context = { words: { t: say, tn: (k, n, v) => say(k, { n, ...v }) }, clock: String, duration: String };
const IDS = ['broker_config_differs', 'listeners_differ', 'auto_create', 'unclean_election', 'min_isr_one', 'family_outlier'] as const;
const report = (findings: CheckFinding[] = [], checks: Partial<CheckStatus>[] = [], brokers: Partial<PopulationBroker>[] = [], extra: Partial<ChecksFull> = {}) =>
  ({
    at: 1,
    answered_at: 1,
    live: true,
    findings,
    checks: IDS.map((check) => ({ check, state: 'passed', unit: 'brokers', judged: 3, unread: 0, old: 0, of: 3, ...checks.find((c) => c.check === check) })),
    population: { brokers: [1, 2, 3].map((id) => ({ id, rack: 'a', config: 'read', apart: [], ...brokers.find((b) => b.id === id) })), families: [], topics: [], topics_total: 0, copies: { ok: 0, weak: 0, few: 0, moving: 0, unread: 0 } },
    ...extra,
  }) as unknown as ChecksFull;
const gap = (key: string, here: string, there: string, scope: 'broker' | 'family' = 'broker'): CheckFinding => ({
  check: scope === 'broker' ? 'broker_config_differs' : 'family_outlier', severity: 'warn', scope, objects: ['3'], total: 1, expected: '', found: '', key, family: scope === 'family' ? 'f' : undefined,
  majority_value: there, majority_count: 11, of: 12, values: [{ value: here, objects: ['3'], total: 1 }],
});
const todo = (f: CheckFinding) => advice(report([f]), x, false).texte.split(' ')[0];

test('never advise to align on the value that loses or creates', () => {
  assert.equal(todo(gap('auto.create.topics.enable', 'false', 'true')), 'cb.todo.permits.auto');
  assert.equal(todo(gap('unclean.leader.election.enable', 'false', 'true')), 'cb.todo.permits.unclean');
  assert.equal(todo(gap('min.insync.replicas', '2', '1')), 'cb.todo.fewer');
  assert.equal(todo(gap('default.replication.factor', '3', '1')), 'cb.todo.fewer');
  assert.equal(todo(gap('log.retention.hours', '720', '168')), 'cb.todo.erases');
  assert.equal(todo(gap('log.cleanup.policy', 'compact', 'delete')), 'cb.todo.cleanup');
  assert.equal(todo(gap('log.retention.hours', '24', '168')), 'cb.todo.align');
  assert.equal(todo(gap('retention.ms', '2592000000', '604800000', 'family')), 'cb.todo.family.erases');
  assert.equal(todo(gap('retention.ms', '-1', '604800000', 'family')), 'cb.todo.family.erases');
  assert.equal(todo(gap('cleanup.policy', 'compact', 'delete', 'family')), 'cb.todo.family.cleanup');
  assert.equal(todo(gap('min.insync.replicas', '2', '1', 'family')), 'cb.todo.family.fewer');
  assert.equal(todo(gap('retention.ms', '1', '604800000', 'family')), 'cb.todo.family');
});

test('an inherited single copy is fixed in the default of the brokers', () => {
  const f: CheckFinding = { check: 'min_isr_one', severity: 'warn', scope: 'cluster', objects: ['a'], total: 400, expected: '', found: '', key: 'min.insync.replicas' };
  assert.equal(advice(report([f]), x, false).texte, 'cb.todo.minIsrDefault 400');
});

test('a grave finding comes before an old or a missing reading', () => {
  const r = report([gap('num.io.threads', '16', '8')], [], [{ id: 1, config: 'unread' }]);
  assert.equal(advice(r, x, true).texte.split(' ')[0], 'cb.todo.align');
  assert.deepEqual(shown(r, { control: null, lu: null }), { kind: 'broker', id: 3 });
  assert.equal(pill({ ...r, live: false }, x).niveau, 'warn');
});

test('no green while a check found something or could not be completed', () => {
  const auto = report([{ check: 'auto_create', severity: 'info', scope: 'cluster', objects: ['1'], total: 1, expected: '', found: '' }], [{ check: 'auto_create', state: 'found', level: 'info' }]);
  assert.notEqual(verdict(auto, x).niveau, 'ok');
  assert.match(verdict(auto, x).texte, /cb\.v\.told\.auto_create/);
  const open: Partial<CheckStatus>[] = [{ check: 'min_isr_one', state: 'partial', unread: 800 }];
  const family = gap('retention.ms', '1', '2', 'family');
  family.severity = 'info';
  for (const r of [report([family], open), report([], open, [{ id: 1, config: 'unread' }]), report([], [...open, { check: 'auto_create', old: 1 }])]) assert.match(verdict(r, x).texte, /cb\.v\.open 1/);
  assert.equal(pill(report([family], open), x).texte, 'cb.v.open 1');
});

test('brokers and topics apart are counted once, from the population or the server', () => {
  const tied: CheckFinding = { ...gap('a', '1', '2'), tie: true, objects: ['1', '2', '3'] };
  const r = report([tied, gap('b', '1', '2')], [{ check: 'broker_config_differs', state: 'found', level: 'warn' }], [{ id: 3, apart: ['broker_config_differs'] }]);
  assert.equal(rowSaid(r, 'broker_config_differs', x).a, 'cb.brokersApart 1');
  assert.equal(verdict(r, x).texte, 'cb.v.brokersApart 1 3');
  assert.equal(underRacks(r, 'broker_config_differs')[0].length, 1);
  const two = [gap('retention.ms', '1', '2', 'family'), gap('min.insync.replicas', '1', '2', 'family')].map((f) => ({ ...f, severity: 'info' as const }));
  assert.equal(verdict(report(two), x).nom, 'cb.v.harmless 1');
  const many = report(two, [{ check: 'family_outlier', state: 'found', level: 'info', apart: 70, families: { same: 0, apart: 1, no_majority: 0, partial: 0, small: 0 } }]);
  assert.equal(verdict(many, x).nom, 'cb.v.harmless 70');
  assert.equal(rowSaid(many, 'family_outlier', x).a, 'cb.apart 70');
});

test('a family with two odd values on one setting is one box', () => {
  const boxes = apart(report([gap('retention.ms', '1', '7', 'family'), { ...gap('retention.ms', '30', '7', 'family'), objects: ['4'], values: [{ value: '30', objects: ['4'], total: 1 }] }]));
  assert.equal(boxes.length, 1);
  assert.deepEqual([boxes[0].f.objects, boxes[0].f.total, boxes[0].f.values?.length], [['3', '4'], 2, 2]);
});

test('a broker not judged on a check is never ticked, a tie of permissions neither', () => {
  const r = report([], [{ check: 'unclean_election', state: 'found', level: 'severe', allowed_by: 3, judged: 6 }], [{ id: 1, unjudged: ['listeners_differ'] }]);
  assert.equal(tileOf(r, 'listeners_differ', r.population.brokers[0], false), 'unread');
  assert.equal(tileOf(r, 'unclean_election', r.population.brokers[1], false), 'plain');
});

test('what is out of a check or not settled is said', () => {
  const r = report([], [{ check: 'min_isr_one', unit: 'topics', state: 'partial', judged: 4, few: 10, moving: 2 }, { check: 'listeners_differ', judged: 4, no_address: 1 }]);
  const min = rowSaid(r, 'min_isr_one', x);
  assert.equal(min.note, 'cb.moving 2 · cb.outside 10');
  assert.equal(rowSaid(r, 'listeners_differ', x).b, 'cb.over 3');
  assert.equal(rowSaid(r, 'listeners_differ', x).note, 'cb.noAddress 1');
});
