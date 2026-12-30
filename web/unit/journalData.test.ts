import assert from 'node:assert/strict';
import { test } from 'node:test';
import { effectsOf, history, onlyFailed, journalData, type RowsRead } from '../src/pages/journal/data.ts';

const words = { t: (k: string) => k, tn: (k: string) => k, tk: (k: string) => k } as never;
const base = { from: 0, to: 1000, lanes: { events: { total: 2, items: [], cells: [{ at: 0, step: 10, n: 1 }], inner: [{ at: 500, step: 5, n: 1 }] }, gestures: { total: 9, items: [] } } } as never;
const answer: RowsRead = {
  from: 0, to: 1000, step_ms: 10, total: 3, natures: {}, people: 1,
  rows: [{ key: 'ana', kind: 'person', total: 2, denied: 1, failed: 0, cells: [[0, 2, 0, 1]], items: [
    { id: 4, ts: 100, actor: 'ana', action: 'auth.denied', nature: 'denied' },
    { id: 0, change_id: 'x1', ts: 200, actor: '', action: 'topic.created', nature: 'change' },
  ] }],
  rest: { rows: 2, total: 1, denied: 0, failed: 1, cells: [] },
};

test('the rows, their signs and the others', () => {
  const { data, rows, rest } = journalData(base, answer, false, String, words);
  assert.deepEqual(rows[0].items.map((m) => [m.id, m.tone]), [['gesture:4', 'refused'], ['gesture:x1', 'outside']]);
  assert.equal(rows[0].bad, 1);
  assert.deepEqual(rows[0].cells, [{ at: 0, step: 10, n: 2, bad: 1 }]);
  assert.deepEqual(rest, { n: 2, total: 1, bad: 1, cells: [] });
  assert.equal(data.focus, undefined);
  assert.equal(data.lanes.gestures.total, 3);
  assert.equal(data.lanes.events.cells?.length, 2);
});

test('the effects of a gesture are tied to its mark, and what was not seen is never a success', () => {
  const words = { t: (k: string) => k, tn: (k: string) => k, tk: (k: string) => k } as never;
  const of = (d: object) => effectsOf({ entry: { id: 7, ts: 100 }, result: 'done', ...d } as never, (type) => type, words);
  const two = of({ effects: [{ ts: 300, type: 'leader_changed', severity: 'info', subject: 'a/0' }, { ts: 200, type: 'leader_changed', severity: 'info', subject: 'a/1' }] });
  assert.deepEqual(two?.marks.map((m) => [m.at, m.text, m.tone, m.from]), [[200, 'leader_changed ×2', 'good', 'gesture:7']]);
  assert.equal(of({ effects: [] })?.said, 'jrb.effect.none');
  assert.equal(of({})?.marks[0].tone, 'unknown');
  assert.deepEqual(of({ effects_why: 'not_followed' }), { marks: [], said: 'jrb.effect.unfollowed' });
  assert.equal(of({ result: 'denied', effects: [] }), undefined);
});

test('the failures alone: the rows that have one, their failed gestures and columns', () => {
  const row = (key: string, failed: number) => ({ key, total: 5, denied: 1, failed, cells: [[0, 5, failed, 1]], items: [{ id: 1, nature: 'gesture' }, { id: 2, nature: 'failed' }] });
  const g = onlyFailed({ total: 10, rows: [row('a', 2), row('b', 0)], rest: { rows: 3, total: 9, denied: 0, failed: 0, cells: [] } } as never);
  assert.deepEqual([g.total, g.rows.map((r) => [r.key, r.total, r.items.map((i) => i.id), r.cells]), g.rest], [2, [['a', 2, [2], [[0, 2, 2, 0]]]], undefined]);
});

test('the gestures over time: a column a day beyond two days, all rows together', () => {
  const day = (d: number, h: number) => new Date(2026, 11, d, h).getTime();
  const row = (cells: [number, number, number, number][]) => ({ key: 'a', total: 0, denied: 0, failed: 0, items: [], cells });
  const g = { from: day(16, 12), to: day(23, 12), step_ms: 3_600_000, rows: [row([[day(16, 13), 2, 1, 0], [day(17, 9), 1, 0, 0]])], rest: { rows: 1, total: 3, denied: 1, failed: 0, cells: [[day(17, 20), 3, 0, 1]] } } as unknown as RowsRead;
  assert.deepEqual(history(g), [
    { from: day(16, 12), to: day(17, 0), n: 2, bad: 1, daily: true },
    { from: day(17, 0), to: day(18, 0), n: 4, bad: 1, daily: true },
  ]);
});

test('a gesture without an answer is warned, not refused, and the rows count it apart from the failures', () => {
  const g: RowsRead = { ...answer, rows: [{ key: 'ana', kind: 'person', total: 2, denied: 0, failed: 1, unsure: 1, cells: [], items: [
    { id: 5, ts: 100, actor: 'ana', action: 'action.failed.topic.create', nature: 'failed', failed: true, unsure: true },
    { id: 6, ts: 110, actor: 'ana', action: 'action.failed.topic.create', nature: 'failed', failed: true },
  ] }] };
  const { rows } = journalData(base, g, false, String, words);
  assert.deepEqual(rows[0].items.map((m) => [m.id, m.tone]), [['gesture:5', 'warn'], ['gesture:6', 'refused']]);
  assert.deepEqual([rows[0].bad, rows[0].unsure], [1, 1]);
  assert.equal(onlyFailed(g).rows[0].total, 2);
  // The columns say them too, apart: on the rows, over time and once cut to what failed.
  const day = (d: number, h: number) => new Date(2026, 11, d, h).getTime();
  const many: RowsRead = { ...answer, rows: [{ key: 'ana', kind: 'person', total: 30, denied: 0, failed: 1, unsure: 20, items: [], cells: [[day(16, 12), 30, 1, 0, 20]] }] };
  assert.deepEqual(journalData(base, many, false, String, words).rows[0].cells!.map((c) => [c.n, c.bad, c.warn]), [[30, 1, 20]]);
  assert.deepEqual(history(many).map((c) => [c.n, c.bad, c.unsure]), [[30, 1, 20]]);
  const cut = onlyFailed(many);
  assert.deepEqual([cut.rows[0].total, cut.rows[0].cells], [21, [[day(16, 12), 21, 1, 0, 20]]]);
  assert.deepEqual(history(cut).map((c) => [c.n, c.bad, c.unsure]), [[21, 1, 20]]);
});
