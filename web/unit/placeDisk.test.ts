// Unit tests of the reservoir of a rack: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { placeDisk } from '../src/lib/placeDisk.ts';
import type { Grid } from '../src/lib/api/flow.ts';
import type { MapBroker, SaturationItem } from '../src/lib/api/home.ts';

type C = (number | null)[];
const grid = (byId: Record<number, C>): Grid => ({ kind: 'broker_disk', from: 0, step: 60, cols: 3, rows: Object.entries(byId).map(([i, cells]) => ({ key: i, cells })) }) as unknown as Grid;
const mb = (id: number, total: number, lost = false) => ({ id, lost, disk_total: total }) as unknown as MapBroker;
const sat = (id: number, days: number, at: number) => ({ scope: 'broker', name: String(id), status: 'full_in', days_left: days, full_at: at }) as SaturationItem;

test('sum of the brokers, total, ratio, threshold', () => {
  const d = placeDisk({ disk: grid({ 1: [10, 20, 30], 2: [1, 2, null] }), members: [mb(1, 100), mb(2, 100)], threshold: 0.8, items: [], live: true });
  assert.deepEqual(d.cells, [11, 22, 30]);
  assert.equal(d.usedNow, 30);
  assert.equal(d.total, 200);
  assert.equal(d.ratioNow, 0.15);
  assert.equal(d.thresholdBytes, 160);
  assert.equal(d.state, 'ok');
  assert.equal(d.over, false);
});

test('a lost broker is left out of the use and of the capacity', () => {
  const d = placeDisk({ disk: grid({ 1: [10, 10, 10], 2: [90, 90, 90] }), members: [mb(1, 100), mb(2, 100, true)], threshold: 0.8, items: [], live: true });
  assert.equal(d.usedNow, 10);
  assert.equal(d.total, 100);
  assert.equal(d.fullest?.id, 1);
});

test('unknown capacity keeps the level only', () => {
  const d = placeDisk({ disk: grid({ 1: [10, 10, 10], 2: [5, 5, 5] }), members: [mb(1, 100), mb(2, -1)], threshold: 0.8, items: [], live: true });
  assert.equal(d.state, 'unknown_capacity');
  assert.equal(d.usedNow, 15);
  assert.equal(d.total, null);
  assert.equal(d.ratioNow, null);
  assert.equal(d.thresholdBytes, null);
});

test('the fullest broker and its projection; over by the fullest while the sum is under', () => {
  const d = placeDisk({ disk: grid({ 1: [90, 90, 90], 2: [10, 10, 10] }), members: [mb(1, 100), mb(2, 100)], threshold: 0.8, items: [sat(1, 4, 999), sat(2, 50, 5)], live: true });
  assert.equal(d.ratioNow, 0.5);
  assert.equal(d.fullest?.id, 1);
  assert.equal(d.fullest?.ratioNow, 0.9);
  assert.equal(d.fullest?.daysLeft, 4);
  assert.equal(d.fullest?.fullAt, 999);
  assert.equal(d.over, true);
});

test('no projection item: daysLeft null', () => {
  const d = placeDisk({ disk: grid({ 1: [10, 10, 10] }), members: [mb(1, 100)], threshold: 0.8, items: [], live: true });
  assert.equal(d.fullest?.daysLeft, null);
});

test('not live: no projection', () => {
  const d = placeDisk({ disk: grid({ 1: [10, 10, 10] }), members: [mb(1, 100)], threshold: 0.8, items: [sat(1, 4, 999)], live: false });
  assert.equal(d.fullest?.daysLeft, null);
  assert.equal(d.fullest?.fullAt, null);
});

test('empty: no live broker, or no cell', () => {
  assert.equal(placeDisk({ disk: grid({ 1: [1, 1, 1] }), members: [mb(1, 100, true)], threshold: 0.8, items: [], live: true }).state, 'empty');
  assert.equal(placeDisk({ disk: null, members: [mb(1, 100)], threshold: 0.8, items: [], live: true }).state, 'empty');
});
