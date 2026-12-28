// The facts that the History tab of a topic draws and says: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ChronicleItem } from '../src/lib/api/chronicle.ts';
import type { Flow } from '../src/lib/api/flow.ts';
import type { PartitionState, PartitionStates, TopicDetail } from '../src/lib/api/topics.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { pastFacts } = await import('../src/pages/topic/past/facts.ts');

const NOW = 2_000_000;
const STEP = 900;
const FROM = NOW - 96 * STEP;
const at = (col: number) => FROM + col * STEP;

const event = (type: string, t: number, details: Record<string, unknown> = {}, more: Partial<ChronicleItem> = {}): ChronicleItem => ({ source: 'event', type, ts: t * 1000, object: { kind: 'topic', name: 'orders' }, relation: 'self', key: `${type}:${t}`, details, ...more });
const state = (col: number, leader: number, isr = [1, 2, 3], replicas = [1, 2, 3]): PartitionState => ({ from: at(col) * 1000, leader, replicas, isr });

interface Case { items?: ChronicleItem[]; history?: PartitionStates[]; lastWrite?: number; made?: (number | null)[]; live?: boolean; historyFrom?: number }

function read({ items = [], history = [], lastWrite, made = Array(96).fill(2), live, historyFrom }: Case = {}) {
  const topic = { partitions: [{ id: 0, last_write: (lastWrite ?? NOW - 5) * 1000 }, { id: 1, last_write: (lastWrite ?? NOW - 5) * 1000 - 1000 }] } as unknown as TopicDetail;
  const flow = { series_from: FROM, series_step: STEP, produced_series: { 'pa:orders/0': { cells: made }, 'pa:orders/1': { cells: made } }, read_series: { 'g:billing': { cells: Array(96).fill(1) }, 'g:audit': { cells: Array(96).fill(3) } } } as unknown as Flow;
  const size = Array.from({ length: 96 }, (_, i) => ({ t: at(i), v: 1000 + i }));
  return pastFacts({ topic, flow, size, chronicle: { object: { kind: 'topic', name: 'orders' }, items, gestures: true }, history: { items: history, truncated: false }, from: FROM, to: NOW, live, historyFrom });
}

test('calm: the figures of the period, no change', () => {
  const f = read();
  assert.deepEqual([f.changes, f.holes, f.born, f.stopped], [[], [], null, null]);
  assert.deepEqual([f.rate, f.sum, f.most?.v, f.sizeWas, f.sizeNow, f.partitions], [4, 4 * 96 * STEP, 4, 1000, 1095, 2]);
  assert.deepEqual(f.reads.map((r) => r.group), ['audit', 'billing']);
  assert.equal(f.read?.[0], 4);
  assert.equal(f.pending, false);
});

test('a setting changed: one change by key, with who did it', () => {
  const f = read({ items: [event('topic_config_changed', at(10), { changes: [{ key: 'retention.ms', from: '604800000', to: '86400000' }, { key: 'segment.ms', to: '1000' }] }, { author: 'marie', ts_lo: (at(10) - 60) * 1000 })] });
  assert.deepEqual(f.changes.map((c) => c.kind === 'config' && [c.setting, c.from, c.to, c.by, c.at - c.since]), [['retention.ms', '604800000', '86400000', 'marie', 60], ['segment.ms', '', '1000', 'marie', 60]]);
});

test('partitions added and replicas moved, the replicas gathered', () => {
  const f = read({ items: [event('partitions_added', at(5), { from: 6, to: 12 }), event('replicas_changed', at(20), {}, { count: 3 }), event('replicas_changed', at(20) + 100, {}, { count: 2 })] });
  assert.deepEqual(f.changes.map((c) => c.kind), ['partitions', 'replicas']);
  assert.equal(f.changes[1].kind === 'replicas' && f.changes[1].count, 5);
});

test('a broker that leaves: one change, closed when all is back', () => {
  const p = (partition: number): PartitionStates => ({ partition, states: [state(0, 1), state(30, 2, [2, 3]), state(32, 2), state(33, 1)] });
  const f = read({ history: [p(0), p(1)] });
  assert.equal(f.changes.length, 1);
  const c = f.changes[0];
  assert.equal(c.kind, 'leaders');
  if (c.kind !== 'leaders') return;
  assert.deepEqual([c.at, c.until, c.broker, c.moved.length, c.shrunk], [at(30), at(33), 1, 2, [0, 1]]);
});

test('leaders of several brokers, not back yet; a reassignment is not a leader that leaves', () => {
  const f = read({ history: [{ partition: 0, states: [state(0, 1), state(30, 2, [2, 3])] }, { partition: 1, states: [state(0, 3), state(30, 2, [1, 2])] }, { partition: 2, states: [state(0, 1), state(60, 4, [2, 3, 4], [2, 3, 4])] }] });
  assert.equal(f.changes.length, 1);
  const c = f.changes[0];
  assert.deepEqual(c.kind === 'leaders' && [c.until, c.broker, c.moved.length], [null, null, 2]);
});

test('brokers that restart in turn: each partition has its own spans, and is back when it is led as at first', () => {
  const turn = read({ history: [
    { partition: 0, states: [state(0, 1), state(30, 2, [2, 3]), state(30.1, 2), state(30.2, 3, [1, 3]), state(30.3, 3), state(30.4, 1)] },
    { partition: 1, states: [state(0, 1), state(30.2, 1, [1, 3]), state(30.3, 1)] },
  ] });
  assert.equal(turn.changes.length, 1);
  const c = turn.changes[0];
  assert.ok(c.kind === 'leaders');
  assert.equal(c.until, at(30.4));
  assert.deepEqual(c.spans.filter((s) => s.left), [{ id: 0, left: true, from: at(30), to: at(30.4) }, { id: 0, left: true, from: at(30.2), to: at(30.4) }]);
  assert.deepEqual(c.spans.filter((s) => !s.left), [{ id: 0, left: false, from: at(30), to: at(30.1) }, { id: 0, left: false, from: at(30.2), to: at(30.3) }, { id: 1, left: false, from: at(30.2), to: at(30.3) }]);
});

test('a leader given back to the preferred one is told, and nothing is missing after it', () => {
  const c = read({ history: [{ partition: 0, states: [state(0, 2), state(30, 1)] }] }).changes[0];
  assert.ok(c.kind === 'leaders');
  assert.deepEqual([c.moved, c.until, c.spans], [[{ id: 0, from: 2, to: 1 }], at(30), []]);
});

test('stopped: nothing written since the last write, a setting changed just before', () => {
  const stop = NOW - 3600;
  const f = read({ lastWrite: stop, items: [event('topic_config_changed', stop - 600, { changes: [{ key: 'max.message.bytes', from: '1048576', to: '1024' }] })] });
  assert.equal(f.stopped, stop);
  assert.equal(f.stoppedAfter?.setting, 'max.message.bytes');
  assert.equal(read({ lastWrite: NOW - 600 }).stopped, null);
  assert.equal(read({ lastWrite: stop, made: Array(96).fill(0) }).stopped, null);
  assert.equal(read({ lastWrite: stop, live: false }).stopped, null);
});

test('a hole of the collection, an alert of a consumer group and a broker around', () => {
  const f = read({
    items: [
      { source: 'gap', ts_lo: at(40) * 1000, ts: at(44) * 1000, object: { kind: 'cluster', name: 'c' }, relation: 'gap' },
      { source: 'episode', type: 'lag', ts_lo: at(50) * 1000, ts: NOW * 1000, ongoing: true, object: { kind: 'group', name: 'billing' }, relation: 'consumer' },
      event('broker_restarted', at(20), {}, { object: { kind: 'broker', name: '3' }, relation: 'host' }),
    ],
  });
  assert.deepEqual(f.holes, [{ from: at(40), to: at(44) }]);
  assert.deepEqual(f.near.map((x) => [x.kind, x.name, x.to]), [['broker', '3', at(20)], ['group', 'billing', null]]);
  assert.deepEqual(f.changes, []);
});

test('around: the rebalances of a consumer group, the gestures and the operations come back, each with its author', () => {
  const f = read({
    items: [
      event('group_rebalanced', at(20), {}, { object: { kind: 'group', name: 'billing' }, relation: 'consumer' }),
      { source: 'gesture', type: 'action.offsets.reset', ts: at(30) * 1000, actor: 'ops', object: { kind: 'group', name: 'billing' }, relation: 'consumer' },
      { source: 'operation', type: 'rolling restart', ts_lo: at(40) * 1000, ts: at(60) * 1000, object: { kind: 'topic', name: 't' }, relation: 'self' },
    ],
  });
  assert.deepEqual(f.near.map((x) => [x.kind, x.type, x.deed ?? null, x.by ?? null]), [
    ['group', 'group_rebalanced', null, null],
    ['group', 'action.offsets.reset', 'gesture', 'ops'],
    ['topic', 'rolling restart', 'operation', null],
  ]);
});

test('born in the period', () => {
  const f = read({ items: [event('topic_created', at(80), { partitions: 12 })] });
  assert.equal(f.born, at(80));
  assert.equal(f.changes[0].kind === 'born' && f.changes[0].partitions, 12);
});

test('nothing read yet', () => {
  const f = pastFacts({ topic: { partitions: null } as unknown as TopicDetail, flow: null, size: [], chronicle: null, history: null, from: FROM, to: NOW });
  assert.deepEqual([f.made, f.sum, f.rate, f.sizeNow, f.pending], [[], null, null, null, true]);
});

test('a leader lost after it changed keeps its time without leader, when the first one takes it back', () => {
  const f = read({ history: [{ partition: 0, states: [state(0, 1), state(10, 2), state(30, -1), state(40, 1)] }] });
  assert.deepEqual(f.changes.map((c) => c.at), [at(10), at(30)]);
  assert.equal(f.changes[1].kind === 'leaders' && f.changes[1].until, at(40));
});

test('the peak is dated at the middle of its column, once for the figure and the drawing', () => {
  const made = Array(96).fill(2);
  made[30] = 9;
  assert.deepEqual(read({ made }).most, { v: 18, at: at(30) + STEP / 2 });
});

test('a change announced: who announced it and what was written, absent when not known', () => {
  const note = (more: Partial<ChronicleItem>) => event('change', at(10), {}, { source: 'annotation', ts_lo: at(8) * 1000, ...more });
  const [said, bare] = read({ items: [note({ author: 'marc', text: 'new schema', key: 'a' }), note({ key: 'b' })] }).notes;
  assert.deepEqual([said.declared, said.from, said.to, said.by, said.text], [true, at(8), at(10), 'marc', 'new schema']);
  assert.deepEqual(['by' in bare, 'text' in bare], [false, false]);
});

test('what was written is counted over the time that was read: a column that is not over, or begun before the first reading, counts for its part', () => {
  const young = Array.from({ length: 96 }, (_, i) => (i < 95 ? null : 2));
  assert.equal(read({ made: young, historyFrom: (NOW - 650) * 1000 }).sum, 4 * 650);
  assert.equal(read({ historyFrom: 0 }).sum, 4 * 96 * STEP);
});
