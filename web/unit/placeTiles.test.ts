// What the plan of the board writes on the brokers: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { sumSeries } from '../src/lib/physique/bandSeries.ts';
import { cpuCells, cpuPeak, diskGrowth, loadTone, messagesNow, squares, tileData, wavePaths } from '../src/pages/place/board/tiles.ts';

test('not measured is not zero', () => {
  assert.equal(messagesNow(null), null);
  assert.equal(messagesNow({ rates: { rows: [{ key: '1|messages_in', cells: [], now: null }] } } as never), null);
  assert.equal(messagesNow({ rates: { rows: [{ key: '1|messages_in', cells: [], now: 2 }, { key: '2|messages_in', cells: [], now: 3 }, { key: '1|bytes_in', cells: [], now: 9 }] } } as never), 5);
  assert.equal(messagesNow({ rates: { rows: [{ key: '1|messages_in', cells: [4, 7, null] }] } } as never), 7);
  const b = { id: 1, cells: {}, map: { disk_total: -1, disk_usable: -1 } } as never;
  assert.deepEqual(tileData(b, null), { up: [], down: [], upPartial: [], downPartial: [], cpu: null, disk: null });
  // The reading of the server is said before the grid is there.
  assert.equal(tileData({ id: 1, cells: { cpu: { value: 0.05 } }, map: { disk_total: -1, disk_usable: -1 } } as never, null).cpu, 0.05);
});

test('the columns that are floors come with the cells of the rates', () => {
  const b = { id: 1, cells: {}, map: { disk_total: -1, disk_usable: -1 } } as never;
  const d = tileData(b, { rates: { rows: [{ key: '1|bytes_in', cells: [1, 2], partial: [1] }, { key: '1|bytes_out', cells: [3, 4] }] } } as never);
  assert.deepEqual([d.upPartial, d.downPartial], [[1], []]);
  const s = sumSeries([[1, 2], [3, 4]], 0, 60, [undefined, [0]]);
  assert.deepEqual(s?.partial, [0]);
});

test('a hole cuts the wave', () => {
  assert.equal(wavePaths([1, 2, null, 1, 1], 0, 50, 10, 5, 2, 1).length, 2);
  assert.equal(wavePaths([1, null, 1], 0, 30, 10, 5, 2, -1).length, 0);
});

test('the load turns amber at 70 %, red at 85 %', () => {
  assert.deepEqual([0.69, 0.7, 0.85].map(loadTone), ['', 'warn', 'bad']);
});

test('the growth of a disk: unknown, stable under 1 GiB a day, else the bytes', () => {
  assert.equal(diskGrowth(undefined, 100), null);
  assert.equal(diskGrowth(0.1, -1), null);
  assert.equal(diskGrowth(0.001, 2 ** 30), 0);
  assert.equal(diskGrowth(-0.5, 2 ** 32), -(2 ** 31));
});

test('the squares of a broker: one a replica while they fit, then several a square', () => {
  assert.deepEqual(squares(120, 90, { replicas: 50, leaders: 20, late: 0 }, 50).each, 1);
  const s = squares(100, 60, { replicas: 900, leaders: 300, late: 30 }, 900);
  assert.equal(s.each, 5);
  assert.equal(s.cells.length, 180);
  assert.deepEqual([s.cells[0].kind, s.cells[60].kind, s.cells.at(-1)!.kind], ['leader', 'follower', 'late']);
  assert.equal(squares(100, 60, { replicas: 1, leaders: 0, late: 0 }, 5000).cells.length, 1);
});

test('a value of now is not the last one of a silent broker, nor that of an absent one', () => {
  assert.equal(messagesNow({ rates: { rows: [{ key: '1|messages_in', cells: [92], now: null }] } } as never), null);
  assert.equal(messagesNow({ rates: { rows: [{ key: '1|messages_in', cells: [], now: 2 }, { key: '3|messages_in', cells: [], now: 8 }] } } as never, 'messages_in', [3]), 2);
});

test('the processor of a broker is its own process, that of its machine where its agent says none', () => {
  const b = { id: 1, machine: 'm', cells: {}, map: { disk_total: -1, disk_usable: -1 } } as never;
  const metrics = { rows: [{ key: '1|process_cpu', cells: [0.05, 0.06], now: 0.05 }] };
  const read = { metrics, memory: { rows: [{ key: 'm|cpu_busy|', cells: [0.2, 0.3], now: 0.22 }] } } as never;
  assert.deepEqual([tileData(b, read).cpu, cpuPeak(b, read), cpuCells(b, read)], [0.05, 0.06, [0.05, 0.06]]);
  const mute = { metrics: { rows: [{ key: '1|process_cpu', cells: [null, null], now: null }] }, memory: { rows: [{ key: 'm|cpu_busy|', cells: [0.2, 0.3], now: 0.22 }] } } as never;
  assert.deepEqual([tileData(b, mute).cpu, cpuPeak(b, mute), cpuCells(b, mute)], [0.22, 0.3, [0.2, 0.3]]);
  // An agent that has just gone silent: the curve and the peak follow the value of now, that of the machine.
  const hushed = { id: 1, machine: 'm', cells: { cpu: { value: 0.22, of_machine: true, machine: 0.22 } }, map: { disk_total: -1, disk_usable: -1 } } as never;
  const then = { metrics: { rows: [{ key: '1|process_cpu', cells: [0.05, null], now: null }] }, memory: { rows: [{ key: 'm|cpu_busy|', cells: [0.3, 0.22], now: 0.22 }] } } as never;
  assert.deepEqual([tileData(hushed, then).cpu, cpuPeak(hushed, then), cpuCells(hushed, then)], [0.22, 0.3, [0.3, 0.22]]);
});

test('the processes of the brokers of a machine are never summed into the processor of one of them', () => {
  const b = { id: 1, machine: 'm', cells: {}, map: { disk_total: -1, disk_usable: -1 } } as never;
  const metrics = { rows: [{ key: '1|process_cpu', cells: [0.2, 0.7, null, null] }, { key: '2|process_cpu', cells: [0.6, 0.5, 0.1, null] }] };
  const read = { metrics, memory: { rows: [{ key: 'm|cpu_busy|', cells: [null, null, null, null] }] } } as never;
  assert.deepEqual(cpuCells(b, read), [0.2, 0.7, null, null]);
  assert.equal(cpuPeak(b, read), 0.7);
  // The server's cell is said before the grid is there.
  assert.equal(tileData({ id: 1, machine: 'm', cells: { cpu: { value: 0.05, of_machine: true } }, map: { disk_total: -1, disk_usable: -1 } } as never, null).cpu, 0.05);
});
