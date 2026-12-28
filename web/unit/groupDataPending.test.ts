// The model of a consumer group before its grid, with it and after its failure: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import { groupModel } from '../src/lib/groupModel.ts';
import { came, readPeriod } from '../src/lib/groupRead.ts';

const AT = 2_000_000_000_000;
const detail = {
  at: AT,
  summary: { name: 'g', lag: 7 },
  group: { name: 'g', state: 'Stable', members: [{ id: 'm0', client_id: 'c', client_host: '10.0.0.1' }] },
  positions: [{ topic: 'a', partition: 0, member: 'm0', leader: 1, lag: 7, rate: 1, produced: 1 }],
  positions_total: 1,
  topics: [{ topic: 'a', partitions: 1, lag: 7 }],
  brokers: [{ id: 1 }],
  roles: {},
} as unknown as GroupDetail;

test('without a grid the model says the figures of the detail and no column', () => {
  const m = groupModel({ detail, grids: {}, at: AT, period: readPeriod('24h', AT) });
  assert.equal(m.total.lag, 7);
  assert.equal(m.win.cols, 96);
  assert.ok(m.total.lagCells.every((v) => v === null));
  assert.equal(m.spell, null);
});

test('a reading is being read, there or failed, and one that was there stays', () => {
  const ok = { status: 'fulfilled', value: 1 } as const;
  const bad = { status: 'rejected', reason: new Error('x') } as const;
  assert.equal(came(undefined, undefined), 'reading');
  assert.equal(came([ok], undefined), 'there');
  assert.equal(came([bad, ok], 'reading'), 'there');
  assert.equal(came([bad], 'reading'), 'failed');
  assert.equal(came([bad], 'there'), 'there');
  assert.equal(came([], undefined), 'there');
  assert.equal(came(undefined, 'failed'), 'failed');
});
