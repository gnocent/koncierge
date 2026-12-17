// Unit tests of the resources of a machine and of a rack: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { machineResources, placeFsOf, rackResources, resourceRows } from '../src/lib/placeResources.ts';
import type { Grid } from '../src/lib/api/flow.ts';

const grid = (rows: Record<string, (number | null)[]>, cols = 3): Grid =>
  ({ kind: 'host_metric', from: 0, step: 60, cols, speed: false, rows: Object.entries(rows).map(([key, cells]) => ({ key, cells })) }) as unknown as Grid;
const LIMITS = { warn: 0.7, bad: 0.85 };

const m1 = grid({
  'm1|cpu_busy|': [0.2, 0.4, 0.5], 'm1|memory_used_ratio|': [0.6, 0.6, 0.62],
  'm1|net_receive_bytes|eth0': [10, 20, 30], 'm1|net_receive_bytes|eth1': [1, 2, null],
  'm1|net_transmit_bytes|eth0': [5, 5, 5], 'm1|net_transmit_bytes|eth1': [1, 1, 1],
  'm1|disk_written_bytes|sda': [100, 100, 100], 'm1|disk_read_bytes|sda': [null, null, null],
  'm1|fs_used_ratio|/': [0.3, 0.3, 0.31], 'm1|fs_used_ratio|/data': [0.7, 0.75, 0.8], 'm1|fs_used_ratio|/var': [0.5, 0.5, 0.5], 'm1|fs_used_ratio|/boot': [0.1, 0.1, 0.1],
});

test('machine with two interfaces: the interfaces are summed, the last column of the sum is kept', () => {
  const r = machineResources(m1, 'm1');
  assert.deepEqual([r.state, r.cpu, r.cpuMax, r.ram, r.netIn, r.netOut, r.cpuCells], ['ok', 0.5, null, 0.62, 30, 6, [0.2, 0.4, 0.5]]);
});

test('machine lanes: six lines, interfaces summed, tint by threshold or by usual', () => {
  const l = resourceRows(m1, 'm1', LIMITS);
  assert.equal(l.state, 'ok');
  assert.deepEqual(l.rows.map((r) => r.id), ['cpu', 'ram', 'net_in', 'net_out', 'disk_written', 'disk_read']);
  const by = Object.fromEntries(l.rows.map((r) => [r.id, r]));
  assert.deepEqual(by.net_in.cells, [11, 22, 30]);
  assert.equal(by.cpu.basis, 'threshold');
  assert.equal(by.cpu.tone[2], 0.5 / 0.85);
  assert.equal(by.cpu.warnLevel, 0.7 / 0.85);
  assert.equal(by.net_in.basis, 'usual');
  assert.equal(by.net_in.tone[1], 1); // the median of [11, 22, 30]
  assert.equal(by.disk_read.now, null);
  assert.deepEqual(by.disk_read.tone, [null, null, null]);
});

test('four file systems: the fullest with its series and projection, the others by their fill', () => {
  const mounts = ['/', '/data', '/var', '/boot'];
  const { fs, others } = placeFsOf({ grid: m1, machine: 'm1', mounts, projections: { '/data': { daysLeft: 12, fullAt: 1000 }, '/': { daysLeft: 400, fullAt: 9 } } });
  assert.deepEqual(fs, { mount: '/data', usedRatio: 0.8, cells: [0.7, 0.75, 0.8], daysLeft: 12, fullAt: 1000 });
  assert.deepEqual(others, [{ mount: '/var', usedRatio: 0.5 }, { mount: '/', usedRatio: 0.31 }, { mount: '/boot', usedRatio: 0.1 }]);
});

test('rack with two machines: mean and highest CPU; a machine with no line does not count', () => {
  const g = grid({ 'a|cpu_busy|': [0.2, 0.2, 0.2], 'b|cpu_busy|': [0.6, 0.6, 0.8] });
  const r = rackResources(g, ['a', 'b', 'c']);
  assert.equal(r.state, 'ok');
  assert.ok(Math.abs((r.cpu as number) - 0.5) < 1e-9);
  assert.equal(r.cpuMax, 0.8);
  assert.equal(r.ram, null);
  assert.equal(r.cpuCells?.length, 3);
  assert.ok(Math.abs((r.cpuCells?.[2] as number) - 0.5) < 1e-9);
});

test('machine with no line: without agent; a rack with none too', () => {
  const g = grid({ 'a|cpu_busy|': [0.2, 0.2, 0.2] });
  assert.equal(machineResources(g, 'z').state, 'no_agent');
  assert.equal(machineResources(null, 'a').state, 'no_agent');
  assert.equal(rackResources(g, ['y', 'z']).state, 'no_agent');
  assert.equal(rackResources(null, ['a']).state, 'no_agent');
  assert.equal(resourceRows(null, 'a', LIMITS).state, 'no_agent');
});

test('empty series: nothing is invented, null and not 0', () => {
  const g = grid({ 'a|cpu_busy|': [null, null, null], 'a|fs_used_ratio|/': [null, null, null] });
  assert.equal(machineResources(g, 'a').state, 'no_agent');
  assert.equal(resourceRows(g, 'a', LIMITS).state, 'empty');
  assert.deepEqual(placeFsOf({ grid: g, machine: 'a', mounts: ['/'] }), { fs: null, others: [] });
  const none = grid({}, 0);
  assert.equal(resourceRows(none, 'a', LIMITS).state, 'empty');
  assert.equal(placeFsOf({ grid: null, machine: 'a', mounts: [] }).fs, null);
});
