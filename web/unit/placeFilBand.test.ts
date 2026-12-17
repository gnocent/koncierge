// Unit tests of the model of the band of a rack and of a machine: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { balanceTile, flowTile, lagTile, loadTile, placeBand, sizeTile, type PlaceBandInput, type PlaceFs, type PlaceResources } from '../src/lib/placeFilBand.ts';
import type { PlaceDisk } from '../src/lib/placeDisk.ts';
import type { PlaceFil } from '../src/lib/placeFil.ts';
import type { MapBroker } from '../src/lib/api/home.ts';

const broker = (id: number, x: Partial<MapBroker> = {}): MapBroker => ({ id, lost: false, leaders: 10, followers: 20, out_of_isr: 0, replicas: 30, disk_total: 100, disk_usable: 50, ...x }) as unknown as MapBroker;
const fil = (x: Partial<PlaceFil> = {}): PlaceFil =>
  ({
    from: 0, step: 60, cols: 3, written: [100, 100, 100], read: [50, 50, 50], replicated: [5, 5, 5], outOfIsr: [0, 0, 0],
    writtenNow: 100, readNow: 50, replicatedNow: 5, outOfIsrNow: 0, readState: 'ok',
    share: { now: 0.3, brokers: 0.3 }, racks: null, standing: null, rows: { mode: 'broker', groups: [], rest: 0, max: 0 }, each: [], ...x,
  }) as unknown as PlaceFil;
const res = (x: Partial<PlaceResources> = {}): PlaceResources => ({ state: 'ok', cpu: 0.4, cpuMax: null, ram: 0.5, netIn: 10, netOut: 20, cpuCells: [0.3, 0.4], ...x });
const disk = (x: Partial<PlaceDisk> = {}): PlaceDisk =>
  ({ cells: [10, 20], usedNow: 20, total: 100, ratioNow: 0.2, thresholdBytes: 80, fullest: { id: 1, ratioNow: 0.2, cells: [10, 20], daysLeft: 30, fullAt: null }, over: false, state: 'ok', ...x }) as PlaceDisk;
const line = (id: number, now: number | null) => ({ id, machine: 'm', cells: [now, now], now });
const eachOf = (nows: (number | null)[]) => nows.map((n, k) => { const { id, cells, now } = line(k + 1, n); return { id, cells, now }; });
const input = (x: Partial<PlaceBandInput> = {}): PlaceBandInput => ({
  scope: 'machine', fil: fil(), members: [broker(1), broker(2)], outOfIsrNow: 0, limits: { warn: 0.7, bad: 0.85 }, resources: res(), disk: disk(), fs: null, threshold: 0.8, ...x,
});

test('load rack: a share above its share of brokers is warn; a balanced one is ok', () => {
  const rack = (now: number) => loadTile(input({ scope: 'rack', fil: fil({ share: { now, brokers: 0.25 } }), resources: res({ cpu: 0.3, cpuMax: 0.6 }) }));
  const hot = rack(0.4);
  assert.deepEqual([hot.tone, hot.share, hot.brokersShare, hot.cpu, hot.cpuMax, hot.leaders, hot.replicas], ['warn', 0.4, 0.25, 0.3, 0.6, 20, 60]);
  assert.equal(rack(0.25).tone, 'ok');
  assert.equal(rack(0.375).tone, 'ok'); // exactly +50 %: not above
});

test('load machine: with an agent, under, at and above the thresholds', () => {
  const at = (cpu: number, ram = 0.1) => loadTile(input({ resources: res({ cpu, ram }) }));
  assert.deepEqual([at(0.5).state, at(0.5).tone, at(0.5).cpu, at(0.5).spark], ['ok', 'ok', 0.5, [0.3, 0.4]]);
  assert.equal(at(0.7).tone, 'warn');
  assert.equal(at(0.5, 0.7).tone, 'warn');
  assert.equal(at(0.85).tone, 'bad');
  assert.equal(at(0.1, 0.9).tone, 'bad');
});

test('load machine: without agent, leaders and replicas, no tone', () => {
  for (const resources of [res({ state: 'no_agent' }), null]) {
    const t = loadTile(input({ resources }));
    assert.deepEqual([t.state, t.tone, t.cpu, t.ram, t.leaders, t.replicas], ['no_agent', '', null, null, 20, 60]);
  }
});

test('flow: read unmeasured; the network of a machine with an agent', () => {
  const t = flowTile(input());
  assert.deepEqual([t.written, t.read, t.readState, t.netIn, t.netOut, t.spark], [100, 50, 'ok', 10, 20, [100, 100, 100]]);
  const u = flowTile(input({ fil: fil({ readNow: null, readState: 'unmeasured' }), resources: res({ state: 'no_agent' }) }));
  assert.deepEqual([u.read, u.readState, u.netIn, u.netOut], [null, 'unmeasured', null, null]);
  assert.equal(flowTile(input({ scope: 'rack' })).netIn, null);
});

test('lag: none, now, only in the window, no history', () => {
  const none = lagTile(input());
  assert.deepEqual([none.tone, none.state, none.windowMax, none.replicated], ['', 'ok', 0, 5]);
  assert.deepEqual([lagTile(input({ outOfIsrNow: 1, fil: fil({ outOfIsr: [0, 0, 1] }) })).tone, lagTile(input({ outOfIsrNow: 1 })).outOfIsr], ['warn', 1]);
  assert.equal(lagTile(input({ fil: fil({ outOfIsr: [0, 2, 0] }) })).tone, 'warn');
  const h = lagTile(input({ fil: fil({ outOfIsr: [] }) }));
  assert.deepEqual([h.state, h.windowMax, h.spark, h.tone], ['no_history', null, null, '']);
});

test('size: by the disk of the brokers, ok, under 7 days, over', () => {
  const ok = sizeTile(input());
  assert.deepEqual([ok.source, ok.tone, ok.usedNow, ok.total, ok.ratioNow, ok.daysLeft, ok.spark], ['disk', '', 20, 100, 0.2, 30, [10, 20]]);
  const near = (d: number) => sizeTile(input({ disk: disk({ fullest: { id: 1, ratioNow: 0.2, cells: [], daysLeft: d, fullAt: null } }) })).tone;
  assert.deepEqual([near(6.9), near(7)], ['warn', '']);
  assert.equal(sizeTile(input({ disk: disk({ over: true }) })).tone, 'bad');
  assert.equal(sizeTile(input({ disk: null })).source, 'none');
});

test('size: the file system of a machine wins; unknown capacity', () => {
  const fs = (x: Partial<PlaceFs> = {}): PlaceFs => ({ mount: '/data', usedRatio: 0.5, cells: [0.4, 0.5], daysLeft: 20, fullAt: null, ...x });
  const a = sizeTile(input({ fs: fs(), disk: disk({ over: true }) }));
  assert.deepEqual([a.source, a.tone, a.ratioNow, a.spark], ['fs', '', 0.5, [0.4, 0.5]]);
  // The tile names what it measures: the mount, or the fullest broker.
  assert.deepEqual([a.mount, a.fullest], ['/data', null]);
  assert.deepEqual([sizeTile(input()).mount, sizeTile(input()).fullest], [null, 1]);
  assert.equal(sizeTile(input({ fs: fs({ usedRatio: 0.8 }) })).tone, 'bad');
  assert.equal(sizeTile(input({ fs: fs({ daysLeft: 3 }) })).tone, 'warn');
  const u = sizeTile(input({ disk: disk({ total: null, ratioNow: null, thresholdBytes: null, fullest: null, state: 'unknown_capacity' }) }));
  assert.deepEqual([u.total, u.ratioNow, u.usedNow, u.tone], [null, null, 20, '']);
});

test('balance: one broker far above, a broker that receives nothing, even split', () => {
  const t = (nows: (number | null)[], total = 100, x: Partial<PlaceBandInput> = {}) => balanceTile(input({ members: nows.map((_, k) => broker(k + 1)), fil: fil({ writtenNow: total, each: eachOf(nows) }), ...x }));
  const hot = t([70, 10, 10, 10]);
  assert.deepEqual([hot.state, hot.tone, hot.worst?.id, Math.round((hot.worst?.gap ?? 0) * 10)], ['ok', 'warn', 1, 18]);
  // What an even split would give each of the four brokers, whatever the share of the worst one (a broker at zero included).
  assert.equal(hot.worst?.expected, 0.25);
  assert.equal(t([0, 40, 30, 30]).worst?.expected, 0.25);
  const cold = t([34, 33, 33, 0]);
  assert.deepEqual([cold.tone, cold.worst?.id, cold.worst?.gap], ['warn', 4, -1]);
  const even = t([25, 25, 25, 25]);
  assert.deepEqual([even.tone, even.worst?.gap], ['ok', 0]);
  assert.equal(t([37, 21, 21, 21]).tone, 'ok'); // +48 %: below the threshold
});

test('balance: alone, no flow, lost broker set aside, place gap', () => {
  assert.deepEqual([balanceTile(input({ members: [broker(1)] })).state, balanceTile(input({ members: [broker(1)] })).tone], ['alone', '']);
  const nul = balanceTile(input({ fil: fil({ writtenNow: 0 }) }));
  assert.deepEqual([nul.state, nul.tone, nul.worst], ['no_mean', '', null]);
  const lost = balanceTile(input({ members: [broker(1), broker(2), broker(3, { lost: true })], fil: fil({ writtenNow: 100, each: eachOf([50, 50, 0]) }) }));
  assert.deepEqual([lost.tone, lost.worst?.gap], ['ok', 0]);
  const p = (gap: number) => balanceTile(input({ fil: fil({ writtenNow: 100, each: eachOf([50, 50]), standing: { share: 0.5, expected: 0.25, gap } }) }));
  assert.deepEqual([p(0.5).tone, p(0.51).tone, p(2).tone, p(2).place?.gap], ['ok', 'warn', 'warn', 2]);
});

test('placeBand assembles the five tiles', () => {
  const b = placeBand(input());
  assert.deepEqual([b.load.key, b.flow.key, b.lag.key, b.size.key, b.balance.key], ['load', 'flow', 'lag', 'size', 'balance']);
});

test('balance: the brokers not shown as lines count too (a large rack shown machine by machine)', () => {
  // No line carries a broker id (machine mode), and the silent broker is the one the thread folds away.
  const nows = [20, 20, 20, 20, 20, 0];
  const b = balanceTile(input({ scope: 'rack', members: nows.map((_, k) => broker(k + 1)), fil: fil({ writtenNow: 100, rows: { mode: 'machine', groups: [], rest: 2, max: 0 }, each: eachOf(nows) }) }));
  assert.deepEqual([b.state, b.tone, b.worst?.id, b.worst?.gap], ['ok', 'warn', 6, -1]);
});
