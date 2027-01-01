import assert from 'node:assert/strict';
import { test } from 'node:test';
import { series } from '../src/pages/health/broker/lanes.ts';

const grid = (key: string, from: number, step: number, cells: (number | null)[]) => ({ kind: 'broker_est' as const, from, step, cols: cells.length, speed: true, rows: [{ key, cells }] });
const none = { neighbours: null, est: null, replicas: null, leaders: null, own: null, host: null, ratio: null, isr: null };

test('every series is put on the columns of the screen, and what is not read stays unknown', () => {
  const s = series({ ...none, from: 0, to: 4000, leaders: grid('3', 0, 2, [5, null]) }, 3, 'm', 4);
  assert.deepEqual(s.leaders, [5, 5, null, null]);
  assert.deepEqual(s.copied, [null, null, null, null]);
});

test('no part of the cluster is told from a sum that lacks a broker', () => {
  const column = (cluster_missing?: number) => ({ own: 2, rack: null, cluster_median: null, cluster_sum: 8, cluster_missing });
  const neighbours = { at: 0, from: 0, to: 2000, cols: 2, scope: 'rack' as const, estimated: false, written: [column(), column(1)], written_by: [] };
  const s = series({ ...none, from: 0, to: 2000, neighbours }, 3, 'm', 2);
  assert.deepEqual(s.written.share, [0.25, null]);
});

test('the processor is that of the process of the broker, that of its machine where its agent says none', () => {
  const own = grid('3|process_cpu', 0, 1, [0.25, 0.25]);
  const host = grid('m|cpu_busy|', 0, 1, [0.6, 0.7]);
  const s = series({ ...none, from: 0, to: 2000, own, host }, 3, 'm', 2);
  assert.deepEqual([s.cpu, s.cpuOfMachine], [[0.25, 0.25], false]);
  const mute = series({ ...none, from: 0, to: 2000, host }, 3, 'm', 2);
  assert.deepEqual([mute.cpu, mute.cpuOfMachine], [[0.6, 0.7], true]);
  const none3 = series({ ...none, from: 0, to: 2000 }, 3, 'm', 2);
  assert.deepEqual([none3.cpu, none3.cpuOfMachine], [[null, null], false]);
});

test('the replication of now is the point of now of the server, not the last column that was measured', () => {
  const est = { ...grid('3|bytes_replicated', 0, 1, [7, null]), rows: [{ key: '3|bytes_replicated', cells: [7, null], now: null }, { key: '3|bytes_served', cells: [9, 9], now: 4 }] };
  const s = series({ ...none, from: 0, to: 2000, est }, 3, 'm', 2);
  assert.deepEqual([s.copiedNow, s.servedNow], [null, 4]);
});

test('the slice that has just begun keeps the last measure', () => {
  const row = (cells: (number | null)[], now: number | null) => ({ ...grid('3', 0, 1, cells), rows: [{ key: '3', cells, now }] });
  assert.deepEqual(series({ ...none, from: 0, to: 2000, leaders: row([7, null], 7) }, 3, 'm', 2, true).leaders, [7, 7]);
  assert.deepEqual(series({ ...none, from: 0, to: 3000, leaders: row([7, null, null], 7) }, 3, 'm', 3, true).leaders, [7, null, null]);
  assert.deepEqual(series({ ...none, from: 0, to: 2000, leaders: row([7, null], null) }, 3, 'm', 2, true).leaders, [7, null]);
  const col = (own: number | null, cluster_median: number | null, cluster_sum: number | null) => ({ own, rack: null, cluster_median, cluster_sum });
  const near = (written: ReturnType<typeof col>[]) => ({ at: 0, from: 0, to: 2000, cols: 2, scope: 'rack' as const, estimated: false, written, written_by: [] });
  const empty = series({ ...none, from: 0, to: 2000, neighbours: near([col(4, 4, 8), col(null, null, null)]) }, 3, 'm', 2, true);
  assert.deepEqual(empty.written.own, [4, 4]);
  const silent = series({ ...none, from: 0, to: 2000, neighbours: near([col(4, 4, 8), col(null, 5, 10)]) }, 3, 'm', 2, true);
  assert.deepEqual(silent.written.own, [4, null]);
  // Two brokers measured at 0, no median under three: 0 is a measure, and this broker is silent.
  const idle = series({ ...none, from: 0, to: 2000, neighbours: near([col(4, 4, 8), col(null, null, 0)]) }, 3, 'm', 2, true);
  assert.deepEqual(idle.written.own, [4, null]);
});

test('at a date, an empty last slice stays a hole', () => {
  const leaders = { ...grid('3', 0, 1, [7, null]), rows: [{ key: '3', cells: [7, null], now: 7 }] };
  assert.deepEqual(series({ ...none, from: 0, to: 2000, leaders }, 3, 'm', 2).leaders, [7, null]);
});
