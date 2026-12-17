// Unit tests of the model of the first view of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { brokerFil, fallbackToEstimate, brokerResources, brokerDisk, daysLeftText, diskOver, topicBranches, type BrokerRef } from '../src/lib/brokerFil.ts';
import type { Grid } from '../src/lib/api/flow.ts';
import type { SaturationItem } from '../src/lib/api/home.ts';

type C = (number | null)[];
const grid = (kind: string, suffix: string, byId: Record<number, C>, cols = 3): Grid =>
  ({ kind, from: 100, step: 60, cols, speed: true, rows: Object.entries(byId).map(([i, cells]) => ({ key: `${i}|${suffix}`, cells })) }) as unknown as Grid;
const wr = (byId: Record<number, C>) => grid('broker_metric', 'bytes_in', byId);
const rd = (byId: Record<number, C>) => grid('broker_metric', 'bytes_out', byId);
const bs = (...l: [number, string?][]): BrokerRef[] => l.map(([id, rack]) => ({ id, rack }));

test('with an agent: written, read, moments, mean', () => {
  const f = brokerFil(wr({ 1: [10, 20, null], 2: [30, 40, 50] }), rd({ 1: [1, 2, 3], 2: [3, 4, 5] }), 1, bs([1, 'a'], [2, 'a']), true);
  assert.deepEqual(f.written, [10, 20, null]);
  assert.equal(f.writtenNow, 20);
  assert.deepEqual(f.read, [1, 2, 3]);
  assert.equal(f.readNow, 3);
  assert.equal(f.readState, 'ok');
  assert.equal(f.measured, true);
  assert.deepEqual(f.mean.written, [20, 30, 50]);
  assert.deepEqual(f.mean.read, [2, 3, 4]);
  assert.equal(f.mean.n, 2);
  assert.equal(f.from, 100);
  assert.equal(f.cols, 3);
});

test('without an agent (estimate): same shape, measured false', () => {
  const f = brokerFil(grid('broker_est', 'bytes_in', { 1: [5, 5, 5] }), grid('broker_est', 'bytes_out', { 1: [2, 2, 2] }), 1, bs([1]), false);
  assert.equal(f.measured, false);
  assert.deepEqual(f.written, [5, 5, 5]);
  assert.deepEqual(f.read, [2, 2, 2]);
});

test('read absent for all: unmeasured, mean of the read null', () => {
  const f = brokerFil(wr({ 1: [1, 2, 3], 2: [1, 2, 3] }), rd({ 1: [null, null, null], 2: [null, null, null] }), 1, bs([1], [2]), true);
  assert.equal(f.readState, 'unmeasured');
  assert.deepEqual(f.mean.read, [null, null, null]);
  assert.equal(f.readNow, null);
  assert.equal(brokerFil(wr({ 1: [1, 2, 3] }), rd({}), 1, bs([1]), true).readState, 'unmeasured');
  assert.equal(brokerFil(wr({ 1: [1, 2, 3] }), null, 1, bs([1]), true).readState, 'unmeasured');
});

test('a read at 0 is kept as a zero', () => {
  const f = brokerFil(wr({ 1: [1, 2, 3] }), rd({ 1: [0, 0, 0] }), 1, bs([1]), true);
  assert.equal(f.readState, 'ok');
  assert.deepEqual(f.read, [0, 0, 0]);
  assert.equal(f.readNow, 0);
});

test('the row of the broker is absent (configuration not read): null cells, the others stay', () => {
  const f = brokerFil(wr({ 2: [4, 4, 4] }), rd({ 2: [1, 1, 1] }), 1, bs([1, 'a'], [2, 'a']), true);
  assert.deepEqual(f.written, [null, null, null]);
  assert.equal(f.writtenNow, null);
  assert.equal(f.readState, 'unmeasured');
  assert.deepEqual(f.mean.written, [4, 4, 4]);
  assert.deepEqual(f.rack.rows.map((r) => r.id), [1, 2]);
});

test('a rack of one broker: alone', () => {
  const f = brokerFil(wr({ 1: [1, 2, 3], 2: [9, 9, 9] }), rd({}), 1, bs([1, 'a'], [2, 'b']), true);
  assert.equal(f.rack.alone, true);
  assert.equal(f.rack.scope, 'rack');
  assert.equal(f.rack.name, 'a');
  assert.deepEqual(f.rack.rows.map((r) => r.id), [1]);
  assert.equal(f.rack.max, 3);
});

test('no rack declared: the brokers of the cluster, scope cluster, not alone', () => {
  const f = brokerFil(wr({ 1: [1, 1, 1], 2: [2, 2, 2] }), rd({}), 1, bs([1], [2]), true);
  assert.equal(f.rack.scope, 'cluster');
  assert.equal(f.rack.name, null);
  assert.equal(f.rack.alone, false);
  assert.deepEqual(f.rack.rows.map((r) => r.id), [1, 2]);
});

test('96 brokers in 8 racks of 12: eight lines (own first, then the busiest), rest 4', () => {
  const list: BrokerRef[] = Array.from({ length: 96 }, (_, i) => ({ id: i + 1, rack: `r${i % 8}` }));
  const byId: Record<number, C> = {};
  for (const b of list) byId[b.id] = [b.id, b.id, b.id];
  const f = brokerFil(wr(byId), rd({}), 1, list, true);
  // Rack r0 = ids 1, 9, ..., 89.
  assert.equal(f.rack.rows.length, 8);
  assert.equal(f.rack.rest, 4);
  assert.deepEqual(f.rack.rows.map((r) => r.id), [1, 89, 81, 73, 65, 57, 49, 41]);
  assert.equal(f.rack.rows[0].own, true);
  assert.equal(f.rack.rows.filter((r) => r.own).length, 1);
  assert.equal(f.rack.max, 89);
  assert.equal(f.mean.n, 96);
});

test('a series entirely null: moments null, mean null, scale 0', () => {
  const f = brokerFil(wr({ 1: [null, null, null] }), rd({ 1: [null, null, null] }), 1, bs([1, 'a'], [2, 'a']), true);
  assert.equal(f.writtenNow, null);
  assert.deepEqual(f.mean.written, [null, null, null]);
  assert.equal(f.rack.max, 0);
  assert.equal(f.readState, 'unmeasured');
});

test('partial columns (a stopped broker) do not skew the mean', () => {
  const f = brokerFil(wr({ 1: [10, 10, 10], 2: [null, 30, null], 3: [null, null, null] }), rd({}), 1, bs([1], [2], [3]), true);
  assert.deepEqual(f.mean.written, [10, 20, 10]);
  assert.equal(f.mean.n, 3);
  assert.deepEqual(f.rack.rows.map((r) => r.id), [1, 2, 3]);
});

const lim = { warn: 0.7, bad: 0.85 };
const hostG = (rows: Record<string, C>): Grid =>
  ({ kind: 'host_metric', from: 100, step: 60, cols: 3, speed: false, rows: Object.entries(rows).map(([key, cells]) => ({ key, cells })) }) as unknown as Grid;
const brokG = (rows: Record<string, C>): Grid => ({ ...hostG(rows), kind: 'broker_metric' }) as Grid;
const res = (host: Grid | null, broker: Grid | null, agent = true) => brokerResources({ host, broker, machine: 'm1', id: 4, agent, limits: lim });

test('resources with an agent: six lines, units, tones', () => {
  const r = res(
    hostG({ 'm1|cpu_busy|': [0.17, 0.425, null], 'm1|memory_used_ratio|': [0.5, 0.5, 0.5], 'm1|net_receive_bytes|eth0': [10, 10, 10], 'm1|net_transmit_bytes|eth0': [1, 2, 3] }),
    brokG({ '4|produce_requests': [1, 2, 3], '4|fetch_requests': [1, 2, 3], '4|request_queue_size': [0, 0, 0] }));
  assert.equal(r.state, 'ok');
  assert.deepEqual(r.rows.map((x) => x.id), ['cpu', 'ram', 'net_in', 'net_out', 'requests', 'queue']);
  assert.deepEqual(r.rows.map((x) => x.unit), ['ratio', 'ratio', 'bytes_per_s', 'bytes_per_s', 'per_s', 'count']);
  assert.deepEqual(r.rows.map((x) => x.basis), ['threshold', 'threshold', 'usual', 'usual', 'usual', 'usual']);
  assert.deepEqual(r.rows.map((x) => x.warnLevel), [0.7 / 0.85, 0.7 / 0.85, null, null, null, null]);
  assert.deepEqual(r.rows[0].tone, [0.2, 0.5, null]);
  assert.equal(r.rows[0].now, 0.425);
  assert.deepEqual(r.rows[3].tone, [0.5, 1, 1.5]);
  assert.deepEqual(r.rows[4].cells, [2, 4, 6]);
});

test('resources: two interfaces added, one interface null', () => {
  const r = res(hostG({ 'm1|net_receive_bytes|eth0': [1, null, null], 'm1|net_receive_bytes|eth1': [2, 5, null], 'm1|net_transmit_bytes|eth0': [null, null, null] }), null);
  assert.deepEqual(r.rows[2].cells, [3, 5, null]);
  assert.deepEqual(r.rows[3].cells, [null, null, null]);
  assert.equal(r.rows[3].now, null);
});

test('resources without an agent, and with an agent but no cell', () => {
  assert.deepEqual(res(hostG({ 'm1|cpu_busy|': [1, 1, 1] }), null, false), { state: 'no_agent', rows: [] });
  const e = res(null, null);
  assert.equal(e.state, 'empty');
  assert.equal(e.rows.length, 6);
});

test('resources: a null median gives a null level', () => {
  const r = res(hostG({ 'm1|net_receive_bytes|eth0': [0, 0, 0] }), null);
  assert.deepEqual(r.rows[2].tone, [null, null, null]);
});

const GB = 1e9;
const dg = (cells: C): Grid => ({ kind: 'broker_disk', from: 100, step: 60, cols: 3, speed: false, rows: [{ key: '4', cells }] }) as unknown as Grid;
const item = (o: Partial<SaturationItem> = {}): SaturationItem => ({ scope: 'broker', name: '4', status: 'full_in', days_left: 10, full_at: 5000, per_day: 0.05, target_days: 4, target_at: 4000, ...o });
const disk = (o: Partial<Parameters<typeof brokerDisk>[0]> = {}) => brokerDisk({ disk: dg([100 * GB, 200 * GB, 300 * GB]), id: 4, total: 1000 * GB, threshold: 0.85, item: item(), live: true, now: 1000, ...o });

test('reservoir with a projection', () => {
  const d = disk();
  assert.equal(d.usedNow, 300 * GB);
  assert.equal(d.ratioNow, 0.3);
  assert.equal(d.thresholdBytes, 850 * GB);
  assert.equal(d.projectionState, 'ok');
  assert.deepEqual(d.projection, { perDayBytes: 50 * GB, daysLeft: 10, fullAt: 5000, thresholdAt: 4000 });
});

test('reservoir: unknown capacity, no projection, short history, past date', () => {
  const u = disk({ total: -1 });
  assert.deepEqual([u.total, u.ratioNow, u.thresholdBytes, u.projection, u.projectionState], [null, null, null, null, 'unknown_capacity']);
  assert.equal(disk({ item: null }).projectionState, 'none');
  const s = disk({ item: item({ status: 'insufficient_history' }) });
  assert.deepEqual([s.projection, s.projectionState], [null, 'short']);
  assert.equal(disk({ item: item({ target_at: undefined }) }).projection?.thresholdAt, null);
  const p = disk({ live: false });
  assert.deepEqual([p.projection, p.projectionState, p.usedNow], [null, 'past', 300 * GB]);
});

test('reservoir above the threshold', () => {
  const d = disk({ disk: dg([800 * GB, 900 * GB, 950 * GB]) });
  assert.ok(d.usedNow! > d.thresholdBytes!);
  assert.equal(d.ratioNow, 0.95);
});

test('reservoir with several log directories: the fullest first, the tone is about it, one directory changes nothing', () => {
  const dirs = [{ dir: '/data/a', total: 500 * GB, usable: 400 * GB }, { dir: '/data/b', total: 500 * GB, usable: 50 * GB }, { dir: '/data/c', total: 500 * GB, usable: 0, offline: true }];
  // 300 GB used of 1000 GB in the sum (under the threshold) while /data/b is at 90 %.
  const d = disk({ dirs });
  assert.deepEqual(d.dirs.map((x) => [x.dir, Math.round(x.ratio * 100)]), [['/data/b', 90], ['/data/a', 20]]);
  assert.equal(d.fullest?.dir, '/data/b');
  assert.equal(diskOver(d), true);
  // The slope is that of the fullest directory (5 % a day of its 500 GB), not of the sum.
  assert.equal(d.projection?.perDayBytes, 25 * GB);
  const one = disk({ dirs: [dirs[1]] });
  assert.equal(one.projection?.perDayBytes, 50 * GB);
  assert.deepEqual([one.dirs, one.fullest, diskOver(one)], [[], null, false]);
  assert.equal(disk({ dirs: null }).fullest, null);
});

test('days left: one rounding, never negative', () => {
  assert.deepEqual([3.4, 3.5, 0.2, -1].map(daysLeftText), [3, 4, 0, 0]);
});

test('topicBranches: none, one, six, ties, null rates', () => {
  assert.deepEqual(topicBranches(null), []);
  assert.deepEqual(topicBranches([]), []);
  assert.deepEqual(topicBranches([{ topic: 'a', rate: 5 }]), [{ topic: 'a', rate: 5, count: 1, others: false }]);
  // A topic without rate is not drawn.
  assert.deepEqual(topicBranches([{ topic: 'a', rate: 0 }, { topic: 'b', rate: 2 }]).map((b) => b.topic), ['b']);
  assert.deepEqual(topicBranches([{ topic: 'a', rate: 0 }, { topic: 'b', rate: 0 }]), []);
  const six = ['a', 'b', 'c', 'd', 'e', 'f'].map((topic, i) => ({ topic, rate: 10 - i }));
  const b6 = topicBranches(six);
  assert.equal(b6.length, 6);
  assert.deepEqual(b6.slice(0, 5).map((b) => b.topic), ['a', 'b', 'c', 'd', 'e']);
  assert.deepEqual(b6[5], { topic: '', rate: 5, count: 1, others: true });
  // Five topics and nothing left: no "others".
  assert.equal(topicBranches(six.slice(0, 5)).some((b) => b.others), false);
  // Ties: by name.
  assert.deepEqual(topicBranches([{ topic: 'b', rate: 3 }, { topic: 'a', rate: 3 }]).map((b) => b.topic), ['a', 'b']);
  // Topics the api left out of its list: counted, their rate is what the total says.
  const o = topicBranches(six.slice(0, 5), 100, 7);
  assert.deepEqual(o[5], { topic: '', rate: 100 - (10 + 9 + 8 + 7 + 6), count: 7, others: true });
});

test('with agents, a broker without a measured line takes its estimated one, line by line', () => {
  const m = wr({ 1: [10, 20, 30], 2: [null, null, null] });
  const e = grid('broker_est', 'bytes_in', { 1: [1, 1, 1], 2: [5, 6, 7], 3: [8, 8, 8] });
  const { grid: g, estimated } = fallbackToEstimate(m, e, 'bytes_in');
  assert.deepEqual(estimated.sort(), [2, 3]);
  const f = brokerFil(g, null, 2, bs([1], [2], [3], [4]), true);
  assert.deepEqual(f.written, [5, 6, 7]);
  assert.deepEqual(brokerFil(g, null, 1, bs([1]), true).written, [10, 20, 30]);
  assert.equal(f.mean.n, 4);
  assert.equal(f.mean.valued, 3);
  assert.deepEqual(fallbackToEstimate(m, null, 'bytes_in'), { grid: m, estimated: [] });
  assert.deepEqual(fallbackToEstimate(null, e, 'bytes_in').estimated.sort(), [1, 2, 3]);
});
