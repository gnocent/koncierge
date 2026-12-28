// The bytes that the boxes and the ribbons of the flow carry (0.60): `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Flow, FlowBrokerLoad, FlowNode } from '../src/lib/api/flow.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { addWeights, weightOf } = await import('../src/lib/weight.ts');
const { loadWeights } = await import('../src/pages/flow/brokers.ts');
const { pathFrame, pathModel } = await import('../src/pages/flow/path.ts');
const { chainRows } = await import('../src/pages/flow/pathTable.ts');
const { flowRows } = await import('../src/pages/flow/table.ts');

const node = (id: string, kind: FlowNode['kind'], name: string, o: Partial<FlowNode> = {}) => ({ id, kind, name, count: 1, rate: 10, pairs: 1, trouble: 0, readers: 1, ...o }) as FlowNode;
const load = (id: number, rack: string, o: Partial<FlowBrokerLoad> = {}) => ({ id, rack, rate: 10, read: 20, replication: 5, partitions: 1, replicas: 2, coordinates: 0, down: false, uneven: false, ...o }) as FlowBrokerLoad;
const leader = (source: string, target: string, rate: number, bytes_rate?: number) => ({ source, target, kind: 'leader', rate, bytes_rate, lag: 0, state: '', pairs: 0, trouble: 0 });

/** `a` weighs 100 bytes a message, `b` has no mean size; the group reads both. */
const flow = (): Flow =>
  ({
    producers: [], members: [], links: [leader('t:a', 'r:x', 6, 600), leader('t:a', 'r:y', 4, 400), leader('t:b', 'r:y', 5)],
    topics: [node('t:a', 'topic', 'a', { rate: 10, bytes_rate: 1000 }), node('t:b', 'topic', 'b', { rate: 5 })],
    brokers: [node('r:x', 'rack', 'x'), node('r:y', 'rack', 'y')],
    groups: [node('g:g', 'group', 'g')],
    paths: [
      { topic: 't:a', place: 'r:x', group: 'g:g', rate: 6, bytes_rate: 600, lag: 0 },
      { topic: 't:a', place: 'r:y', group: 'g:g', rate: 4, bytes_rate: 400, lag: 0 },
      { topic: 't:b', place: 'r:y', group: 'g:g', rate: 5, lag: 0 },
    ],
    broker_load: [load(1, 'x', { bytes_rate: 600, read_bytes_rate: 1200, replication_bytes_rate: 300 }), load(2, 'y', { bytes_rate: 400, bytes_partial: true })],
  }) as unknown as Flow;

test('parts add up; a part with a rate and no bytes makes a floor, one without a rate does not', () => {
  assert.deepEqual(weightOf([{ rate: 6, bytes_rate: 600 }, { rate: 0 }]), { sum: 600, known: true, short: false });
  assert.deepEqual(weightOf([{ rate: 6, bytes_rate: 600 }, { rate: 5 }]), { sum: 600, known: true, short: true });
  assert.deepEqual(weightOf([{ rate: 5 }]), { sum: 0, known: false, short: true });
  assert.deepEqual(addWeights([weightOf([{ rate: 6, bytes_rate: 600 }]), weightOf([{ rate: 5 }])]), { sum: 600, known: true, short: true });
});

test('end to end: a topic, a consumer group and a ribbon carry the bytes of their own chains', () => {
  const m = pathModel(flow());
  assert.deepEqual(m.topics.find((q) => q.id === 't:a')!.weight, { sum: 1000, known: true, short: false });
  assert.equal(m.topics.find((q) => q.id === 't:b')!.weight.known, false);
  assert.deepEqual(m.groups[0].weight, { sum: 1000, known: true, short: true });
  assert.deepEqual(m.places[0].weight, { sum: 600, known: true, short: false });
  assert.deepEqual(m.places[0].readWeight, { sum: 1200, known: true, short: false });
  const f = pathFrame(m, 1131, 536);
  const rib = (stage: string, topic: string) => f.ribbons.filter((r) => r.stage === stage && r.topic === topic);
  assert.equal(rib('out', 't:a').reduce((s, r) => s + r.weight.sum, 0), 1000);
  assert.ok(rib('out', 't:b').every((r) => !r.weight.known));
});

test('a rack drawn whole says what its brokers produce, not the greater of what they produce and have read', () => {
  const d = flow();
  d.broker_load = Array.from({ length: 80 }, (_, i) => load(i + 1, 'xy'[i % 2], { bytes_rate: 100 }));
  const f = pathFrame(pathModel(d), 1131, 536);
  assert.equal(f.whole, true);
  assert.deepEqual(f.brokers.map((b) => [b.place.rate, b.place.read, b.place.weight.sum]), [[400, 800, 4000], [400, 800, 4000]]);
});

test('each of the three sums of a broker has its own floor', () => {
  const w = loadWeights([load(1, 'x', { bytes_rate: 600, read_bytes_rate: 1200, replication_bytes_rate: 300, replication_bytes_partial: true })]);
  assert.deepEqual([w.produced.short, w.read.short, w.copied.short], [false, false, true]);
});

test('the brokers that do not answer weigh nothing; the tables carry the bytes that are known only', () => {
  const w = loadWeights([load(1, 'x', { bytes_rate: 600 }), load(2, 'x', { down: true, bytes_rate: 900 })]);
  assert.equal(w.produced.sum, 600);
  assert.equal(w.read.known, false);
  const [one, two] = flowRows(flow(), 'broker', 'name', false);
  assert.deepEqual([one.weights?.produced?.sum, one.weights?.read?.sum, one.weights?.copied?.sum, one.weights?.total?.sum], [600, 1200, 300, 2100]);
  assert.deepEqual([two.weights?.produced?.short, two.weights?.read], [true, undefined]);
  const rows = chainRows(flow());
  assert.equal(rows.find((r) => r.topic === 'a')!.readWeight!.sum, 1000);
  assert.equal(rows.find((r) => r.topic === 'b')!.readWeight!.known, false);
});
