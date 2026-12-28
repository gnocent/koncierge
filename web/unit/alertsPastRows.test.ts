// The episode chosen in the history and its facts: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { words } from './alertsWords.ts';

const { defaultEpisode, factsOf } = await import('../src/pages/alerts/past/rows.ts');

const ep = (id: number, more: object = {}) => ({ id, ref: `a-${id}`, kind: 'growing_lag', alert: 'growing_lag', severity: 'warn', total: 1, opened: id * 60_000, closed: 0, seen: [], deliveries: [], resolved_alone: false, ...more }) as never;

test('the cause of the moment, else the gravest still open', () => {
  const list = [ep(1), ep(2, { severity: 'severe', closed: 5 }), ep(3, { severity: 'severe' })];
  assert.equal(defaultEpisode(list, { cause: { episode: 1 } } as never)!.id, 1);
  assert.equal(defaultEpisode(list)!.id, 3);
  assert.equal(defaultEpisode([]), undefined);
});

test('a cause says what it brought, any other says its course', () => {
  const cause = ep(1, { object: { kind: 'broker', name: '7', n: 1 } });
  const follower = ep(2, { object: { kind: 'group', name: 'etl', n: 1 }, follows: { episode: 1, how: 'established' }, closed: 200_000 });
  const of = (e: never) => factsOf(e, [cause, follower], 300_000, false, words).map((f) => f.value);
  assert.equal(of(cause).at(-1), '1 sur 2');
  assert.match(of(follower).at(-1)!, /7/);
});

test('the table adds up what repeats and puts the open ones first', async () => {
  const { sortLines, tableLines } = await import('../src/pages/alerts/past/rows.ts');
  const etl = { object: { kind: 'group', name: 'etl', n: 1 } };
  const list = [ep(1, { ...etl, closed: 70_000, resolved_alone: true }), ep(2, { ...etl, closed: 130_000, resolved_alone: true }), ep(3, etl)];
  const lines = sortLines(tableLines(list, list, 300_000, words), 'issue', true);
  assert.deepEqual(lines.map((l) => [l.e.id, l.times]), [[3, 1], [2, 2]]);
});

test('the detail says who saw it, both dates and how long it lasted', () => {
  const stamp = { at: (ms: number) => `d${ms}`, for: (ms: number) => `${ms} ms` };
  const seen = ep(1, { closed: 90_000, seen: [{ user: 'ana', at: 1 }, { user: 'li', at: 2 }] });
  const of = (e: never) => Object.fromEntries(factsOf(e, [e], 300_000, false, words, stamp).map((f) => [f.label, f.value]));
  assert.equal(of(seen)['Ouverte'], 'd60000 → d90000 (30000 ms)');
  assert.equal(of(seen)['Vue par'], 'ana, li');
  assert.equal(of(ep(2))['Vue par'], 'jamais vue');
  assert.equal(of(ep(2))['Ouverte'], 'd120000 → en cours (180000 ms)');
});
