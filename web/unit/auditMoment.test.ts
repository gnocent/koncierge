import assert from 'node:assert/strict';
import { test } from 'node:test';
import { focusOf, openedGesture, openedOf, rowsOf } from '../src/pages/audit/data.ts';

const same = (key: string) => key;
const words = { t: same, tn: same, tk: (k: string, _?: unknown, fallback?: string) => fallback ?? k, at: String, hour: String, cluster: (id: string) => `c:${id}` } as never;
const HOUR = 3_600_000;
const item = (id: number, ts: number, action: string) => ({ id, ts, actor: 'a', action, nature: 'gesture' });
const answer = {
  from: 0,
  to: 24 * HOUR,
  step_ms: HOUR,
  rows: [{ key: 'a', total: 3, denied: 0, failed: 0, cells: [], items: [item(1, 2 * HOUR, 'login'), item(2, 3 * HOUR, 'user.role'), item(3, 20 * HOUR, 'action.topic.create')] }],
  moment: {
    from: 2 * HOUR,
    to: 20 * HOUR,
    entered: { entry: 1, at: 2 * HOUR },
    gives: { entry: 2, at: 3 * HOUR },
    then: { entry: 3, at: 20 * HOUR },
    links: [{ from: 'entered', to: 'gives', link: 'time' }, { from: 'gives', to: 'then', link: 'established' }],
  },
} as never;

test('the gestures of the moment are tied to the one before', () => {
  const items = rowsOf(answer, 'actor', words).rows[0].items;
  assert.deepEqual(items.map((x) => [x.from, x.tie]), [[undefined, undefined], ['gesture:1', 'time'], ['gesture:2', 'established']]);
});

test('the right given is opened, before and after, and framed without the step taken hours later', () => {
  assert.equal(openedOf(answer), 2);
  const opened = openedGesture(
    answer,
    { entry: { id: 2, ts: 3 * HOUR, actor: 'a', action: 'user.role' }, result: 'done', change: { of: 'rights', columns: [{ name: 'par1', before: 'reader', after: 'operator', hit: true }, { name: 'ams1', before: null, after: null, hit: false }] } },
    words,
  );
  assert.deepEqual(opened.panel, {
    kind: 'rows',
    rows: [
      { name: 'c:par1', before: 'reader', after: 'operator', state: 'changed' },
      { name: 'c:ams1', before: '–', after: '–', state: 'same' },
    ],
    rest: undefined,
  });
  const focus = focusOf(answer, opened)!;
  assert.ok(focus.from < 2 * HOUR && focus.to > 3 * HOUR && focus.to < 4 * HOUR);
});
