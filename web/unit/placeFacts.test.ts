// The lines of the board of the physical view: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { diskSpace, diskTone, facts, total } from '../src/pages/place/board/facts.ts';

const broker = (id: number, more: object = {}) => ({ id, lost: false, replicas: 6, disk_total: 100, disk_usable: 60, level: { state: 'ok' }, ...more });
const mapOf = (...brokers: object[]) => ({ racks: [{ name: 'a', lost: false, level: { state: 'ok' }, machines: [{ name: 'm', lost: false, level: { state: 'ok' }, brokers }] }] }) as never;
const cell = (value: number, more: object = {}) => ({ value, estimated: false, uneven: false, ...more });
const lotOf = (cells: Record<number, object>, median?: number) => ({ broker: { measures: [{ id: 'bytes_in', counted: 3, median }], brokers: Object.entries(cells).map(([id, c]) => ({ id: Number(id), cells: c })) } }) as never;

test('a disk is amber from 85 %, red from 95 %', () => {
  assert.deepEqual([0.849, 0.85, 0.949, 0.95].map(diskTone), ['', 'warn', 'warn', 'bad']);
});

test('empty, absent, isolated, stale: said apart', () => {
  const f = facts(mapOf(broker(1, { replicas: 0 }), broker(2, { lost: true, level: { state: 'bad' } }), broker(3, { lost: true, fenced: true }), broker(4, { stale_since: 5, level: { state: 'mute' } })), {});
  assert.deepEqual(f.brokers.map((b) => [b.empty, b.lost, b.stale, b.word]), [[true, false, false, 'ok'], [false, true, false, 'treat'], [false, true, false, 'ok'], [false, false, true, 'unmeasured']]);
  assert.equal(f.brokers[2].map.fenced, true);
});

test('not measured is not zero', () => {
  const f = facts(mapOf(broker(1), broker(2)), {});
  assert.equal(total(f.brokers, 'bytes_in'), null);
  assert.equal(diskSpace(facts(mapOf(broker(1, { disk_total: -1 })), {}).brokers), null);
});

test('under 3 neighbours nothing is compared', () => {
  assert.deepEqual(facts(mapOf(broker(1)), lotOf({ 1: { bytes_in: cell(5) } })).compared, []);
  assert.deepEqual(facts(mapOf(broker(1)), lotOf({ 1: { bytes_in: cell(5) } }, 4)).compared, ['bytes_in']);
});

test('twice its peers is to watch, and only replaces ok', () => {
  const hot = { bytes_in: cell(9, { uneven: true, out: 'over' }) };
  const f = facts(mapOf(broker(1), broker(2, { level: { state: 'mute' } }), broker(3)), lotOf({ 1: hot, 2: hot, 3: { replicas: cell(9, { uneven: true, out: 'over' }) } }));
  assert.deepEqual(f.brokers.map((b) => b.word), ['watch', 'unmeasured', 'ok']);
  assert.deepEqual(f.brokers[0].over, ['bytes_in']);
});

test('directories of one disk count it once', () => {
  const dirs = [{ dir: '/a', total: 100, used: 10, same_disk: true }, { dir: '/b', total: 100, used: 10, same_disk: true }, { dir: '/c', total: 50, used: 5 }];
  assert.deepEqual(diskSpace(facts(mapOf(broker(1, { dirs })), {}).brokers), { used: 15, total: 150 });
});
