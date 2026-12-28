import assert from 'node:assert/strict';
import test from 'node:test';
import type { Distribution, PartitioningView } from '../src/lib/api/topics.ts';
import { faultyCount, heaviestRows, overShares, sharePercent, splitAlone, splitCause, splitLines, splitRest, widestGap } from '../src/pages/topics/split.ts';

const thresholds = { under_rate: 5_000_000, under_disk_share: 10, over_rate: 1024, over_factor: 2, target_rate: 2_500_000 };
const header = { judged: 3, under: 1, over: 0, fine: 2, unknown: 0, concentrated: 0, rule_broken: 0, rule_broken_topics: 0, brokers: 3, thresholds };
const axis = (key: string, values: number[]) => ({ key, values: values.map((value, i) => ({ id: String(i), value })), reference: 0, reference_kind: 'median', level: 'ok' });
const dist = (size: number[]) =>
  ({ topic: 'a', partitions: size.length, concentrated: false, rule_broken: [], axes: [axis('size', size), axis('produced', [30, 30, 20, 20]), axis('produced_bytes', [400, 300, 100, 100]), axis('replicas_by_broker', [4, 4, 0])] }) as unknown as Distribution;
const view = (over: object) => ({ header, under: [{ topic: 'a', partitions: 4, ...over }], over: [] }) as unknown as PartitioningView;

test('a partition over the share of a disk is drawn against the limit', () => {
  const m = splitAlone({ view: view({ reasons: [{ kind: 'size', partition: 0, value: 12, threshold: 10 }], no_proposal: 'enough' }), dist: dist([1200, 100, 100, 100]), members: 2 })!;
  assert.equal(m.measure, 'share');
  assert.equal(m.limit, 10);
  assert.deepEqual(m.values, [12, 1, 1, 1]);
  assert.deepEqual(m.hot, [0]);
  assert.equal(m.times, 12);
  assert.equal(m.shares?.size, 0.8);
  assert.equal(m.shares?.produced, 0.3);
  assert.equal(m.brokers, 2);
  assert.deepEqual(m.checks.map((c) => [c.id, c.ok]), [['size', false], ['rate', true], ['members', true], ['racks', true]]);
  assert.equal(m.checks[0].value, 12);
});

test('without a disk reason the share of a disk is not known: no limit, the size in bytes', () => {
  const m = splitAlone({ view: view({ reasons: [{ kind: 'consumers', group: 'g', value: 4, threshold: 4 }], proposal: { kind: 'add', partitions: 8, terms: [] }, largest_disk_share: 3 }), dist: dist([1200, 100, 100, 100]), members: 4 })!;
  assert.equal(m.measure, 'bytes');
  assert.equal(m.limit, null);
  assert.deepEqual(m.hot, []);
  assert.equal(m.proposed, 8);
  assert.equal(m.shares, null);
  assert.deepEqual(m.checks.map((c) => c.ok), [true, true, false, true]);
});

test('members not read are not a passed criterion', () => {
  const m = splitAlone({ view: view({ reasons: [] }), dist: dist([1, 1, 1, 1]), members: undefined })!;
  assert.equal(m.checks[2].ok, null);
});

test('no group reading is not a passed ceiling', () => {
  const m = splitAlone({ view: view({ reasons: [] }), dist: dist([1, 1, 1, 1]), members: 0 })!;
  assert.deepEqual([m.checks[2].ok, m.checks[2].value], [null, 0]);
});

test('the size criterion is a share of a disk on both sides, grey when the share is not known', () => {
  const known = splitAlone({ view: view({ reasons: [], largest_disk_share: 3.5 }), dist: dist([1200, 100, 100, 100]), members: 1 })!;
  assert.deepEqual([known.checks[0].ok, known.checks[0].value], [true, 3.5]);
  const unknown = splitAlone({ view: view({ reasons: [] }), dist: dist([1200, 100, 100, 100]), members: 1 })!;
  assert.deepEqual([unknown.checks[0].ok, unknown.checks[0].value], [null, null]);
});

test('one topic only is told at length', () => {
  assert.equal(faultyCount({ under: 1, over: 0 }), 1);
  assert.equal(splitAlone({ view: { header, under: [], over: [] } as unknown as PartitioningView, dist: null, members: 0 }), null);
});

const many = {
  header: { ...header, under: 3, over: 0 },
  under: [
    { topic: 'x.a.1', partitions: 2, reasons: [{ kind: 'consumers', group: 'g', value: 2, threshold: 2 }], proposal: { kind: 'add', partitions: 12, terms: [] } },
    { topic: 'x.b.1', partitions: 4, reasons: [{ kind: 'size', partition: 0, value: 20, threshold: 10 }], no_proposal: 'enough' },
  ],
  over: [],
  lists: { under: { families: [{ family: 'x.a', topics: 2 }, { family: 'x.b', topics: 1 }], cause: { kind: 'consumers', group: 'g', topics: 3 } } },
} as unknown as PartitioningView;

test('several topics: a line each, the greatest excess first, the rest counted by family', () => {
  const lines = splitLines(many, () => 1);
  assert.deepEqual(lines.map((l) => [l.topic, l.proposed, l.none]), [['x.b.1', null, 'enough'], ['x.a.1', 12, null]]);
  assert.equal(splitCause(many), 'g');
  assert.deepEqual(splitRest(many, [{ family: 'x.b' }, { family: 'x.a' }]), { total: 1, families: [{ family: 'a', topics: 1 }] });
});

test('the heaviest partitions are one list, a figure not named stays unknown', () => {
  const p = (partition: number, value: number) => ({ topic: 'a', partition, value, leader: 1 });
  const rows = heaviestRows({ size: [p(0, 10)], produced: [p(1, 5), p(0, 3)], read: null });
  assert.deepEqual(rows.map((r) => [r.partition, r.size, r.produced, r.read]), [[0, 10, 3, undefined], [1, undefined, 5, undefined]]);
});

test('an over partitioned topic keeps its shares, and the whole list says the total', () => {
  const v = { header, under: [], over: [{ topic: 'o', partitions: 240, reasons: [{ kind: 'over', value: 240, threshold: 24 }], shares: { replicas: 0.12, writes: 0.004 } }, { topic: 'p', partitions: 100, reasons: [{ kind: 'over', value: 100, threshold: 24 }] }], lists: { over: { families: [], shares: { replicas: 0.31, writes: 0.004 } } } } as unknown as PartitioningView;
  const [a, b] = splitLines(v, () => undefined);
  assert.deepEqual(a.shares, { replicas: 0.12, writes: 0.004 });
  assert.equal(b.shares, null);
  assert.deepEqual(overShares(v), { replicas: 0.31, writes: 0.004 });
  assert.equal(overShares({ ...v, lists: undefined } as unknown as PartitioningView), null);
});

test('a part of a percent is said with one decimal, under a tenth as less', () => {
  assert.deepEqual(sharePercent(0.12), { less: false, v: 12 });
  assert.deepEqual(sharePercent(0.004), { less: false, v: 0.4 });
  assert.deepEqual(sharePercent(0.00049), { less: true, v: 0.1 });
  assert.deepEqual(sharePercent(0.314), { less: false, v: 31 });
  assert.deepEqual(sharePercent(0.0456), { less: false, v: 4.6 });
});

test('what is said of the hot partitions takes the widest run of the others', () => {
  assert.deepEqual(widestGap([0, 1], 48), { from: 2, to: 48 });
  assert.deepEqual(widestGap([47], 48), { from: 0, to: 47 });
  assert.deepEqual(widestGap([3, 40], 48), { from: 4, to: 40 });
  assert.deepEqual(widestGap([0, 1], 2), { from: 0, to: 0 });
});
