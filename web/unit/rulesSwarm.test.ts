// Your rules in a crowd: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ClusterRulesView } from '../src/lib/api/alerts.ts';
import type { Row, Tone } from '../src/pages/alerts/rules/lanes.ts';
import { stack, swarm } from '../src/pages/alerts/rules/swarm.ts';

const row = (name: string, tone: Tone) => ({ title: name, tone, lu: { kind: 'rule', name }, over: null }) as unknown as Row;
const view = (items: object[]) => ({ items }) as unknown as ClusterRulesView;
const near = (name: string, n?: number) => ({ name, kind: 'threshold', state_now: { calm: n === undefined ? [] : [{ name: 'x', value: 1, near: n }] } });

test('no crowd up to 8 rules', () => {
  assert.equal(swarm(Array.from({ length: 8 }, (_, i) => row(`r${i}`, 'calm')), view([]), ''), null);
});

test('a crowd: what rings keeps its line, the rest is placed by distance or grouped, never at zero by default', () => {
  const rows = [row('ring', 'bad'), row('soon', 'past'), row('close', 'calm'), row('far', 'calm'), row('blind', 'calm'), row('dead', 'unmeasured'), row('cut', 'off'), row('ev', 'calm'), row('lost', 'unknown')];
  const s = swarm(rows, view([near('close', 0.9), near('far', 0.2), near('blind'), { name: 'ev', kind: 'event' }]), '')!;
  assert.deepEqual(s.ringing.map((r) => r.title), ['ring', 'soon']);
  assert.deepEqual(s.dots.map((d) => [d.row.title, d.near]), [['close', 0.9], ['far', 0.2]]);
  assert.deepEqual(s.groups.map((g) => [g.id, g.rows.map((r) => r.title)]), [['never', ['dead', 'lost']], ['far', ['blind']], ['events', ['ev']], ['off', ['cut']]]);
  assert.equal(s.quiet, 7);
});

test('the filter looks in the name and in what a rule matches', () => {
  const rows = Array.from({ length: 9 }, (_, i) => row(`r${i}`, 'calm'));
  const s = swarm(rows, view([{ ...near('r3', 0.5), match: '^orders' }]), 'ORDERS')!;
  assert.deepEqual(s.dots.map((d) => d.row.title), ['r3']);
  assert.deepEqual(s.groups, []);
  assert.equal(s.quiet, 9);
});

test('squares stack where they would cover each other', () => {
  assert.deepEqual(stack([100, 105, 140, 101], 11), [0, 1, 0, 2]);
});

test('a filter that hides what rings does not say that nothing rings', () => {
  const rows = [row('lag paiement', 'calm'), row('disk', 'bad'), ...Array.from({ length: 8 }, (_, i) => row(`r${i}`, 'calm'))];
  const s = swarm(rows, view([]), 'paiement')!;
  assert.deepEqual(s.ringing, []);
  assert.equal(s.rings, 1);
});
