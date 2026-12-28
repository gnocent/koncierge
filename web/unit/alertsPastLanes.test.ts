// The episodes of a period as marks and rows: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AlertEpisode } from '../src/lib/api/alerts';
import { plain, words } from './alertsWords.ts';

const { barWords, objectRows, pastMarks, tallRows } = await import('../src/pages/alerts/past/lanes.ts');

const NOW = 10_000_000;
const ep = (id: number, name: string, more: object = {}) =>
  ({ id, alert: `growing_lag:${name}`, kind: 'growing_lag', severity: 'warn', total: 1, opened: 1000 * id, closed: 1000 * id + 500, resolved_alone: true, object: { kind: 'group', name, n: 1 }, ...more }) as AlertEpisode;

test('a mark says how it ended, what it hangs from and that it is the worst', () => {
  const [a, b] = pastMarks([ep(1, 'eta', { severity: 'severe', closed: 0, resolved_alone: false, at_worst: true }), ep(2, 'etl', { follows: { episode: 1, how: 'time' } })], [1], NOW, words);
  assert.deepEqual([a.id, a.open, a.to, a.tone, a.look, a.tie], ['alert:1', true, undefined, 'bad', undefined, 'established']);
  assert.match(a.title, /au pire/);
  assert.deepEqual([b.look, b.tie, b.to], ['alone', 'time', 2500]);
});

test('a mark says that its rule was cut, never that it cleared by itself', () => {
  const [m] = pastMarks([ep(1, 'eta', { closed_by: 'rule_cut', resolved_alone: false })], [], NOW, words);
  assert.match(m.title!, /al\.out\.cut|règle coupée/);
  assert.doesNotMatch(m.title!, /apast\.alone|résorbée seule/);
  assert.equal(m.look, undefined);
});

test('one row for each object; past the room, the rest in one row with the most at once', () => {
  const list = [ep(1, 'eta'), ep(2, 'eta'), ep(3, 'a', { opened: 10, closed: 30 }), ep(4, 'b', { opened: 20, closed: 40 }), ep(5, 'c', { opened: 30, closed: 50 })];
  const marks = pastMarks(list, [], NOW, words);
  assert.deepEqual(objectRows(list, marks, 10, NOW, words).rows.map((r) => [r.name, r.count]), [['eta', 2], ['a', 1], ['b', 1], ['c', 1]]);
  const cut = objectRows(list, marks, 2, NOW, words);
  assert.deepEqual([cut.rows.length, cut.rest!.objects, cut.rest!.most, plain(cut.rest!.text)], [1, 3, 2, '3 autres objets, jusqu’à 2 à la fois']);
});

test('a bar says what was measured, else what is wrong; the rows that do not hold are added up', () => {
  const list = [ep(1, 'a', { opened: 10, closed: 100 }), ep(2, 'a', { opened: 50, closed: 90 }), ep(3, 'b', { opened: 200, closed: 300 }), ep(4, 'c', { opened: 400, closed: 500 })];
  const marks = pastMarks(list, [], NOW, words);
  assert.ok(barWords(list, NOW, words).get('alert:1'));
  const all = tallRows(list, marks, 200, (ms) => ms, 1000, NOW, words);
  assert.deepEqual(all.rows.map((r) => [r.name, r.lines.length]), [['a', 2], ['b', 1], ['c', 1]]);
  const short = tallRows(list, marks, 75, (ms) => ms, 1000, NOW, words);
  assert.deepEqual([short.rows.length, short.rest!.objects], [1, 2]);
});

test('a topic and a consumer group of the same name are two rows', () => {
  const list = [ep(1, 'orders', { object: { kind: 'topic', name: 'orders', n: 1 } }), ep(2, 'orders', { object: { kind: 'group', name: 'orders', n: 1 } })];
  const { rows } = objectRows(list, pastMarks(list, [], NOW, words), 10, NOW, words);
  assert.deepEqual(rows.map((r) => r.count), [1, 1]);
  assert.equal(new Set(rows.map((r) => r.key)).size, 2);
});
