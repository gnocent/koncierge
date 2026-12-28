import assert from 'node:assert/strict';
import { test } from 'node:test';
import { changeWords, elapsed, laneKept, revertEffects, versionColumns, type SectionChange } from '../src/pages/settings/facts.ts';

const none = { count: 0, names: [] };
const change = (over: Partial<SectionChange>): SectionChange => ({ section: 'alerts', status: 'changed', apply: 'hot', lines_added: 4, lines_removed: 0, added: none, removed: none, changed: none, ...over });
const count = (key: string, n: number) => `${n} ${key.replace('settingsPast.n.', '')}`;
const say = (key: string, p?: Record<string, string | number>) => `${key.replace('settingsPast.', '')}${p ? `(${Object.values(p).join('|')})` : ''}`;

test('three columns at 1280, four at 1440, six at 1920, one at least', () => {
  assert.deepEqual([200, 700, 850, 1300].map(versionColumns), [1, 3, 4, 6]);
});

test('the time since the version before', () => {
  assert.deepEqual(elapsed(12_000), { unit: 's', n: 12 });
  assert.deepEqual(elapsed(600_000), { unit: 'min', n: 10 });
  assert.deepEqual(elapsed(3 * 86_400_000), { unit: 'day', n: 3 });
});

test('a change is said by its names, and in lines when no name tells it', () => {
  assert.deepEqual(changeWords(change({ added: { count: 7, names: ['a', 'b'] }, removed: { count: 1, names: ['c'] } }), count), { head: '+ 7, − 1', full: '+ 7 settings, − 1 settings', names: 'a, b, …, c' });
  assert.deepEqual(changeWords(change({ section: 'teams', changed: { count: 1, names: ['x'] } }), count), { head: '1 teams.changed', full: '1 teams.changed', names: 'x' });
  assert.deepEqual(changeWords(change({ lines_removed: 2 }), count), { head: '+ 4 lines, − 2 lines', full: '+ 4 lines, − 2 lines', names: '' });
});

test('going back: what goes and when, and a section that no name tells', () => {
  assert.deepEqual(revertEffects([change({ removed: { count: 1, names: ['retard'] } })], say, (k) => k), ['effect.removed.one(the.settings.one(retard)|when.hot)']);
  assert.deepEqual(revertEffects([change({ section: 'export', apply: 'restart' })], say, (k) => k), ['effect.section(export|when.restart)']);
});

test('a lane is dashed until the section has a text of its own', () => {
  const added = change({ status: 'added' });
  assert.deepEqual([0, 1, 2].map((i) => laneKept([undefined, added, undefined], i, true)), [false, true, true]);
  assert.deepEqual([0, 1].map((i) => laneKept([undefined, change({})], i, true)), [true, true]);
  assert.equal(laneKept([undefined], 0, false), false);
  assert.equal(laneKept([change({ status: 'removed' }), undefined], 1, false), false);
});
