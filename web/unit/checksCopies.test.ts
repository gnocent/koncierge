// Unit tests of the drawing of the topics and their copies (Contrôles).
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { bands, chips, flow, justify, squares, stateOf, atRisk } from '../src/pages/checks/copies.ts';
import type { ChecksFull, PopulationTopic } from '../src/lib/api/checks.ts';

const topic = (name: string, o: Partial<PopulationTopic> = {}): PopulationTopic => ({ name, replicas: 3, min_isr: 2, ...o });

test('green is read and good only', () => {
  assert.equal(stateOf(topic('a'), false), 'ok');
  assert.equal(stateOf(topic('a'), true), 'past');
  assert.equal(stateOf(topic('a', { copies: 'weak' }), true), 'weak');
  assert.equal(stateOf(topic('a', { copies: 'unread' }), false), 'unread');
  for (const copies of ['few', 'moving'] as const) assert.equal(stateOf(topic('a', { copies }), false), 'out');
});

test('what is at risk or unread first, the internal ones last', () => {
  const l = [topic('__consumer_offsets'), topic('b'), topic('z', { copies: 'unread' }), topic('c', { copies: 'weak' })];
  assert.deepEqual(chips(l).map((t) => t.name), ['c', 'z', 'b', '__consumer_offsets']);
});

test('chips flow in lines', () => {
  assert.deepEqual(flow([40, 40, 40], 90).map((l) => l.map((p) => p.x)), [[0, 47], [0]]);
  assert.deepEqual(flow([200], 90).length, 1);
});

test('chips fill the width of every line but the last, in the same order', () => {
  const l = justify(flow([40, 40, 40], 97), 97);
  assert.deepEqual(l.map((v) => v.map((p) => [p.i, p.x, p.w])), [[[0, 0, 45], [1, 52, 45]], [[2, 0, 40]]]);
});

test('one square a topic, three rows, twelve beyond 600, always within the width', () => {
  assert.deepEqual(squares(300, 900), { rows: 3, step: 9 });
  assert.equal(squares(2003, 900).rows, 12);
  const s = squares(2003, 500);
  assert.ok(Math.ceil(2003 / s.rows) * s.step <= 500 + 1e-9);
});

test('past the bound, bands in proportion, none lost', () => {
  const b = bands({ ok: 9000, weak: 1, few: 0, moving: 0, unread: 999 }, 1000);
  assert.deepEqual(b.map((v) => [v.state, v.n]), [['weak', 1], ['unread', 999], ['ok', 9000]]);
  assert.ok(b[0].w >= 4);
  assert.ok(Math.abs(b.reduce((a, v) => a + v.w, 0) - 1000) < 1e-6);
});

test('the topic at risk and its partitions, absent when not given', () => {
  const r = { findings: [{ check: 'min_isr_one', objects: ['b'], object_partitions: { b: 2 } }], population: { topics: [topic('b', { copies: 'weak' }), topic('a', { copies: 'weak' })], copies: { weak: 2 } } } as unknown as ChecksFull;
  assert.deepEqual(atRisk(r), { topic: r.population.topics[0], partitions: 2, others: 1 });
});
