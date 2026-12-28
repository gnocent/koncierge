import assert from 'node:assert/strict';
import test from 'node:test';
import { listedShort } from '../src/pages/moves/model.ts';
import { outsideDrawing, outsideRows, outsideStale } from '../src/pages/moves/outsideModel.ts';

const receiver = (broker: number, total: number, copied: number) => ({ broker, host: `h${broker}`, rack: 'a', partitions: 1, moving: 1, pending: 0, done: 0, failed: 0, total_bytes: total, copied_bytes: copied, fresh: false, lost: false });
const giver = (broker: number) => ({ broker, host: `h${broker}`, rack: 'a', partitions: 1, done: 0, bytes: 100, serve_bytes: 0 });
const outside = (over: object = {}) => ({
  moves_at: 1, move_partitions: 1, move_topics: 1, throttle_topics: 0, throttle_replicas: 0, topics: [], brokers: [],
  moves: [{ topic: 't', partitions: 1, parts: [{ partition: 2, adding: [3], removing: [1], to: [2, 3], size: 100, copied: 40 }] }],
  receivers: [receiver(3, 100, 40)], givers: [giver(1)], arrivals: [{ topic: 't', partition: 0, from: [1, 2], to: [2, 3], size: 50 }], arrived: 1, ...over,
});

test('a partition under way leaves the replicas it loses and keeps the others', () => {
  const [under, landed] = outsideRows(outside());
  assert.deepEqual([under.before, under.after, under.bytes, under.state], [[2, 1], [2, 3], 100, 'moving']);
  assert.deepEqual([landed.bytes, landed.state], [50, 'done']);
});

test('the copied part counts what has arrived', () => {
  const d = outsideDrawing(outside())!;
  assert.equal(d.model.total, 150);
  assert.equal(d.model.copied, 90);
});

test('a ribbon to a broker that is not named is not drawn; without receivers nothing is', () => {
  assert.equal(outsideDrawing(outside({ givers: [] }))!.model.pairs.length, 0);
  assert.equal(outsideDrawing(outside({ receivers: undefined })), null);
});

test('an old reading, or one that can no longer be made, is dated', () => {
  const o = { moves_at: 1_000_000 } as never;
  assert.equal(outsideStale(o, 1_060_000, null), undefined);
  assert.equal(outsideStale(o, 1_000_000 + 6 * 60_000, null), 1_000_000);
  assert.equal(outsideStale(o, 1_060_000, 1_050_000), 1_000_000);
});

test('a receiver whose copies on the way are not all listed is said so', () => {
  const r = (moving: number, listed: number) => ({ moving, queue: { moving: Array(listed) } }) as never;
  assert.equal(listedShort(r(3, 1)), true);
  assert.equal(listedShort(r(2, 2)), false);
});

test('a receiver that is not read leaves the job without a copied total', () => {
  const d = outsideDrawing(outside({ receivers: [{ ...receiver(3, 100, 0), copied_at_least: true }] }))!;
  assert.deepEqual([d.model.copied, d.model.receivers[0].blind], [null, true]);
});
