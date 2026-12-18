// Unit tests of the state of a rack or of a machine: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { touches, placeIssues, placeState } from '../src/lib/placeState.ts';
import type { Issue } from '../src/lib/api/home.ts';

const brokers = [
  { id: 1, machine: 'm1', rack: 'a', lost: false },
  { id: 2, machine: 'm2', rack: 'a', lost: false },
  { id: 3, machine: 'm3', rack: 'b', lost: false },
];
const issue = (severity: string, focus: Issue['focus']) => ({ severity, focus }) as unknown as Issue;
const say = (key: string) => key;
const rackA = { scope: 'rack', name: 'a' } as const;

test('a problem of a broker of the rack touches the rack, not another rack', () => {
  assert.equal(touches(issue('warn', { brokers: [2] }), rackA, brokers), true);
  assert.equal(touches(issue('warn', { brokers: [3] }), rackA, brokers), false);
});

test('a problem of a machine of the rack touches the rack; of another rack does not', () => {
  assert.equal(touches(issue('warn', { machine: 'm1' }), rackA, brokers), true);
  assert.equal(touches(issue('warn', { machine: 'm3' }), rackA, brokers), false);
  assert.equal(touches(issue('warn', { rack: 'a' }), rackA, brokers), true);
});

test('a machine is touched by itself or its brokers, not by its rack', () => {
  const m = { scope: 'machine', name: 'm1' } as const;
  assert.equal(touches(issue('warn', { machine: 'm1' }), m, brokers), true);
  assert.equal(touches(issue('warn', { brokers: [1] }), m, brokers), true);
  assert.equal(touches(issue('warn', { machine: 'm2' }), m, brokers), false);
  assert.equal(touches(issue('warn', { rack: 'a' }), m, brokers), false);
});

test('placeIssues counts the others', () => {
  const r = placeIssues([issue('warn', { brokers: [1] }), issue('severe', { brokers: [3] }), issue('info', { machine: 'm3' })], rackA, brokers);
  assert.equal(r.own.length, 1);
  assert.equal(r.others, 2);
});

test('state: lost is bad; the level served gives the rest; the problems only give the count', () => {
  assert.equal(placeState({ scope: 'rack', lost: true, own: [] }, say).texte, 'phys.place.state.lost');
  assert.equal(placeState({ scope: 'rack', lost: true, own: [] }, say).niveau, 'bad');
  // Lost, its pill says so: the count of its problems does not take its place.
  assert.equal(placeState({ scope: 'rack', lost: true, own: [issue('warn', {})] }, say).court, undefined);
  const e = placeState({ scope: 'rack', lost: false, own: [issue('warn', {}), issue('severe', {})], level: { state: 'bad', cause: 'disk_full' } }, say);
  assert.equal(e.niveau, 'bad');
  assert.equal(e.texte, 'phys.place.state.bad');
  assert.equal(e.court, 'phys.place.state.short');
  assert.equal(placeState({ scope: 'machine', lost: false, own: [issue('info', {}), issue('warn', {})], level: { state: 'warn' } }, say).niveau, 'warn');
  const ok = placeState({ scope: 'machine', lost: false, own: [], level: { state: 'ok' } }, say);
  assert.equal(ok.niveau, 'ok');
  assert.equal(ok.court, undefined);
  // The problems no longer decide the level: severe problems without a served level do not make it bad, and it is never ok by default.
  assert.equal(placeState({ scope: 'machine', lost: false, own: [issue('severe', {})] }, say).niveau, 'mute');
});
