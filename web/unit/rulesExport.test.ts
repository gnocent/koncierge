// The file of the rules: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ClusterRule } from '../src/lib/api/alerts.ts';
import { ruleRows } from '../src/pages/alerts/rules/exportRows.ts';

const rule = (more: object) => ({ name: 'r', kind: 'threshold', metric: 'broker.process_cpu', op: '>', value: 1, unit: 'share', for: 0, severity: 'warn', ...more }) as unknown as ClusterRule;

test('a rule cut here says off and counts no object, never calm', () => {
  const [row] = ruleRows([rule({ active: false, off_in: ['production', 'staging'] })]);
  assert.equal(row.state_now, 'off');
  assert.equal(row.objects_now, undefined);
  assert.equal(row.active, false);
  assert.equal(row.off_in, 'production staging');
});

test('a rule without state, or not measured, counts no object', () => {
  const [none, blind, calm] = ruleRows([rule({ active: true }), rule({ state_now: { state: 'unmeasured', objects: 0 } }), rule({ state_now: { state: 'calm', objects: 0 } })]);
  assert.deepEqual([none.state_now, none.objects_now], ['unknown', undefined]);
  assert.deepEqual([blind.state_now, blind.objects_now], ['unmeasured', undefined]);
  assert.deepEqual([calm.state_now, calm.objects_now], ['calm', 0]);
});

test('what sets objects aside and the added conditions are written', () => {
  const and = [{ metric: 'broker.disk_used', op: '>', value: 0.8, unit: 'share' }];
  const [row] = ruleRows([rule({ except: '^tmp', and })]);
  assert.equal(row.except, '^tmp');
  assert.deepEqual(row.and, and);
});
