// Unit tests of the model of the band of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { brokerBand, BALANCE_BAD, BALANCE_WARN, type BrokerBandInput } from '../src/lib/brokerFilBand.ts';
import type { BrokerDisk, BrokerFil, BrokerResources } from '../src/lib/brokerFil.ts';
import type { Grid } from '../src/lib/api/flow.ts';

const grid = (key: string, cells: (number | null)[]): Grid => ({ kind: 'x', from: 0, step: 60, cols: cells.length, speed: false, rows: [{ key, cells }] }) as unknown as Grid;
const fil = (x: Partial<BrokerFil> = {}): BrokerFil =>
  ({ from: 0, step: 60, cols: 3, measured: true, written: [100, 100, 100], read: [50, 50, 50], writtenNow: 100, readNow: 50, readState: 'ok', mean: { written: [100, 100, 100], read: [50, 50, 50], n: 3 }, ...x }) as unknown as BrokerFil;
const res = (cpu: number | null, ram: number | null, toneCpu = 0.2, state: BrokerResources['state'] = 'ok'): BrokerResources => ({
  state,
  rows: [
    { id: 'cpu', unit: 'ratio', cells: [0.1, cpu], now: cpu, tone: [0.1, cpu === null ? null : toneCpu], basis: 'threshold', warnLevel: 0.7 / 0.85 },
    { id: 'ram', unit: 'ratio', cells: [0.3, ram], now: ram, tone: [0.3, ram === null ? null : 0.3], basis: 'threshold', warnLevel: 0.7 / 0.85 },
  ],
});
const disk = (x: Partial<BrokerDisk> = {}): BrokerDisk =>
  ({ at: 0, cells: [10, 20], usedNow: 20, total: 100, ratioNow: 0.2, thresholdBytes: 80, projection: { perDayBytes: 5, daysLeft: 30, fullAt: null, thresholdAt: null }, projectionState: 'ok', ...x }) as BrokerDisk;
const input = (x: Partial<BrokerBandInput> = {}): BrokerBandInput => ({
  id: 1, fil: fil(), resources: res(0.4, 0.5), disk: disk(),
  broker: { leaders: 10, followers: 20, replicas: 30, out_of_isr: 0, stopped: false },
  machine: 'kafka-a', means: { leaders: 10, written: 100, read: 50 },
  leadersGrid: grid('1', [9, 10]), outOfIsrGrid: grid('1', [0, 0]), brokers: 3, ...x,
});

test('load: with an agent, cpu, ram, machine, spark = cpu', () => {
  const t = brokerBand(input()).load;
  assert.deepEqual([t.state, t.cpu, t.ram, t.machine, t.tone], ['ok', 0.4, 0.5, 'kafka-a', 'ok']);
  assert.deepEqual(t.spark, [0.1, 0.4]);
  assert.equal(brokerBand(input({ resources: res(0.9, 0.5, 1.2) })).load.tone, 'bad');
  assert.equal(brokerBand(input({ resources: res(0.75, 0.5, 0.75 / 0.85) })).load.tone, 'warn');
  // A CPU at 65 % is below the warn threshold of the health pane (70 %): no alert.
  assert.equal(brokerBand(input({ resources: res(0.65, 0.5, 0.65 / 0.85) })).load.tone, 'ok');
});

test('load: without agent or with a mute one, leaders and replicas', () => {
  for (const resources of [null, { state: 'no_agent', rows: [] } as BrokerResources, res(null, null, 0, 'empty')]) {
    const t = brokerBand(input({ resources })).load;
    assert.deepEqual([t.state, t.cpu, t.ram, t.leaders, t.replicas, t.spark], ['no_agent', null, null, 10, 30, [9, 10]]);
  }
  assert.equal(brokerBand(input({ resources: res(null, null, 0, 'empty'), machine: null })).load.machine, null);
});

test('flow: written and read of the moment; read unmeasured', () => {
  const t = brokerBand(input()).flow;
  assert.deepEqual([t.written, t.read, t.measured, t.readState, t.spark], [100, 50, true, 'ok', [100, 100, 100]]);
  const u = brokerBand(input({ fil: fil({ readNow: null, readState: 'unmeasured', measured: false }) })).flow;
  assert.deepEqual([u.read, u.readState, u.measured], [null, 'unmeasured', false]);
  assert.equal(brokerBand(input({ fil: null })).flow.written, null);
});

test('flow: a stopped broker says a dash for its flow of the moment, never a zero; its curve stays', () => {
  const t = brokerBand(input({ broker: { leaders: 0, followers: 0, replicas: 30, out_of_isr: 30, stopped: true }, fil: fil({ writtenNow: 0, readNow: 0 }) })).flow;
  assert.deepEqual([t.written, t.read, t.spark], [null, null, [100, 100, 100]]);
});

test('lag: stopped broker, everything out of ISR (the tone of its figure: warn)', () => {
  const t = brokerBand(input({ broker: { leaders: 0, followers: 0, replicas: 30, out_of_isr: 30, stopped: true }, outOfIsrGrid: grid('1', [0, 30]) })).lag;
  assert.deepEqual([t.tone, t.outOfIsr, t.replicas, t.stopped, t.windowMax], ['warn', 30, 30, true, 30]);
});

test('lag: out of ISR in the past but not now is warn; none is quiet; no series', () => {
  assert.equal(brokerBand(input({ outOfIsrGrid: grid('1', [0, 4, 0]) })).lag.tone, 'warn');
  assert.equal(brokerBand(input()).lag.tone, '');
  for (const g of [null, grid('1', [])]) {
    const t = brokerBand(input({ outOfIsrGrid: g })).lag;
    assert.deepEqual([t.state, t.windowMax, t.spark, t.tone], ['no_history', null, null, '']);
  }
});

test('size: ok, over the threshold, projection under 7 days', () => {
  assert.deepEqual([brokerBand(input()).size.tone, brokerBand(input()).size.spark], ['', [10, 20]]);
  assert.equal(brokerBand(input({ disk: disk({ usedNow: 90 }) })).size.tone, 'bad');
  const soon = disk({ projection: { perDayBytes: 5, daysLeft: 3, fullAt: null, thresholdAt: null } });
  assert.equal(brokerBand(input({ disk: soon })).size.tone, 'warn');
});

test('size: unknown capacity, no projection, no disk', () => {
  const t = brokerBand(input({ disk: disk({ total: null, ratioNow: null, thresholdBytes: null, projection: null, projectionState: 'unknown_capacity' }) })).size;
  assert.deepEqual([t.total, t.ratioNow, t.projectionState, t.tone], [null, null, 'unknown_capacity', '']);
  assert.equal(brokerBand(input({ disk: disk({ projection: null, projectionState: 'none' }) })).size.projectionState, 'none');
  const n = brokerBand(input({ disk: null })).size;
  assert.deepEqual([n.projectionState, n.usedNow, n.spark], ['no_disk', null, null]);
});

test('balance: balanced, warn, bad, worst gap and signed gaps', () => {
  const ok = brokerBand(input()).balance;
  assert.deepEqual([ok.state, ok.tone, ok.gaps, ok.spark], ['ok', 'ok', { leaders: 0, written: 0, read: 0 }, [1, 1, 1]]);
  const warn = brokerBand(input({ broker: { leaders: 16, followers: 0, replicas: 30, out_of_isr: 0, stopped: false } })).balance;
  assert.deepEqual([warn.tone, warn.worst], ['warn', { what: 'leaders', ratio: 0.6 }]);
  const bad = brokerBand(input({ fil: fil({ writtenNow: 250 }) })).balance;
  assert.deepEqual([bad.tone, bad.worst?.what, bad.worst?.ratio], ['bad', 'written', 1.5]);
  const low = brokerBand(input({ fil: fil({ readNow: 0 }) })).balance;
  assert.deepEqual([low.worst, low.tone], [{ what: 'read', ratio: -1 }, 'warn']);
  assert.ok(BALANCE_WARN < BALANCE_BAD);
});

test('balance: absent or null mean sets a quantity aside; unmeasured read too; alone', () => {
  const b = brokerBand(input({ means: { leaders: null, written: 0, read: 50 }, fil: fil({ readNow: 100 }) })).balance;
  assert.deepEqual([b.gaps.leaders, b.gaps.written, b.gaps.read, b.worst?.what], [null, null, 1, 'read']);
  const none = brokerBand(input({ means: { leaders: null, written: null, read: null } })).balance;
  assert.deepEqual([none.state, none.worst, none.tone], ['no_mean', null, '']);
  const u = brokerBand(input({ fil: fil({ readNow: null, readState: 'unmeasured' }) })).balance;
  assert.equal(u.gaps.read, null);
  const alone = brokerBand(input({ brokers: 1 })).balance;
  assert.deepEqual([alone.state, alone.worst, alone.gaps, alone.tone], ['alone', null, { leaders: null, written: null, read: null }, '']);
});

test('empty or null series do not break the band', () => {
  const b = brokerBand(input({ fil: null, resources: null, disk: null, leadersGrid: null, outOfIsrGrid: null }));
  assert.deepEqual([b.load.spark, b.flow.spark, b.lag.spark, b.size.spark, b.balance.spark], [null, null, null, null, null]);
  assert.equal(brokerBand(input({ fil: fil({ written: [], mean: { written: [], read: [], n: 3 } as BrokerFil['mean'] }) })).balance.spark?.length, 0);
});

test('size: a series without a point yet reads the level of the moment from the detail of the broker', () => {
  const none = disk({ usedNow: null, ratioNow: null, total: 100, projection: null, projectionState: 'none' });
  const base = input().broker;
  const t = brokerBand(input({ disk: none, broker: { ...base, disk_total: 100, disk_usable: 75 } })).size;
  assert.deepEqual([t.usedNow, t.total, t.ratioNow], [25, 100, 0.25]);
  // Nothing known in the detail either: the tile stays without a figure, never a zero.
  assert.equal(brokerBand(input({ disk: none })).size.usedNow, null);
  // No model of the disk at all (series being read, or failed): the level of the detail, without a projection.
  const alone = brokerBand(input({ disk: null, broker: { ...base, disk_total: 100, disk_usable: 75 } })).size;
  assert.deepEqual([alone.usedNow, alone.ratioNow, alone.projectionState, alone.spark], [25, 0.25, 'no_disk', null]);
  // A series with a point keeps its own figure.
  assert.equal(brokerBand(input({ disk: disk({ usedNow: 40 }), broker: { ...base, disk_total: 100, disk_usable: 75 } })).size.usedNow, 40);
});
