// The facts of the Flow tab of a connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Connector, ConnectorReader } from '../src/lib/api/ecosystem.ts';
import { fold, keepReaders, laneOf, otherReaders, sumKnown, topicsOf } from '../src/pages/connector/flow/facts.ts';

const reader = (group: string, more: Partial<ConnectorReader> = {}) => ({ group, health: 'ok', ...more }) as ConnectorReader;
const connector = (more: Partial<Connector>) => ({ connect: 'main', name: 'c', ...more }) as Connector;

test('the topics it is late on come first, then the busiest; its own reader stands apart', () => {
  const late = [reader('z', { health: 'warn', delay: 90 }), reader('mine', { own: true, health: 'bad', delay: 400 })];
  const out = topicsOf(connector({ flows: [{ topic: 'quiet', read: true, rate: 1 }, { topic: 'busy', read: true, rate: 9 }, { topic: 'late', read: true, rate: 2, readers: late }] }));
  assert.deepEqual(out.map((t) => t.flow.topic), ['late', 'busy', 'quiet']);
  assert.deepEqual([out[0].own?.group, out[0].others.map((r) => r.group), out[1].own], ['mine', ['z'], undefined]);
});

test('each other consumer group once, its worst reading first', () => {
  const flows = [{ topic: 'a', read: true, readers: [reader('g'), reader('h', { own: true })] }, { topic: 'b', read: true, readers: [reader('f'), reader('g', { health: 'bad' })] }];
  assert.deepEqual(otherReaders(connector({ flows })).map((r) => [r.group, r.health]), [['g', 'bad'], ['f', 'ok']]);
});

test('the fold counts what is hidden, what the server did not send too; a sum of nothing known is not 0', () => {
  assert.deepEqual(fold([1, 2, 3, 4], 2, (n) => n > 3, 30), { shown: [1, 2], hidden: 28, late: 1 });
  assert.deepEqual(fold([1], 3, () => true), { shown: [1], hidden: 0, late: 0 });
  assert.deepEqual([sumKnown([undefined]), sumKnown([]), sumKnown([undefined, 0])], [null, null, 0]);
});

test('a light reading keeps what only a full one brings, topic by topic', () => {
  const full = connector({ producers: 4, others: { total: 1, late: 0 }, first_loss: { ms: 5 }, flows: [{ topic: 't', read: true, rate: 1, no_reader: true, readers: [reader('g')] }] });
  const light = connector({ flows: [{ topic: 't', read: true, rate: 7 }, { topic: 'new', read: true }] });
  const out = keepReaders(full, light);
  assert.deepEqual([out.producers, out.others, out.first_loss], [4, { total: 1, late: 0 }, { ms: 5 }]);
  assert.deepEqual([out.flows![0].rate, out.flows![0].no_reader, out.flows![0].readers?.length, out.flows![1].readers], [7, true, 1, undefined]);
  assert.equal(keepReaders(connector({ name: 'other', producers: 4 }), light), light);
});

test('where a reader stands: what waits takes its share of what is kept; without age or limit, no share', () => {
  const week = 604_800_000;
  const lane = (unread: number | null, oldest: number | null, read: number | null = 5, health = 'ok', retention: number | undefined = week) => laneOf({ unread, oldest, read, health }, retention);
  assert.deepEqual(lane(90, 2000), { state: 'read', part: null });
  assert.deepEqual(lane(90, week / 4), { state: 'waiting', part: 0.25 });
  assert.deepEqual(lane(90, null, 0, ''), { state: 'waiting', part: null });
  // A reader judged well is never said blocked.
  assert.deepEqual(lane(90, null, 0), { state: 'read', part: null });
  assert.deepEqual(lane(90, week, 5, 'bad', -1), { state: 'waiting', part: null });
  assert.deepEqual(lane(null, null), { state: 'unknown', part: null });
});
