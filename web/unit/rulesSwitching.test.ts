import assert from 'node:assert/strict';
import { test } from 'node:test';
import { offByDefault, reached, stands, switched, type Target } from '../src/pages/alerts/rules/switching.ts';

const target = (more: Partial<Target> = {}): Target => ({ list: 'shipped', name: 'a', on: true, excluded: false, cuttable: true, offIn: [], defaultOffIn: [], ...more });
const EIGHT = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'];

test('a section without exclude keeps the 7 others left out', () => {
  const next = switched({}, target({ on: false, excluded: true }), true, 'production', EIGHT);
  assert.deepEqual(next.exclude, EIGHT.slice(1));
  assert.equal(next.shipped, undefined);
});

test('the last kind put back leaves an empty list', () => {
  assert.deepEqual(switched({ exclude: ['a'] }, target({ excluded: true }), true, 'production', []).exclude, []);
});

test('cut then followed again writes the environment, then nothing', () => {
  const cut = switched({ other: 1 }, target(), false, 'production', []);
  assert.deepEqual(cut, { other: 1, shipped: [{ name: 'a', off_in: ['production'] }] });
  assert.deepEqual(switched(cut, target({ on: false, offIn: ['production'] }), true, 'production', []), { other: 1 });
});

test('a rule keeps its other keys, and a default of cut environments is kept', () => {
  const rules = { rules: [{ name: 'a', value: 2, off_in: ['development'] }] };
  assert.deepEqual(switched(rules, target({ list: 'rules' }), false, 'production', []).rules, [{ name: 'a', value: 2, off_in: ['development', 'production'] }]);
  assert.deepEqual(switched({}, target({ offIn: ['development'], defaultOffIn: ['development'] }), false, 'production', []).shipped, [{ name: 'a', off_in: ['development', 'production'] }]);
});

test('a cut reaches the clusters of the environment, within the scope of the rule', () => {
  const all = [{ id: 'x', environment: 'production' }, { id: 'y', environment: 'production' }, { id: 'z', environment: '' }];
  assert.deepEqual(reached(all, 'production').map((c) => c.id), ['x', 'y']);
  assert.deepEqual(reached(all, 'production', ['y', 'z']).map((c) => c.id), ['y']);
  assert.deepEqual(reached(all, 'undeclared').map((c) => c.id), ['z']);
});

test('a cut asked on one cluster never stands on another, nor in another environment', () => {
  const asked = { cluster: 'staging', env: 'staging' };
  assert.equal(stands(asked, 'staging', 'staging'), true);
  assert.equal(stands(asked, 'prod', 'production'), false);
  assert.equal(stands(asked, 'prod', 'staging'), false);
  assert.equal(stands(asked, 'staging', 'undeclared'), false);
});

test('a shipped rule is cut by default only when it arrives off and is cut everywhere', () => {
  const envs = ['production', 'development'];
  assert.equal(offByDefault({ off_in: envs, default_off_in: envs }, envs), true);
  assert.equal(offByDefault({ off_in: envs, default_off_in: [] }, envs), false);
  assert.equal(offByDefault({ off_in: ['development'], default_off_in: envs }, envs), false);
});
