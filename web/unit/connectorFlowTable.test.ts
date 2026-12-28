// The table of the Flow tab of a connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Connector, ConnectorFlow, ConnectorReader } from '../src/lib/api/ecosystem.ts';
import { chosenOf, crowdOf, delaySaid, readersHidden, rowsOf, sortRows } from '../src/pages/connector/flow/table.ts';

const reader = (group: string, more: Partial<ConnectorReader> = {}) => ({ group, health: 'ok', rate: 5, lag: 0, ...more }) as ConnectorReader;
const flow = (topic: string, more: Partial<ConnectorFlow> = {}) => ({ topic, read: true, rate: 10, ...more });
const connector = (more: object) => ({ type: 'sink', sink: { group: 'connect-c' }, ...more }) as unknown as Connector;

test('a line a topic and reader, the oldest first', () => {
  const rows = rowsOf(connector({ flows: [
    flow('a', { readers: [reader('connect-c', { own: true, lag: 40, behind: { lo: 0, age: 90_000 } }), reader('g')] }),
    flow('b', { readers: [reader('connect-c', { own: true, lag: 7, delay: 500, loss: { ms: 1000 } })] }),
  ] }));
  assert.deepEqual(sortRows(rows, 'oldest', true).map((r) => [r.topic, r.group, r.oldest, r.own]), [['b', 'connect-c', 500_000, true], ['a', 'connect-c', 90_000, true], ['a', 'g', 0, false]]);
});

test('readers not had: its own reading still comes from the flow, the rest is not had, never 0', () => {
  const [row, ...rest] = rowsOf(connector({ flows: [flow('a', { rate: undefined, sink: { read: true, lag: 12, read_rate: 0, at: 1 } })] }));
  assert.equal(rest.length, 0);
  assert.deepEqual([row.group, row.produced, row.unread, row.read, row.oldest, row.known], ['connect-c', null, 12, 0, null, false]);
  const [blind] = rowsOf(connector({ flows: [flow('a', { sink: { read: false, at: 0 } })] }));
  assert.deepEqual([blind.unread, blind.read, blind.oldest], [null, null, null]);
});

test('a source: nobody is said only when known; what is not had stays last', () => {
  const rows = rowsOf(connector({ type: 'source', sink: undefined, flows: [flow('a', { no_reader: true }), flow('b'), flow('c', { readers: [reader('g', { delay: 3 })], readers_total: 25 })] }));
  assert.deepEqual(rows.map((r) => [r.topic, r.group, r.none, r.own]), [['a', null, true, false], ['b', null, false, false], ['c', 'g', false, false]]);
  assert.deepEqual(sortRows(rows, 'read', false).map((r) => r.topic), ['c', 'a', 'b']);
});

test('the readers the server did not send are counted', () => {
  assert.equal(readersHidden(connector({ flows: [flow('c', { readers: [reader('g')], readers_total: 25 })] })), 24);
});

test('the crowd: a line a topic, those it is late on first, the rest folded in one', () => {
  const late = reader('connect-c', { own: true, health: 'bad', lag: 40, delay: 600, rate: 4 });
  const flows = [
    flow('a', { readers: [reader('connect-c', { own: true })], readers_total: 1, sink: { read: true, read_rate: 10, lag: 0, at: 1 } }),
    flow('b', { readers: [late, reader('g', { health: 'warn', delay: 90 }), reader('h')], readers_total: 3, sink: { read: true, read_rate: 4, lag: 40, at: 1 } }),
    ...Array.from({ length: 9 }, (_, i) => flow(`c${i}`, { rate: 1, readers: [reader('g')], readers_total: 1, sink: { read: true, read_rate: 1, lag: 0, at: 1 } })),
  ];
  const d = crowdOf(connector({ flows }), 9);
  assert.deepEqual(d.lines.map((l) => l.topic).slice(0, 2), ['b', 'a']);
  assert.deepEqual([d.lines[0].others, d.lines[0].late, d.lines[1].others], [2, 1, 0]);
  assert.deepEqual([d.lines.length, d.rest!.topics.length, d.rest!.made, d.rest!.read, d.rest!.late, d.rest!.upToDate], [9, 2, 2, 2, 0, true]);
  assert.deepEqual(d.readers.map((r) => [r.group, r.topics.length, r.late]), [['g', 10, true], ['h', 1, false]]);
  assert.deepEqual([d.made, d.read], [29, 23]);
});

test('the crowd: readers not had are not said absent, and a figure not had makes no sum', () => {
  const d = crowdOf(connector({ flows: [flow('a', { rate: undefined }), flow('b')] }), 1);
  assert.deepEqual([d.lines[0].others, d.lines[0].made, d.rest!.read, d.made], [null, 10, null, 10]);
  assert.equal(d.rest!.upToDate, false);
});

test('how late a line is said: never up to date without its age', () => {
  const row = (more: object) => rowsOf(connector({ flows: [flow('a', { readers: [reader('connect-c', { own: true, ...more })] })] }))[0];
  assert.equal(delaySaid(row({ lag: 0 })), 'upToDate');
  assert.equal(delaySaid(row({ lag: 12, rate: 5 })), 'ageUnknown');
  assert.equal(delaySaid(row({ lag: 40, delay: 600, health: 'bad' })), 'late');
  assert.equal(delaySaid({ ...row({}), unread: null, oldest: null }), 'unknown');
});

test('the folded topics are never said up to date when one is not measured', () => {
  const full = (topic: string, more = {}) => flow(topic, { readers: [reader('connect-c', { own: true })], readers_total: 1, sink: { read: true, read_rate: 10, lag: 0, at: 1 }, ...more });
  assert.equal(crowdOf(connector({ flows: [full('a'), full('b')] }), 1).rest!.upToDate, true);
  for (const more of [{ read: false }, { sink: { read: false, at: 0 }, readers: [reader('connect-c', { own: true, rate: undefined })] }]) {
    assert.equal(crowdOf(connector({ flows: [full('a'), full('b', more)] }), 1).rest!.upToDate, false);
  }
});

test('what the column says: the chosen topic or reader, else the worst topic of a sink whose reading is had', () => {
  const flows = [
    flow('a', { readers: [reader('connect-c', { own: true }), reader('g')] }),
    flow('b', { readers: [reader('connect-c', { own: true, health: 'bad', delay: 600, lag: 9 })] }),
  ];
  const c = connector({ flows });
  assert.deepEqual(chosenOf(c, 'a'), { topic: 'a' });
  assert.deepEqual(chosenOf(c, 'group:g'), { group: 'g' });
  assert.deepEqual(chosenOf(c, null), { topic: 'b' });
  for (const unknown of ['zz', 'group:zz']) assert.deepEqual(chosenOf(c, unknown), { topic: 'b' });
  assert.equal(chosenOf(connector({ flows: [flow('a')] }), null), null);
  assert.equal(chosenOf(connector({ type: 'source', sink: undefined, flows }), null), null);
});
