// The jobs over of the Reassignments screen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { MoveJob } from '../src/lib/api/actions.ts';
import { durationAxis, pastJobs } from '../src/pages/moves/past.ts';

const HOUR = 3_600_000;
const job = (id: number, o: Partial<MoveJob> = {}): MoveJob => ({ id, cluster: 'c', kind: 'placement.rebalance', target: '', actor: 'ops', state: 'done', rate: 0, brokers: [], created: id * HOUR, updated: id * HOUR, ended: (id + 1) * HOUR, counts: { done: 2 }, bytes: { done: 10 }, ...o });

test('the jobs over, the last first, the one running left out; elections done count', () => {
  const l = pastJobs([job(1), job(3, { state: 'running' }), job(2, { state: 'cancelled', counts: { done: 1, cancelled: 3 } }), job(4, { counts: { failed: 1 }, elections: { done: 5 }, estimate_low_s: 1, estimate_high_s: 2 })]);
  assert.deepEqual(l.rows.map((r) => [r.job.id, r.done, r.all, r.failed, r.cancelled, r.took]), [[4, 5, 6, 1, false, HOUR], [2, 1, 4, 0, true, HOUR], [1, 2, 2, 0, false, HOUR]]);
  assert.deepEqual([l.rows[0].estimate, l.rows[1].estimate, l.before], [{ low: 1000, high: 2000 }, null, 0]);
});

test('a period: the jobs that ended before it are counted, those started after it left out', () => {
  const l = pastJobs([job(1), job(5), job(9)], [4 * HOUR, 7 * HOUR]);
  assert.deepEqual([l.rows.map((r) => r.job.id), l.before], [[5], 1]);
});

test('the axis holds the longest estimate and eight steps at most', () => {
  const a = durationAxis(pastJobs([job(1, { estimate_low_s: 3600, estimate_high_s: 6.5 * 3600 })]).rows);
  assert.equal(a.most, 6.5 * HOUR * 1.04);
  assert.deepEqual(a.ticks, [0, 1, 2, 3, 4, 5, 6].map((h) => h * HOUR));
});
