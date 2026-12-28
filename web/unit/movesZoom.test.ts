import { test } from 'node:test';
import assert from 'node:assert/strict';
import { find, sourcesInto } from '../src/pages/moves/zoomModel.ts';

const part = (topic: string, from: number, state: string, copied: number | null, bytes = 100) => ({ topic, partition: 0, from, bytes, copied, state }) as never;
const model = {
  receivers: [{ broker: 95, host: 'kafka-c8', rack: 'dc-c', queue: { done: [part('a', 1, 'done', 100)], moving: [part('b', 2, 'moving', 40)], failed: [part('d', 1, 'failed', 0)], pending: [part('c', 2, 'pending', 0)] } }],
  givers: [{ broker: 1, host: 'kafka-a1', rack: 'dc-a' }, { broker: 2, host: 'kafka-b1', rack: 'dc-b' }],
} as never;

test('what each machine still has to send to a broker, the failed left out', () => {
  assert.deepEqual(sourcesInto(model, 95).map((s) => [s.host, s.partitions, s.left]), [['kafka-a1', 1, 0], ['kafka-b1', 2, 160]]);
});

test('a copy not read gives no rest for its machine', () => {
  const blind = structuredClone(model) as { receivers: { queue: { moving: { copied: number | null }[] } }[] };
  blind.receivers[0].queue.moving[0].copied = null;
  assert.equal(sourcesInto(blind as never, 95).find((s) => s.host === 'kafka-b1')!.left, null);
});

test('the search finds a broker, a machine, a topic by the broker it arrives on', () => {
  assert.deepEqual(find(model, 'broker 95'), { kind: 'broker', id: 95 });
  assert.deepEqual(find(model, '95'), { kind: 'broker', id: 95 });
  assert.deepEqual(find(model, 'kafka-c8'), { kind: 'machine', host: 'kafka-c8' });
  assert.deepEqual(find(model, 'b'), { kind: 'broker', id: 95 });
  assert.equal(find(model, 'nothing'), null);
});

test('a cut list gives no rest and only a floor of what a machine gives', () => {
  const cut = { ...(model as object), drawn: 4, partitions: 20_000 } as never;
  assert.deepEqual(sourcesInto(cut, 95).map((s) => [s.left, s.atLeast]), [[null, true], [null, true]]);
});
