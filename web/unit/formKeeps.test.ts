// What a form that writes keeps: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { balanceHere, bulkBalance, givenOnce, limitSent, limitShown, planTopics, stillAwaited, undoView } from '../src/lib/formKeeps.ts';

const sent = (k: string, was: number) => limitSent(k, limitShown(k, was), was);

test('a quota limit left alone goes back as it was, to the byte', () => {
  for (const was of [10_000_000, 1_000, 200, 1]) assert.equal(sent('producer_byte_rate', was), was);
  assert.equal(sent('request_percentage', 12.5), 12.5);
  assert.ok(limitShown('consumer_byte_rate', 200) > 0);
});

test('a quota limit moved, or set new, goes as the form says it', () => {
  assert.equal(limitSent('producer_byte_rate', 5, 10_000_000), 5 * 1024 * 1024);
  assert.equal(limitSent('producer_byte_rate', 5, undefined), 5 * 1024 * 1024);
  assert.equal(limitSent('request_percentage', 50, 25), 50);
});

test('the topics of a plan are awaited until each is read', () => {
  const plan = [{ topic: 'a', partitions: [0] }, { topic: 'b', partitions: [1] }, { topic: 'c', partitions: [2] }];
  const awaited = planTopics(plan, 'a');
  assert.deepEqual(awaited.map((x) => x.topic), ['b', 'c']);
  assert.deepEqual(stillAwaited(awaited, 'c').map((x) => x.topic), ['b']);
  assert.deepEqual(planTopics(undefined, 'a'), []);
});

test('an undo that could not be read is not an undo with nothing left', () => {
  assert.equal(undoView(null, false), 'loading');
  assert.equal(undoView(null, true), 'failed');
  assert.equal(undoView([], false), 'none');
  assert.equal(undoView([{}], false), 'list');
});

test('the balance of a bulk gesture is told from its answer alone', () => {
  const res = { connect: 'main', op: 'stop' as const, items: [], done: 1, refused: 0, unknown: 0, skipped: 0 };
  assert.deepEqual(bulkBalance(res, 7, 'a'), { at: 7, cluster: 'a', op: 'stop', res });
  assert.equal(bulkBalance(undefined, 7, 'a'), null);
});

test('the balance of a run that ended after its panel left is still given, and shown where it ran', () => {
  assert.equal(givenOnce('connector.bulk'), true);
  assert.equal(givenOnce('connector.pause'), false);
  const b = { at: 7, cluster: 'a', res: { connect: 'main' } };
  assert.equal(balanceHere(b, 'a', 'main'), true);
  assert.equal(balanceHere(b, 'a', 'other'), false);
  assert.equal(balanceHere(b, 'z', 'main'), false);
  assert.equal(balanceHere(null, 'a', 'main'), false);
});

// The cluster of a bulk is the one it was asked on, whatever the screen shows when the answer comes.
test('the balance of a bulk goes to the cluster it was sent to', async () => {
  const { bulkAnswer } = await import('../src/lib/formKeeps.ts');
  const sent = { op: 'stop' as const, names: ['a'], connect: 'main', cluster: 'A' };
  assert.equal(bulkAnswer(sent, { op: 'stop', connect: 'main', items: [] } as never, 1)?.cluster, 'A');
  const { readFileSync } = await import('node:fs');
  assert.doesNotMatch(readFileSync(new URL('../src/components/connect/ConnectBulk.svelte', import.meta.url), 'utf8'), /@const \w+ = cluster\b/);
});

test('a quota too small for the figures of MiB/s is said in bytes, never « 0 »', async () => {
  const { limitBytes, limitShown } = await import('../src/lib/formKeeps.ts');
  assert.equal(limitBytes('producer_byte_rate', limitShown('producer_byte_rate', 200), 200), 200);
  assert.equal(limitBytes('producer_byte_rate', limitShown('producer_byte_rate', 2 * 1024 * 1024), undefined), null);
  assert.equal(limitBytes('request_percentage', 0.0001, undefined), null);
});

test('one balance per cluster and Connect: an answer that comes late hides no other', async () => {
  const { balanceKey, withBalance, withoutBalance, bulkBalance } = await import('../src/lib/formKeeps.ts');
  const of = (cluster: string) => bulkBalance({ op: 'stop', connect: 'main', items: [] } as never, 1, cluster)!;
  let kept = withBalance(withBalance({}, of('B')), of('A'));
  assert.equal(kept[balanceKey('B', 'main')].cluster, 'B');
  kept = withoutBalance(kept, 'B', 'main');
  assert.deepEqual(Object.keys(kept), [balanceKey('A', 'main')]);
});
