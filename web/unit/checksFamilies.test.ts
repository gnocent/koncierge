// Unit tests of the drawing of the families of topics (Contrôles).
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { apart, groups, oddSaid, line, squareStep, strip } from '../src/pages/checks/families.ts';
import type { CheckFinding, ChecksFull, PopulationFamily } from '../src/lib/api/checks.ts';

const x = { words: { t: (k: string) => k, tn: (k: string) => k }, clock: String, duration: String };
const finding = (family: string, o: Partial<CheckFinding> = {}): CheckFinding => ({ check: 'family_outlier', severity: 'info', scope: 'topic', family, objects: [`${family}.a`], total: 1, expected: '', found: '', key: 'cleanup.policy', values: [{ value: 'compact', objects: [`${family}.a`], total: 1 }], majority_value: 'delete', majority_count: 8, of: 9, ...o });
const report = (findings: CheckFinding[], families: PopulationFamily[] = []) => ({ findings, population: { families } }) as unknown as ChecksFull;

test('the heaviest first: severity, then size; a size not read is not a size', () => {
  const l = apart(report([finding('s', { object_bytes: { 's.a': 5 } }), finding('b', { object_bytes: { 'b.a': 50 } }), finding('w', { severity: 'warn' })]));
  assert.deepEqual(l.map((v) => [v.f.family, v.bytes]), [['w', undefined], ['b', 50], ['s', 5]]);
});

test('the odd topics, without the name of their family, a shared segment said once', () => {
  const f = finding('web.events', { objects: ['web.events.us.1', 'web.events.us.2'], values: [{ value: 'compact', objects: ['web.events.us.1', 'web.events.us.2'], total: 2 }], total: 2 });
  assert.deepEqual(oddSaid(f, x), { names: 'us.1, 2', value: 'compact', all: 'us.1, 2 compact' });
});

test('the families that are not apart, by what can be said of them', () => {
  const f = (name: string, state: PopulationFamily['state'], topics: number) => ({ name, state, topics }) as PopulationFamily;
  const g = groups(report([], [f('a', 'same', 5), f('b', 'same', 9), f('c', 'no_majority', 7), f('d', 'small', 2), f('e', 'partial', 6), f('f', 'apart', 9)]));
  assert.deepEqual([g.same, g.torn, g.partial, g.small].map((l) => l.map((v) => v.name)), [['b', 'a'], ['c'], ['e'], ['d']]);
});

test('squares shrink to fit, then give way to a band', () => {
  assert.equal(squareStep(10, 200, 30), 10);
  assert.ok((squareStep(240, 170, 47) ?? 9) < 6);
  assert.equal(squareStep(5000, 170, 20), null);
});

test('a line of families keeps what fits and counts the rest', () => {
  assert.deepEqual(strip([4, 4], 6, 1000).shown.length, 2);
  const s = strip(Array(100).fill(4), 6, 100);
  assert.equal(s.shown.length + s.more, 100);
  assert.ok(s.shown.at(-1)!.x + s.shown.at(-1)!.w <= 100);
});

test('a block whose families do not all fit is one band, not the first family alone', () => {
  assert.equal(line([4, 4], 6, 1000).shown.length, 2);
  assert.deepEqual(line([120, 90, 80], 5, 600), { shown: [], whole: true });
});
