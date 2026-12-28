// The restarts drawn from the same zero: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerRuns, RunLine } from '../src/lib/api/home';
import { chosen, fromDeparture, past, took } from '../src/pages/broker/restarts/past.ts';

const S = 1000;
const runs = (items: RunLine[], more: Partial<BrokerRuns> = {}): BrokerRuns => ({ at: 1000 * S, live: true, state: 'live', items, ...more });
const stop = (left: number, down: number, sync?: number, how: RunLine['how'] = 'clean'): RunLine => ({ left_at: left * S, back_at: (left + down) * S, down_ms: down * S, how, synced_at: sync === undefined ? undefined : (left + sync) * S });

test('each from its departure, what is not measured absent', () => {
  const got = past(runs([stop(100, 50, 200), { back_at: 9 * S }]));
  assert.deepEqual(got.named.map((r) => [r.down, r.sync, r.lead, r.bad]), [[50 * S, 200 * S, undefined, false], [undefined, undefined, undefined, true]]);
  assert.equal(got.max, 200 * S);
  assert.equal(got.step, 30 * S);
  assert.equal(past(runs([])).max, 0);
});

test('the stop going on is not listed twice', () => {
  const got = past(runs([{ left_at: 900 * S }, stop(100, 50)], { now: { phase: 'away', left_at: 900 * S, in_sync: 0, partitions: 3 }, usual: { down_ms: 60 * S, lead_ms: 400 * S, runs: 2, of: 'self' } }));
  assert.equal(got.named.length, 1);
  assert.deepEqual([got.now?.elapsed, got.now?.down, got.expected?.sync], [100 * S, undefined, undefined]);
  assert.equal(got.max, 520 * S);
});

test('a long history keeps the abrupt ones; a stop with no end enters no median', () => {
  const items = [...Array.from({ length: 12 }, (_, i) => stop(i * 10, i < 6 ? 40 : 60, i < 6 ? 100 : undefined)), { left_at: 500 * S, how: 'clean' as const }, stop(600, 900, 2000, 'abrupt')];
  const got = past(runs(items));
  assert.deepEqual([got.named.length, got.rest?.runs.length, got.rest?.median.down, got.rest?.median.sync, got.rest?.median.lead], [1, 13, 50 * S, 100 * S, undefined]);
});

test('a duration keeps its seconds under ten minutes', () => {
  const longer = () => 'long';
  assert.deepEqual([52, 81, 120, 600].map((s) => took(s * 1000, longer)), ['52 s', '1 min 21', '2 min', 'long']);
});

test('the restart chosen: the one asked, else the one whose copies took far longer than expected', () => {
  const line = (left: number, sync: number) => ({ left_at: left, back_at: left + 1000, synced_at: left + sync, how: 'clean' as const });
  const p = past({ state: 'live', at: 9e6, items: [line(5e6, 2000), line(3e6, 90000)], usual: { sync_ms: 2000, runs: 2, of: 'self' } });
  assert.equal(chosen(p, { kind: 'run', left: 5e6 }, true)!.line.left_at, 5e6);
  assert.equal(chosen(p, null, true)!.line.left_at, 3e6);
  assert.equal(chosen(p, null, false), undefined);
  assert.equal(chosen(p, { kind: 'run', left: 1 }, false), undefined);
});

test('the usual catch-up and lead, told from the return, are drawn from the departure', () => {
  const usual = (more: object) => fromDeparture({ state: 'live', at: 0, items: [], usual: { runs: 1, of: 'self', ...more } }).usual!;
  assert.deepEqual([usual({ down_ms: 40, sync_ms: 56, lead_ms: 530 })].map((u) => [u.down_ms, u.sync_ms, u.lead_ms]), [[40, 96, 570]]);
  assert.equal(usual({ sync_ms: 56 }).sync_ms, undefined);
});
