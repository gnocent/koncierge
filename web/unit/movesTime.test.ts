import test from 'node:test';
import assert from 'node:assert/strict';
import { pictureOf, spread } from '../src/pages/moves/time.ts';

const receiver = (broker: number, extra: Record<string, unknown> = {}) => ({ broker, host: `h${Math.ceil(broker / 4)}`, rack: broker % 2 ? 'a' : 'b', partitions: 2, moving: 1, pending: 0, done: 1, failed: 0, total_bytes: 100, copied_bytes: 40, fresh: false, lost: false, rate: 1, end_ms: 5000 + broker, ...extra });
const progress = (ids: number[], extra: Record<string, unknown> = {}) => ({
  bytes_known: true,
  to_copy: 100 * ids.length,
  copied: 40 * ids.length,
  samples: [{ at: 1000, copied: 20 * ids.length, receivers: ids.length }, { at: 2000, copied: 40 * ids.length, receivers: ids.length }],
  series: { at: [1000, 2000], brokers: Object.fromEntries(ids.map((i) => [i, [20, 40]])) },
  receivers: ids.map((i) => receiver(i)),
  eta: { state: 'running', end_ms: 6000, end_low_ms: 5500, end_high_ms: 7000 },
  ...extra,
});
const job = { state: 'running' as const, created: 0, rate: 1000 };
const of = (p: object, j: object = job, silent = false) => pictureOf({ ...job, ...j } as never, p as never, silent)!;
const range = (n: number) => Array.from({ length: n }, (_, i) => i + 1);

test('a layer for each broker, a machine beyond ten, a rack beyond forty with the slow machine apart', () => {
  assert.equal(of(progress(range(3))).layers.length, 3);
  assert.equal(of(progress(range(12))).unit, 'machine');
  assert.deepEqual(of(progress(range(12))).layers.map((l) => l.name).sort(), ['h1', 'h2', 'h3']);
  const racks = of(progress(range(48), { slow_host: { host: 'h2', brokers: [5, 6, 7, 8], rate: 1 } }));
  assert.deepEqual(racks.layers.map((l) => `${l.name}${l.others ? '*' : ''}`).sort(), ['a*', 'b', 'h2']);
});

test('the estimate goes from the last reading to the end of each receiver, at its total', () => {
  const p = of(progress([1, 2]));
  assert.deepEqual(p.past, [0, 1000, 2000]);
  assert.deepEqual(p.next, [2000, 5001, 5002, 6000]);
  assert.equal(p.why, null);
  const one = p.layers.find((l) => l.name === '1')!;
  assert.deepEqual(one.past, [0, 20, 40]);
  assert.deepEqual(one.next, [40, 100, 100, 100]);
  assert.deepEqual(p.range, { low: 5500, high: 7000 });
  assert.equal(p.full, 2000 + (120 / 2000) * 1000);
});

test('nothing is estimated when it cannot be said, and the reason is', () => {
  const none = (p: object, j: object = job, silent = false) => [of(p, j, silent).why, of(p, j, silent).next.length];
  assert.deepEqual(none(progress([1], { eta: { state: 'measuring' } })), ['measuring', 0]);
  assert.deepEqual(none(progress([1]), { state: 'paused' }), ['paused', 0]);
  assert.deepEqual(none(progress([1], { eta: { state: 'stalled' } })), ['stalled', 0]);
  assert.deepEqual(none(progress([1]), job, true), ['silent', 0]);
  assert.deepEqual(none(progress([1, 2], { receivers: [receiver(1), receiver(2, { end_ms: undefined })] })), ['partial', 0]);
});

test('without series the layer is the total of the readings; without sizes there is no picture', () => {
  const p = of(progress([1, 2], { series: undefined }));
  assert.equal(p.noSeries, true);
  assert.deepEqual(p.layers.map((l) => l.unit), ['total']);
  assert.deepEqual(p.layers[0].past, [0, 40, 80]);
  assert.equal(pictureOf(job as never, progress([1], { bytes_known: false }) as never, false), null);
});

test('a receiver that is done says when its last byte was read', () => {
  const p = of(progress([1], { receivers: [receiver(1, { moving: 0, copied_bytes: 40, ended_ms: 2000 })] }));
  assert.equal(p.layers[0].done, true);
  assert.equal(p.layers[0].end, 2000);
});

test('a job that is over counts what was to be copied, the cancelled and the failed with it', () => {
  const done = receiver(1, { moving: 0, done: 1, total_bytes: 40 });
  const p = of(progress([1], { to_copy: 40, copied: 40, receivers: [done] }), { state: 'cancelled', bytes: { done: 40, cancelled: 60 } });
  assert.equal(p.total, 100);
  assert.equal(of(progress([1], { series: undefined, to_copy: 40, copied: 40 }), { state: 'cancelled', bytes: { cancelled: 60 } }).layers[0].total, 100);
});

test('a job being cancelled says no end, even before the estimate says paused', () => {
  for (const eta of [{ state: 'running', end_ms: 6000 }, { state: 'paused' }]) {
    const p = of(progress([1], { eta }), { state: 'cancelling' });
    assert.deepEqual([p.why, p.next.length, p.end], ['cancelling', 0, null]);
  }
});

test('a silent receiver is named, and sizes no longer read are not a copy that stands still', () => {
  const muted = of(progress([1, 2], { eta: { state: 'partial', muted: [2] } }));
  assert.deepEqual([muted.why, muted.muted, muted.next.length], ['muted', [2], 0]);
  const blind = of(progress([1], { eta: { state: 'interrupted', sizes_at: 1500 } }));
  assert.deepEqual([blind.why, blind.sizesAt, blind.next.length], ['interrupted', 1500, 0]);
});

test('a receiver all of whose partitions failed or were cancelled is not said done at the launch', () => {
  const nothing = { moving: 0, done: 0, copied_bytes: 0, total_bytes: 0 };
  const layer = (r: object, j: object = job) => of(progress([1], { series: { at: [1000, 2000], brokers: { 1: [0, 0] } }, receivers: [receiver(1, { ...nothing, ...r })] }), j).layers[0];
  const failed = layer({ failed: 2 });
  assert.deepEqual([failed.failed, failed.cancelled, failed.end], [true, false, null]);
  const cancelled = layer({}, { state: 'cancelled' });
  assert.deepEqual([cancelled.failed, cancelled.cancelled, cancelled.end], [false, true, null]);
  assert.equal(layer({ done: 2 }).end, null);
});

test('a copy that is not all read is a minimum, of the job and of the receiver', () => {
  assert.equal(of(progress([1])).atLeast, false);
  assert.equal(of(progress([1], { copied_at_least: true })).atLeast, true);
  const p = of(progress([1, 2], { receivers: [receiver(1), receiver(2, { copied_at_least: true })] }));
  assert.equal(p.atLeast, true);
  assert.deepEqual(p.layers.map((l) => [l.name, l.atLeast]).sort(), [['1', false], ['2', true]]);
});

test('the labels never lie one on the other and stay inside', () => {
  const at = spread([100, 101, 102, 300], 10, 310, 30).sort((a, b) => a - b);
  at.slice(1).forEach((v, i) => assert.ok(v - at[i] >= 30));
  assert.ok(at[0] >= 10 && at[3] <= 310);
});
