// Unit tests of the model of the Description of a rack and of a machine: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { diskRows, lossModel, machineRows } from '../src/lib/placeDesc.ts';
import type { ExposedTopic, Exposure, MapBroker, MapMachine } from '../src/lib/api/home.ts';

const broker = (id: number, x: Partial<MapBroker> = {}): MapBroker => ({ id, lost: false, disk_total: 100, disk_usable: 40, ...x }) as unknown as MapBroker;
const machine = (name: string, brokers: MapBroker[], lost = false): MapMachine => ({ name, lost, brokers });
const topic = (name: string, x: Partial<ExposedTopic> = {}): ExposedTopic => ({ name, partitions: 10, offline: 0, under_min_isr: 0, under_replicated: 0, ...x });
const expo = (x: Partial<Exposure> = {}): Exposure => ({ scope: 'rack', name: 'r1', brokers: [1], offline: 0, under_min_isr: 0, under_replicated: 0, leaders_moved: 0, topics: [], topics_total: 0, ...x }) as unknown as Exposure;
const tile = (m: ReturnType<typeof lossModel>, key: string) => m.tiles.find((t) => t.key === key)!;

test('loss: nothing lost gives no tone and no block', () => {
  const m = lossModel(expo(), 0);
  assert.deepEqual(m.tiles.map((t) => [t.key, t.value, t.tone]), [['leaders', 0, ''], ['minIsr', 0, ''], ['offline', 0, ''], ['groups', 0, '']]);
  assert.deepEqual([m.blocks.length, m.rest], [0, 0]);
});

test('loss: not read is null, never 0', () => {
  const m = lossModel(null, null);
  assert.ok(m.tiles.every((t) => t.value === null && t.tone === ''));
  assert.deepEqual([m.blocks, m.rest], [[], 0]);
});

test('loss: tones by tile', () => {
  const m = lossModel(expo({ leaders_moved: 5, under_min_isr: 2 }), 3);
  assert.deepEqual([tile(m, 'leaders').tone, tile(m, 'minIsr').tone, tile(m, 'offline').tone, tile(m, 'groups').tone], ['warn', 'bad', '', 'warn']);
  assert.equal(tile(lossModel(expo({ offline: 1 }), null), 'offline').tone, 'bad');
});

test('loss: topics, touched is the largest count and the share is under the min ISR', () => {
  const m = lossModel(expo({ topics: [topic('a', { under_min_isr: 2, under_replicated: 4 }), topic('b', { offline: 3, under_min_isr: 3 }), topic('c')], topics_total: 3 }), 0);
  assert.deepEqual(m.blocks, [{ name: 'a', touched: 4, minIsrShare: 0.5 }, { name: 'b', touched: 3, minIsrShare: 1 }, { name: 'c', touched: 0, minIsrShare: 0 }]);
  assert.equal(m.rest, 0);
});

test('loss: 120 topics touched, 100 drawn, 20 left', () => {
  const topics = Array.from({ length: 100 }, (_, k) => topic(`t${k}`, { under_replicated: 1 }));
  const m = lossModel(expo({ topics, topics_total: 120 }), 0);
  assert.deepEqual([m.blocks.length, m.rest], [100, 20]);
  assert.equal(lossModel(expo({ topics: null, topics_total: 4 }), 0).rest, 4);
});

test('machines: a lost one, one without agent, one of unknown capacity', () => {
  const r = machineRows({
    machines: [machine('m1', [broker(1), broker(2, { disk_usable: 60 })]), machine('m2', [broker(3, { lost: true })], true), machine('m3', [broker(4, { disk_total: -1 })]), machine('m4', [broker(5)])],
    perMachine: { m1: { cpu: 0.4, ram: 0.5 }, m2: { cpu: null, ram: null } },
  });
  assert.deepEqual(r.rows.map((x) => [x.name, x.lost, x.cpu, x.ram, x.disk]), [['m1', false, 0.4, 0.5, 0.5], ['m2', true, null, null, null], ['m3', false, null, null, null], ['m4', false, null, null, 0.6]]);
  assert.equal(r.rest, 0);
});

test('machines: a lost broker is left out of the disk sum', () => {
  const r = machineRows({ machines: [machine('m1', [broker(1), broker(2, { lost: true, disk_total: -1 })])], perMachine: {} });
  assert.equal(r.rows[0].disk, 0.6);
});

test('machines: 12 machines give 8 rows and 4 others', () => {
  const machines = Array.from({ length: 12 }, (_, k) => machine(`m${k}`, [broker(k)]));
  const r = machineRows({ machines, perMachine: {} });
  assert.deepEqual([r.rows.length, r.rest], [8, 4]);
  assert.deepEqual([machineRows({ machines, perMachine: {}, maxRows: 12 }).rows.length, machineRows({ machines, perMachine: {}, maxRows: 12 }).rest], [12, 0]);
});

test('disks: an agent, four file systems with and without capacity', () => {
  const cells = [] as unknown as never;
  const d = diskRows({
    fs: { mount: '/data', usedRatio: 0.9, cells, daysLeft: 64, fullAt: 123, capacity: 2000 },
    fsOthers: [{ mount: '/b', usedRatio: 0.2 }, { mount: '/a', usedRatio: 0.2, capacity: 500 }, { mount: '/c', usedRatio: null }],
    brokers: [broker(1)],
    threshold: 0.85,
  });
  assert.equal(d.source, 'agent');
  assert.deepEqual(d.rows.map((r) => [r.mount, r.used, r.capacity, r.fullest, r.over, r.daysLeft]), [['/data', 0.9, 2000, true, true, 64], ['/a', 0.2, 500, false, false, null], ['/b', 0.2, null, false, false, null], ['/c', null, null, false, false, null]]);
});

test('disks: at the threshold is over', () => {
  const d = diskRows({ fs: { mount: '/d', usedRatio: 0.85, cells: [] as never, daysLeft: null, fullAt: null }, fsOthers: [], brokers: [], threshold: 0.85 });
  assert.equal(d.rows[0].over, true);
});

test('disks: no agent, one row per broker in the order of the map', () => {
  const d = diskRows({ fs: null, fsOthers: [], brokers: [broker(7, { disk_usable: 10 }), broker(3, { disk_total: -1 })], threshold: 0.85 });
  assert.equal(d.source, 'brokers');
  assert.deepEqual(d.rows.map((r) => [r.brokerId, r.mount, r.used, r.capacity, r.over]), [[7, null, 0.9, 100, true], [3, null, null, null, false]]);
});
