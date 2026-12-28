import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Flow, FlowNode } from '../src/lib/api/flow.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { chainRows, sortPathRows, litPathRows, chosenPathRow, pathExportRows } = await import('../src/pages/flow/pathTable.ts');

const node = (n: Partial<FlowNode>) => ({ count: 1, rate: 0, pairs: 0, trouble: 0, readers: 0, ...n }) as FlowNode;
const flow = (f: Partial<Flow>) => ({ topics: [], producers: [], brokers: [], groups: [], members: [], links: [], paths: [], broker_load: [], ...f }) as unknown as Flow;
const load = (id: number, rack: string) => ({ id, rack, rate: 0, read: 0, down: false }) as never;
const leader = (topic: string, place: string, rate: number) => ({ kind: 'leader', source: topic, target: place, rate }) as never;
const chain = (topic: string, place: string, group: string, rate: number, member?: string) => ({ topic, place, group, rate, lag: 0, ...(member ? { member } : {}) }) as never;

const f = flow({
  topics: [node({ id: 't:a', kind: 'topic', name: 'a', rate: 30 }), node({ id: 't:b', kind: 'topic', name: 'b', rate: 5 }), node({ id: 't:c', kind: 'topic', name: 'c', rate: 1, no_reader: 1, no_reader_rate: 1 })],
  producers: [node({ id: 'p:t:a', kind: 'producers', name: 'a', count: 4 })],
  groups: [node({ id: 'g:x', kind: 'group', name: 'x', state: 'ok', members: 2 }), node({ id: 'g:y', kind: 'group', name: 'y', state: 'bad', delay: 120, members: 1 })],
  broker_load: [load(1, 'r1'), load(2, 'r1'), load(3, 'r2')],
  links: [leader('t:a', 'r:r1', 20), leader('t:a', 'r:r2', 10), leader('t:b', 'r:r1', 5), leader('t:c', 'r:r2', 1), { kind: 'produced', source: 'p:t:a', target: 't:a', rate: 30 } as never],
  pairs: [
    { topic: 't:a', group: 'g:x', rate: 30, lag: 0, state: 'ok' },
    { topic: 't:b', group: 'g:x', rate: 5, lag: 900, delay: 45, state: 'warn', approx: true },
    { topic: 't:a', group: 'g:y', rate: 30, rate_partial: true, lag: 0, delay: 120, state: 'bad' },
  ],
  paths: [chain('t:a', 'r:r1', 'g:x', 20, 'm:x/1'), chain('t:a', 'r:r2', 'g:x', 10, 'm:x/2'), chain('t:a', 'r:r1', 'g:y', 30, 'm:y/1'), chain('t:b', 'r:r1', 'g:x', 5, 'm:x/1')],
});

test('one line a topic and consumer group, then the topic nobody reads', () => {
  const rows = sortPathRows(chainRows(f), 'written', true);
  assert.deepEqual(rows.map((r) => [r.topic, r.group ?? null]), [['a', 'x'], ['a', 'y'], ['b', 'x'], ['c', null]]);
});

test('figures of a line: written, brokers of the racks written to, consumers and rate read of the pair', () => {
  const [ax, ay, bx, c] = sortPathRows(chainRows(f), 'written', true);
  assert.deepEqual([ax.written, ax.brokers, ax.producers, ax.consumers, ax.read], [30, 3, 4, 2, 30]);
  assert.deepEqual([ay.consumers, ay.read, ay.state, ay.late], [1, 30, 'bad', 120]);
  assert.deepEqual([bx.brokers, bx.consumers, bx.read], [2, 1, 5]);
  assert.deepEqual([c.group, c.read, c.consumers], [undefined, undefined, undefined]);
});

test('a column sorts, a line without the figure comes last, and a choice lights every line of the object', () => {
  const rows = chainRows(f);
  assert.deepEqual(sortPathRows(rows, 'read', false).map((r) => r.key), ['t:b|g:x', 't:a|g:x', 't:a|g:y', 't:c']);
  assert.deepEqual(sortPathRows(rows, 'read', true).map((r) => r.key).slice(-1), ['t:c']);
  assert.deepEqual(litPathRows(rows, { kind: 'group', name: 'x' }), ['t:a|g:x', 't:b|g:x']);
  assert.equal(chosenPathRow(rows, { kind: 'topic', name: 'c' }), 't:c');
});

test('the lag, the age and the share of a line are those of its pair, not of its consumer group', () => {
  const [ax, ay, bx] = sortPathRows(chainRows(f), 'written', true);
  assert.deepEqual([ax.state, ax.late], ['ok', null]);
  assert.deepEqual([bx.state, bx.late, bx.approx], ['warn', 45, true]);
  assert.deepEqual([ax.approx, ay.readPartial], [false, true]);
});

test('without the pairs the lag of a line is not measured, and the rate is that of the chains', () => {
  const rows = chainRows({ ...f, pairs: undefined } as Flow);
  const ay = rows.find((r) => r.key === 't:a|g:y')!;
  assert.deepEqual([ay.read, ay.state, ay.late, ay.stopped], [30, undefined, null, undefined]);
  // A pair the server did not tell: its rate is not measured either.
  const lone = chainRows({ ...f, pairs: [] } as Flow).find((r) => r.key === 't:a|g:y')!;
  assert.equal(lone.read, undefined);
});

test('the export of the table gives its lines', () => {
  const out = pathExportRows(f);
  assert.deepEqual(out.map((r) => [r.topic, r.group]), [['a', 'x'], ['a', 'y'], ['b', 'x'], ['c', null]]);
  assert.deepEqual([out[1].read, out[1].read_partial, out[1].delay, out[1].state], [30, true, 120, 'bad']);
  assert.deepEqual([out[3].read, out[3].state], [null, null]);
});

test('every node of topics has a line: its couples, else nobody reads it, else a dash', () => {
  const g = flow({
    topics: [node({ id: 't:a', kind: 'topic', name: 'a', rate: 5 }), node({ id: 't:dlq', kind: 'topic', name: 'dlq', rate: 1, no_reader: 1, no_reader_rate: 1 }), node({ id: 't:z', kind: 'topic', name: 'z', rate: 0 })],
    groups: [node({ id: 'g:x', kind: 'group', name: 'x', state: 'ok' })],
    broker_load: [load(1, 'r1')],
    links: [leader('t:a', 'r:r1', 5)],
    paths: [chain('t:a', 'r:r1', 'g:x', 5)],
  });
  assert.deepEqual(chainRows(g).map((r) => [r.topic, r.group ?? null, r.nobody ?? null]), [['a', 'x', null], ['dlq', null, 'all'], ['z', null, 'unknown']]);
  assert.deepEqual(pathExportRows(g).map((r) => [r.topic, r.nobody_reads]), [['a', null], ['dlq', 'all'], ['z', 'unknown']]);
});

test('a family read in part has, besides its couples, a line of the topics nobody reads with their rate', () => {
  const g = flow({
    topics: [node({ id: 'f:F', kind: 'family', name: 'F', count: 5, rate: 10, no_reader: 2, no_reader_rate: 3 })],
    groups: [node({ id: 'g:x', kind: 'group', name: 'x' })],
    broker_load: [load(1, 'r1')],
    links: [leader('f:F', 'r:r1', 10)],
    paths: [chain('f:F', 'r:r1', 'g:x', 7)],
  });
  assert.deepEqual(chainRows(g).map((r) => [r.group ?? null, r.nobody ?? null, r.nobodyCount ?? null, r.written]), [['x', null, null, 10], [null, 'part', 2, 3]]);
  assert.deepEqual(pathExportRows(g).map((r) => [r.nobody_reads, r.topics_unread, r.written]), [[null, null, 10], ['part', 2, 3]]);
});

test('a folded line of consumer groups tells their number', () => {
  const g = flow({
    topics: [node({ id: 't:a', kind: 'topic', name: 'a', rate: 5 })],
    groups: [node({ id: 'others:groups', kind: 'others', name: 'rest', count: 7 })],
    broker_load: [load(1, 'r1')],
    links: [leader('t:a', 'r:r1', 5)],
    paths: [chain('t:a', 'r:r1', 'others:groups', 5)],
  });
  assert.equal(chainRows(g)[0].groupCount, 7);
});

test('without a choice no line is marked', () => {
  assert.equal(chosenPathRow(chainRows(f), null), undefined);
});
