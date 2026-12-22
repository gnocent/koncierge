// Unit tests of the map of a group by an axis: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupAxes, Position } from '../src/lib/api/groups.ts';
import { buildMap } from '../src/lib/groupMap.ts';

const ctx = { members: {}, brokers: {} };
const p = (partition: number, leader: number, lag: number, produced?: number, rate?: number): Position => ({ topic: 't', partition, leader, lag, produced, rate });
const rows = [p(0, 1, 600, 10, 1), p(1, 1, 0, 10, 5), p(2, 2, 200, 30, 0)];

test('computed locally without axes: shares of lag and of load, tiers, stopped', () => {
  const m = buildMap(rows, 'broker', ctx, null, 10, 200);
  assert.equal(m.dropped, 0);
  assert.deepEqual(m.blocks.map((b) => b.key), ['1', '2']);
  const b1 = m.blocks[0];
  assert.equal(b1.n, 2);
  assert.equal(b1.lag, 0.75);
  assert.equal(b1.load, 0.4);
  assert.equal(b1.excess, false);
  assert.equal(b1.tiles[0].tier, 1); // 600 over 10/3 per s = 180 s
  assert.equal(b1.tiles[1].tier, 0);
  assert.equal(m.blocks[1].tiles[0].stopped, true);
});

test('weight is 1 per partition when no rate produced is known; no usual rate: no tier', () => {
  const m = buildMap(rows.map((r) => ({ ...r, produced: undefined })), 'broker', ctx, null, null, 200);
  assert.equal(m.blocks[0].load, 2 / 3);
  assert.equal(m.blocks[0].tiles[0].tier, null);
});

test('the server figures win, the excess marks the top value, the cap drops the least behind', () => {
  const axes = {
    mode: 'lag', base: 'produced', conclusion: '', conclusion_axis: '', conclusion_value: '', default_axis: 'broker',
    axes: [{ axis: 'broker', excess: 0.2, top: '2', gap: 0, common: false, values: [{ key: '2', partitions: 1, lag: 0, produced: 0, read: 0, load: 0.9, share: 0.1 }] }],
  } as GroupAxes;
  const m = buildMap(rows, 'broker', ctx, axes, 10, 2);
  assert.deepEqual(m.blocks.map((b) => b.key), ['2', '1']); // the order of the server
  assert.equal(m.blocks[0].lag, 0.1);
  assert.equal(m.blocks[0].load, 0.9);
  assert.equal(m.blocks[0].excess, true);
  assert.equal(m.dropped, 1);
  assert.equal(m.blocks[1].tiles.length, 1);
});

test('beyond the retention the tile is told in messages; a dated view has no stopped tile', () => {
  const m = buildMap(rows, 'broker', ctx, null, 10, 200, 60_000);
  assert.equal(m.blocks[0].tiles[0].beyond, true); // 180 s over a 60 s retention
  assert.equal(buildMap(rows, 'broker', ctx, null, 10, 200).blocks[0].tiles[0].beyond, false);
  const dated = buildMap(rows.map((r) => ({ ...r, rate: undefined })), 'broker', ctx, null, 10, 200);
  assert.equal(dated.blocks.flatMap((b) => b.tiles).some((x) => x.stopped), false);
});
