import assert from 'node:assert/strict';
import { test } from 'node:test';
import { chosenRow, flowRows, pairRows , COLUMNS, shownColumns } from '../src/pages/flow/table.ts';
import type { Flow, FlowNode } from '../src/lib/api/flow.ts';

const node = (id: string, kind: FlowNode['kind'], o: Partial<FlowNode> = {}): FlowNode => ({ id, kind, name: id.slice(2), count: 1, rate: 10, pairs: 1, trouble: 0, readers: 1, ...o });
const read = (t: string, g: string, o: object = {}) => ({ source: `t:${t}`, target: `g:${g}`, kind: 'read' as const, rate: 5, lag: 0, state: 'ok' as const, pairs: 1, trouble: 0, ...o });

test('the families: the share late first, the others last with their number, a producer not counted is not 0', () => {
  const d = {
    whole: { families: 9, topics: 40, brokers: 3 },
    producers: [node('p:f:a', 'producers', { count: 4 }), node('p:f:b', 'producers', { uncounted: true })],
    topics: [node('f:a', 'family', { pairs: 4, trouble: 1 }), node('f:o', 'others', { count: 20, pairs: 9, trouble: 9 }), node('f:b', 'family', { pairs: 2, trouble: 1 })],
  } as unknown as Flow;
  const rows = flowRows(d, 'family', 'late', true);
  assert.deepEqual(rows.map((r) => [r.key, r.count, r.producers]), [['f:b', 1, null], ['f:a', 1, 4], ['f:o', 7, null]]);
  assert.equal(chosenRow(rows, null), 'f:b');
});

test('the topics: one line a reading, with its members; late, stopped, up to date, then the topics nobody reads and the others', () => {
  const people = [{ name: 'c-1', host: 'vm1', partitions: 3 }];
  const d = {
    producers: [],
    topics: [node('t:ok', 'topic'), node('t:late', 'topic'), node('t:stop', 'topic'), node('t:lone', 'topic', { readers: 0, no_reader: 1, pairs: 0 }), node('t:z', 'others', { count: 12 })],
    groups: [node('g:a', 'group', { people, members: 3 }), node('g:b', 'group'), node('g:s', 'group', { stopped: true, behind: { age: 9_000_000 } })],
    links: [read('ok', 'a'), read('late', 'b', { trouble: 1, bad: 1, delay: 600, lag: 40 }), read('stop', 's'), read('z', 'a', { rate: 7 })],
  } as unknown as Flow;
  const rows = flowRows(d, 'topic', 'oldest', true);
  assert.deepEqual(rows.map((r) => r.name || r.count), ['late', 'stop', 'ok', 'lone', 12]);
  assert.equal(rows[1].age, 9000);
  assert.deepEqual([rows[2].members, rows[2].membersTotal], [people, 3]);
  assert.equal(rows.at(-1)!.read, 7);
  assert.equal(chosenRow(rows, { kind: 'group', name: 's' }), 't:stop g:s');
  assert.deepEqual(flowRows(d, 'topic', 'name', false).map((r) => r.name), ['late', 'lone', 'ok', 'stop', '']);
});

test('the arrow of a reading is the slope that the server gave for that reading, whatever the curve of its group says', () => {
  const d = {
    producers: [], topics: [node('t:up', 'topic'), node('t:down', 'topic'), node('t:flat', 'topic'), node('t:none', 'topic')], groups: [node('g:a', 'group', { pairs: 4 })],
    links: [read('up', 'a', { catchup: { state: 'never', trend: 'rising' } }), read('down', 'a', { catchup: { state: 'eta', trend: 'falling' } }), read('flat', 'a', { catchup: { state: 'pace', trend: 'stable' } }), read('none', 'a')],
    lag_series: { 'g:a': { cells: [10, 5000] } },
  } as unknown as Flow;
  assert.deepEqual(flowRows(d, 'topic', 'name', false).map((r) => [r.name, r.trend]), [['down', 'down'], ['flat', undefined], ['none', undefined], ['up', 'up']]);
});

test('the brokers: by total, a lost one without figures and last either way, the times the median', () => {
  const b = (id: number, o: object = {}) => ({ id, rack: 'a', rate: 100, read: 100, replication: 100, partitions: 2, replicas: 6, coordinates: 0, down: false, uneven: false, ...o });
  const d = { broker_median: 300, broker_load: [b(1), b(2, { rate: 700, uneven: true }), b(3, { down: true })] } as unknown as Flow;
  for (const down of [true, false]) assert.equal(flowRows(d, 'broker', 'total', down).at(-1)!.name, '3');
  const rows = flowRows(d, 'broker', 'total', true);
  assert.deepEqual(rows.map((r) => [r.name, r.state, r.ofMedian]), [['2', 'uneven', 3], ['1', undefined, 1], ['3', 'down', null]]);
});

test('the export holds one line a pair, then the topics nobody reads; an unknown lag is null', () => {
  const rows = pairRows({
    level: 'topics',
    topics: [{ id: 't:a', name: 'a', rate: 4 }, { id: 't:b', name: 'b', rate: 1, readers: 0 }],
    groups: [{ id: 'g:x', name: 'x', lag_unknown: true }],
    links: [{ kind: 'read', source: 't:a', target: 'g:x', rate: 3, lag: 9, state: '' }],
  } as never);
  assert.deepEqual(rows, [
    { topic: 'a', producers: null, produced: 4, group: 'x', read: 3, lag: null, delay: null, state: 'mute' },
    { topic: 'b', producers: null, produced: 1, group: null, read: null, lag: null, delay: null, state: 'warn' },
  ]);
});

test('the columns that do not hold in the card give way: the members first, then the curve', () => {
  assert.deepEqual(shownColumns('topic', 1600), COLUMNS.topic);
  assert.deepEqual(shownColumns('topic', 1130), COLUMNS.topic.filter((c) => c !== 'members'));
  assert.deepEqual(shownColumns('topic', 970), COLUMNS.topic.filter((c) => c !== 'members' && c !== 'day'));
  assert.deepEqual(shownColumns('broker', 970), COLUMNS.broker);
});

test('a phone keeps the name and the column of the trouble', () => {
  assert.deepEqual(shownColumns('family', 354), ['name', 'late']);
  assert.deepEqual(shownColumns('topic', 354), ['name', 'oldest']);
  assert.deepEqual(shownColumns('broker', 354), ['name', 'state']);
});

test('a silent collection paints no green in the late reads of a line', async () => {
  const { lateBase } = await import('../src/pages/flow/table.ts');
  assert.equal(lateBase(3, true), 'url(#fl-mute)');
  assert.equal(lateBase(3, false), 'url(#fl-ok)');
  assert.equal(lateBase(0, false), 'url(#gd-missing)');
});
