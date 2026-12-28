// What the Reassignments screen draws of a job: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { MoveGiver, MoveProgress, MoveReceiver, MoveRow } from '../src/lib/api/actions.ts';
import { chipsOf, chipWidth, machineRate, takerEnd, crowdOf, endOf, queueScale, modelOf, NEW_COPY, speedOf , squarePer, squareRuns } from '../src/pages/moves/model.ts';

const rec = (broker: number, o: Partial<MoveReceiver> = {}): MoveReceiver => ({ broker, host: `h${broker}`, rack: 'a', partitions: 1, moving: 1, pending: 0, done: 0, failed: 0, total_bytes: 100, copied_bytes: 40, fresh: false, lost: false, ...o });
const give = (broker: number, o: Partial<MoveGiver> = {}): MoveGiver => ({ broker, host: `h${broker}`, rack: 'a', partitions: 1, done: 0, bytes: 100, serve_bytes: 0, ...o });
const row = (p: number, before: number[], after: number[], o: Partial<MoveRow> = {}): MoveRow => ({ t: 't', p, before, after, bytes: 100, state: 'pending', ...o });
const progress = (o: Partial<MoveProgress> = {}): MoveProgress => ({ copied: 40, to_copy: 200, bytes_known: true, throttle: 0, samples: [], ...o });

test('partitions, ribbons and queues: each arrival takes its part of the bytes', () => {
  const m = modelOf(
    [row(0, [1, 2], [3, 4], { bytes: 200, copied: 60, state: 'moving' }), row(1, [1], [1, 3]), row(2, [1], [3], { state: 'failed' }), row(3, [1], [3], { state: 'cancelled' }), row(4, [1, 2], [3], { state: 'done' })],
    progress({ receivers: [rec(4), rec(3)], givers: [give(2), give(1)] }),
  );
  assert.deepEqual(m.pairs.map((p) => [p.from, p.to, p.partitions, p.total, p.copied]), [[1, 3, 2, 200, 130], [2, 4, 1, 100, 30], [NEW_COPY, 3, 1, 100, 0]]);
  const three = m.receivers[0];
  assert.deepEqual([three.broker, three.queue.done.length, three.queue.moving.length, three.queue.failed.length, three.queue.pending.length, three.left], [3, 1, 1, 1, 1, 60]);
  assert.deepEqual([m.newCopies, m.dropped, m.partitions, m.counts.failed, m.total, m.copied, m.left, m.share], [true, 1, 5, 1, 200, 40, 160, 0.2]);
});

test('an unread size is not zero bytes, an unmeasured speed is not zero', () => {
  const m = modelOf([], progress({ bytes_known: false, eta: { state: 'measuring', rate: 0, rate_per_receiver: 0, receivers: 1, window_s: 0 } }));
  assert.deepEqual([m.total, m.copied, m.left, m.share, m.rate, m.end.ms], [null, null, null, null, null, null]);
  assert.equal(speedOf([rec(1, { rate: 5 }), rec(2)]), null);
  assert.equal(speedOf([rec(1, { rate: 5 }), rec(2, { moving: 0 })]), 5);
});

test('an end is a bound as soon as a receiver with something left has none', () => {
  assert.deepEqual(endOf([rec(1, { end_ms: 10 }), rec(2)]), { ms: 10, atLeast: true });
  assert.deepEqual(endOf([rec(1, { end_ms: 10 }), rec(2, { end_ms: 30 })]), { ms: 30, atLeast: false });
  assert.deepEqual(endOf([rec(1)]), { ms: null, atLeast: false });
  const eta = { state: 'running' as const, rate: 8, rate_per_receiver: 8, receivers: 1, window_s: 900, end_ms: 50, at_least: true };
  const m = modelOf([], progress({ eta, receivers: [rec(1, { end_ms: 20 }), rec(2, { end_ms: 50 }), rec(3)] }));
  assert.deepEqual([m.end, m.rate, m.last?.broker], [{ ms: 50, atLeast: true }, 8, 2]);
});

test('beyond 24 givers: machines, and the receivers folded once a rack has more than six', () => {
  const givers = Array.from({ length: 25 }, (_, i) => give(100 + i, { host: `g${i % 5}` }));
  const receivers = Array.from({ length: 7 }, (_, i) => rec(1 + i, { host: i < 4 ? 'x' : 'y', rate: i < 4 ? 2 : undefined, end_ms: 10 + i, fresh: i < 4 }));
  const rows = receivers.map((r, i) => row(i, [100 + i], [r.broker], { state: 'moving', copied: 10 }));
  const m = modelOf(rows, progress({ receivers, givers }));
  const crowd = crowdOf(m)!;
  assert.equal(crowd.givers.length, 5);
  assert.deepEqual(crowd.givers.map((g) => g.brokers.length), [5, 5, 5, 5, 5]);
  assert.deepEqual(crowd.takers!.map((t) => [t.host, t.total, t.copied, t.rate, t.end.ms, t.fresh]), [['x', 400, 40, 8, 13, true], ['y', 300, 30, null, 16, false]]);
  assert.equal(crowdOf(modelOf(rows, progress({ receivers, givers: givers.slice(0, 24) }))), null);
});

test('a copy whose bytes are not read is not measured, never 0', () => {
  const rows = [row(0, [1], [2], { state: 'moving' }), row(1, [3], [4])];
  const m = modelOf(rows, progress({ copied: 0, receivers: [rec(2), rec(4)] }));
  assert.deepEqual([m.copied, m.left, m.share, m.total], [null, null, null, 200]);
  assert.deepEqual(m.pairs.map((p) => [p.to, p.copied]), [[2, null], [4, 0]]);
  assert.equal(m.receivers[0].queue.moving[0].copied, null);
  // A copy read at 0 is a measure.
  const read = modelOf([row(0, [1], [2], { state: 'moving', copied: 0 })], progress({ copied: 0 }));
  assert.deepEqual([read.share, read.pairs[0].copied], [0, 0]);
});

test('a queue: arrived in one piece, each partition on its way or failed, what is to come in one piece', () => {
  const m = modelOf(
    [row(0, [1], [3], { state: 'done' }), row(1, [1], [3], { state: 'done' }), row(2, [1], [3], { state: 'moving', copied: 30 }), row(3, [1], [3], { state: 'failed' }), row(4, [1], [3])],
    progress({ receivers: [rec(3)] }),
  );
  const q = m.receivers[0].queue;
  const chips = chipsOf(q, true, 400);
  assert.deepEqual(chips.map((c) => [c.kind, c.parts.length, c.weight]), [['done', 2, 200], ['moving', 1, 100], ['failed', 1, 100], ['pending', 1, 100]]);
  // Without the sizes, the partitions give the widths.
  assert.deepEqual(chipsOf(q, false, 400).map((c) => c.weight), [2, 1, 1, 1]);
  const k = queueScale([chips], 400);
  const whole = chips.reduce((n, c) => n + chipWidth(c, k) + 3, 0);
  assert.ok(whole <= 400.01 && whole > 399, `${whole}`);
});

test('a queue too long for its line folds what is on its way and what failed', () => {
  const m = modelOf(Array.from({ length: 12 }, (_, i) => row(i, [1], [3], { state: i < 8 ? 'moving' : 'failed', copied: 10 })), progress({ receivers: [rec(3)] }));
  assert.deepEqual(chipsOf(m.receivers[0].queue, true, 160).map((c) => [c.kind, c.parts.length]), [['moving', 8], ['failed', 4]]);
});

test('squares: one per partition while they fit, then more per square, and no state is lost', () => {
  const part = (state: string) => ({ state }) as never;
  const line = [...Array(10).fill(part('done')), part('failed'), ...Array(3).fill(part('pending'))];
  assert.equal(squarePer([line], 20), 1);
  assert.deepEqual(squareRuns(line, 1).map((r) => [r.state, r.from, r.n]), [['done', 0, 10], ['failed', 10, 1], ['pending', 11, 3]]);
  const per = squarePer([line], 6);
  assert.ok(per > 1);
  assert.ok(squareRuns(line, per).reduce((n, r) => n + r.n, 0) <= 6);
  assert.deepEqual(squareRuns(line, per).map((r) => r.state), ['done', 'failed', 'pending']);
});

test('one partition on its way not read: no total for its ribbon, its receiver or the job', () => {
  const rows = [row(0, [1], [5], { state: 'done' }), row(1, [1], [5], { state: 'moving' })];
  const m = modelOf(rows, progress({ copied: 100, receivers: [rec(5, { done: 1, copied_bytes: 100, total_bytes: 200 })] }));
  assert.deepEqual([m.copied, m.left, m.share, m.pairs[0].copied, m.receivers[0].blind], [null, null, null, null, true]);
  // The server says it for the partitions it does not list.
  const said = modelOf([], progress({ copied: 100, copied_at_least: true, receivers: [rec(5, { copied_at_least: true })] }));
  assert.deepEqual([said.copied, said.left, said.receivers[0].blind], [null, null, true]);
});

test('a cut list of partitions: no ribbon says what is left of it, its count is a minimum', () => {
  const job = { kind: 'placement.move', state: 'running', counts: { moving: 25 } } as never;
  const m = modelOf([row(0, [1], [5], { state: 'moving', copied: 10 })], progress({ receivers: [rec(5)] }), job);
  assert.deepEqual([m.pairs[0].copied, m.pairs[0].atLeast, m.receivers[0].blind], [null, true, false]);
});

test('a line of receivers is ticked only when all it was to get arrived, as the server counts it', () => {
  const still = { moving: 0, done: 1 };
  assert.equal(takerEnd({ state: 'cancelled' }, [rec(1, still), rec(2, { moving: 0 })]), 'cancelled');
  assert.equal(takerEnd({ state: 'done' }, [rec(1, still)]), 'done');
  assert.equal(takerEnd({ state: 'done' }, [rec(1, { moving: 0, failed: 1 })]), 'short');
  // Partitions out of a cut list still wait: the counts of the brokers say so.
  assert.equal(takerEnd({ state: 'running' }, [rec(1, still), rec(2, { moving: 0, pending: 4 })]), 'busy');
});

test('a machine with a silent broker receives no known total', () => {
  const m = modelOf([], progress({ receivers: [rec(1, { host: 'm', rate: 5 }), rec(2, { host: 'm', rate: 5 }), rec(3, { host: 'm' })] }));
  assert.equal(machineRate(m, 'm'), null);
});

test('a cancelled job says cancelled, even where a partition failed', () => {
  assert.equal(takerEnd({ state: 'cancelled' }, [rec(1, { partitions: 4, moving: 0, failed: 1 })]), 'cancelled');
});
