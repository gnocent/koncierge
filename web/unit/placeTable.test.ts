// Unit tests of the table of the map: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Facts } from '../src/pages/place/board/facts.ts';
import { sorted, tableRows } from '../src/pages/place/map/table.ts';

const cell = (value: number, uneven = false, estimated = false) => ({ value, uneven, estimated });
const broker = (id: number, over: object = {}, map: object = {}) => ({
  id, rack: 'a', machine: 'm', lost: false, empty: false, stale: false, disk: '', over: [], cells: { bytes_in: cell(id * 10), disk: cell(0.2) },
  map: { id, leaders: 1, replicas: 3, out_of_isr: 0, disk_total: 100, disk_usable: 50, fenced: false, ...map }, ...over,
});
const facts = (...b: object[]) => ({ brokers: b }) as unknown as Facts;
const exposure = (name: string, offline: number | undefined, readOnly: number | undefined) => ({ name, offline_added: offline, under_min_isr_added: readOnly, leaders_moved: 0 });
const loss = (...l: object[]) => ({ brokers: l }) as never;

test('the word of a broker, and what is not measured is null, never 0', () => {
  const rows = tableRows(facts(
    broker(1, { lost: true, lot: { lost_since: 5 } }),
    broker(2, { empty: true, cells: {} }, { disk_total: -1 }),
    broker(3, {}, { out_of_isr: 2 }),
    broker(4, { stale: true }),
    broker(5, { lost: true }, { fenced: true }),
  ), null, null, 'bytes');
  assert.deepEqual(rows.map((r) => r.state), ['lost', 'empty', 'late', 'stale', 'fenced']);
  assert.deepEqual([rows[0].in, rows[0].disk, rows[0].cpu, rows[0].lostSince, rows[0].loss], [null, null, null, 5, null]);
  assert.deepEqual([rows[1].in, rows[1].out, rows[1].disk, rows[1].cpu], [null, null, null, null]);
});

test('what a stop would cost: nothing, what is added, or not read', () => {
  const rows = tableRows(facts(broker(1), broker(2), broker(3)), null, loss(exposure('1', 0, 0), exposure('2', 1, 3)), 'bytes');
  assert.deepEqual(rows.map((r) => r.loss), [{ offline: 0, readOnly: 0 }, { offline: 1, readOnly: 3 }, null]);
});

test('messages come from the grid', () => {
  const grids = { rates: { rows: [{ key: '1|messages_in', now: 7, cells: [] }] } } as never;
  assert.deepEqual(tableRows(facts(broker(1), broker(2)), grids, null, 'msgs').map((r) => r.in), [7, null]);
});

test('lost first then the most produced; a sort by a head keeps what is not there last', () => {
  const rows = tableRows(facts(broker(1), broker(2), broker(3, { lost: true }), broker(4, { cells: {} })), null, null, 'bytes');
  assert.deepEqual(sorted(rows, null, null).map((r) => r.id), [3, 2, 1, 4]);
  assert.deepEqual(sorted(rows, 'in', 'asc').map((r) => r.id), [1, 2, 3, 4]);
  assert.deepEqual(sorted(rows, 'id', 'desc').map((r) => r.id), [4, 3, 2, 1]);
});
