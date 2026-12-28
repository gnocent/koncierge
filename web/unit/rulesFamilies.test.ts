// The squares of the shipped rules, family by family: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ClusterRulesView, RuleStateName } from '../src/lib/api/alerts.ts';
import { families } from '../src/pages/alerts/rules/families.ts';

const rule = (kind: string, state: RuleStateName, more: Record<string, unknown> = {}) => ({ kind, family: 'replication', state, active: true, ...more });
const view = (shipped: unknown[], thresholds: unknown[] = []) => ({ shipped, thresholds }) as unknown as ClusterRulesView;
const one = (shipped: unknown[]) => families(view(shipped), String)[0];

test('a covered, unmeasured or unknown rule keeps the family from its sentence, and is never green', () => {
  for (const state of ['covered', 'unmeasured', 'unknown'] as const) {
    const f = one([rule('a', 'calm'), rule('b', state)]);
    assert.equal(f.head, 'dash');
    assert.deepEqual(f.squares.map((s) => s.tone), ['calm', state]);
    assert.ok(!f.says.some((p) => 'key' in p));
  }
  assert.equal(one([rule('a', 'calm'), rule('b', 'idle')]).head, 'tick');
  assert.equal(one([rule('a', 'idle')]).head, 'idle');
});

test('what rings comes first; a rule that does not alert is amber when it is over', () => {
  const f = one([rule('a', 'calm', { active: false }), rule('b', 'calm'), rule('c', 'crossed', { active: false }), rule('d', 'crossed', { severity: 'severe' })]);
  assert.deepEqual(f.squares.map((s) => `${s.kind}:${s.tone}`), ['d:bad', 'b:calm', 'c:hot', 'a:off']);
  assert.equal(f.head, 'bad');
  assert.equal(one([rule('a', 'past')]).head, 'warn');
  assert.equal(one([rule('a', 'calm', { active: false })]).head, 'hush');
});

test('the thresholds join their family, and the figures of the sentences come from the view', () => {
  const disk = rule('disk_full', 'calm', { family: 'disk', worst: { name: '1', value: 0.37 } });
  const host = rule('host_disk_full', 'calm', { family: 'disk', worst: { name: 'h', value: 0.2 } });
  const threshold = { kind: 'threshold', name: 'produce_failures', family: 'brokers', state: 'calm', active: true, brokers: 12 };
  const got = families(view([disk, host], [threshold]), (v) => `${Math.round(v * 100)} %`);
  assert.deepEqual(got.map((f) => f.id), ['brokers', 'disk']);
  assert.deepEqual(got[0].says, [{ stem: 'rboard.family.brokers', n: 12 }]);
  assert.equal(got[0].squares[0].kind, 'produce_failures');
  assert.deepEqual(got[1].says, [{ key: 'rboard.family.disk', vars: { v: '37 %' } }]);
});
