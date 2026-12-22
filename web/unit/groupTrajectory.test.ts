// Unit tests of the data of the Trajectory of a group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { loadTrajectory, lagScaleMax, netRate, oldestAge, projectionNow, projectionP95, readCeiling, trajectorySeries, trajectoryEpisodes, PROJECTION_SECONDS } from '../src/lib/groupTrajectory.ts';
import type { Flow } from '../src/lib/api/flow.ts';
import type { ChronicleAnswer } from '../src/lib/api/chronicle.ts';

const flow = (o: Partial<Flow>): Flow => o as Flow;

test('produced sums the topics, read and lag come from the group, all on the same columns', () => {
  const s = trajectorySeries(
    flow({
      series_from: 1000,
      series_step: 900,
      produced_series: { 't:a': { cells: [1, 2, null, null] }, 't:b': { cells: [10, null, 5] }, 'f:x': { cells: [99, 99, 99, 99] } },
      read_series: { 'g:grp': { cells: [4, 5] }, 'g:other': { cells: [7, 7] } },
      lag_series: { 'g:grp': { cells: [0, 3, 6, 9] } },
    }),
    'grp',
  )!;
  assert.deepEqual(s.produced, [11, 2, 5, null]);
  assert.deepEqual(s.read, [4, 5, null, null]);
  assert.deepEqual(s.lag, [0, 3, 6, 9]);
  assert.equal(s.from, 1000);
  assert.equal(s.step, 900);
});

test('no series, no trajectory', () => {
  assert.equal(trajectorySeries(flow({}), 'grp'), null);
  assert.equal(trajectorySeries(flow({ series_from: 1, series_step: 2 }), 'grp'), null);
});

test('age, ceiling', () => {
  assert.equal(oldestAge([]), null);
  assert.equal(oldestAge([{ t: 1, v: 50 }, { t: 2, v: 80 }]), 80);
  assert.equal(readCeiling([null, 3, 9, 2, null]), 9);
  assert.equal(readCeiling([null]), null);
});

test('the projection at the present rhythm stays whole when it fits the scale', () => {
  const p = projectionNow(100, 0.01, 1000)!;
  assert.equal(p.sec, PROJECTION_SECONDS);
  assert.equal(p.to, 100 + 0.01 * PROJECTION_SECONDS);
  assert.equal(p.truncated, undefined);
});

test('the projection is cut at the top of the scale, 1.6 times the greatest lag', () => {
  const max = lagScaleMax([100, 500, null], 400);
  assert.equal(max, 800);
  const p = projectionNow(400, 1, max)!;
  assert.equal(p.truncated, true);
  assert.equal(p.to, 800);
  assert.equal(p.sec, 400);
  assert.equal(p.fullTo, 400 + PROJECTION_SECONDS);
});

test('no projection when the group catches up, or has no lag', () => {
  assert.equal(projectionNow(100, -2, 1000), null);
  assert.equal(projectionNow(100, 0, 1000), null);
  assert.equal(projectionNow(0, 5, 1000), null);
});

test('net rate: the server figure, else produced minus read at the last measures', () => {
  const s = { from: 0, step: 1, produced: [5, 8, null], read: [4, 3, null], lag: [] };
  assert.equal(netRate({ state: 'never', net_rate: 2.5 }, s), 2.5);
  assert.equal(netRate(undefined, s), 5);
  assert.equal(netRate(undefined, null), null);
});

test('at the usual p95: caught up at the end time, within the 6 h or beyond, or never', () => {
  const now = 1_000_000;
  const a = projectionP95({ state: 'never', hypothesis: { read_p95: 12, eta_ms: 3_600_000 } }, 100, now)!;
  assert.equal(a.never, false);
  assert.equal(a.sec, 3600);
  assert.equal(a.to, 0);
  assert.equal(a.endsAt, now + 3_600_000);
  const b = projectionP95({ state: 'never', hypothesis: { read_p95: 12, eta_ms: 12 * 3_600_000 } }, 100, now)!;
  assert.equal(b.sec, PROJECTION_SECONDS);
  assert.equal(b.to, 50);
  assert.equal(b.endsAt, undefined);
  assert.deepEqual(projectionP95({ state: 'never', hypothesis: { read_p95: 3 } }, 100, now), { readP95: 3, never: true });
  assert.equal(projectionP95({ state: 'eta' }, 100, now), null);
});

test('episodes: begin, end, and the one not ended has no end', () => {
  const c = {
    items: [
      { source: 'event', type: 'growing_lag', ts: 5, object: { kind: 'group', name: 'g' } },
      { source: 'episode', type: 'retention_risk', ts_lo: 300, ts: 400, object: { kind: 'group', name: 'g' } },
      { source: 'episode', type: 'growing_lag', ts_lo: 100, ts: 900, ongoing: true, object: { kind: 'group', name: 'g' } },
      { source: 'episode', type: 'stopped_with_lag', ts_lo: 1, ts: 2, object: { kind: 'group', name: 'g' } },
    ],
  } as ChronicleAnswer;
  assert.deepEqual(trajectoryEpisodes(c), [
    { type: 'growing_lag', start: 100 },
    { type: 'retention_risk', start: 300, end: 400 },
  ]);
  assert.deepEqual(trajectoryEpisodes(null), []);
});

test('loading: three calls in parallel on the columns of the window, a failing curve or chronicle gives nothing', async () => {
  const calls: string[] = [];
  const api = {
    flow: async (_c: string, z: Record<string, string>) => {
      calls.push(`flow ${z.group} ${z.members} ${z.series} ${z.cols} ${z.from} ${z.to}`);
      return flow({});
    },
    curve: async () => {
      throw new Error('x');
    },
    chronicle: async (_c: string, q: { kind: string; name?: string }) => {
      calls.push(`chronicle ${q.kind} ${q.name}`);
      throw new Error('x');
    },
  };
  const r = await loadTrajectory(api, 'c', 'grp', undefined, '24h', 100_000_000);
  assert.deepEqual(r.behind, []);
  assert.equal(r.chronicle, null);
  assert.deepEqual(calls, ['flow grp 1 1 96 13600000 100000000', 'chronicle group grp']);
});

import { headlineText, historySince, retentionCrossing, trajectoryHeadline, trajectoryRebalances } from '../src/lib/groupTrajectory.ts';
import type { CatchUp } from '../src/lib/api/groups.ts';

const words = {
  tr: (k: string, p: Record<string, string | number> = {}) => `${k.replace('group.trajectory.headline.', '')}(${Object.entries(p).map(([a, b]) => `${a}=${b}`).join(',')})`,
  rate: (n: number) => String(Math.round(n * 10) / 10),
  duration: (ms: number) => `${ms}ms`,
  time: (ms: number) => `t${ms}`,
};

test('headline, real case 1: a reading ceiling, the lag rises, catch-up at the p95, loss at the earliest', () => {
  const catchup = { state: 'eta', hypothesis: { read_p95: 48.8, eta_ms: 9480000 } } as unknown as CatchUp;
  const h = trajectoryHeadline({ ceiling: 34, p95: 48.8, net: 39000 / 3600, producedNow: 50, catchup, lossInMs: 604800000, lost: false, behind: [], retentionMs: null, windowStart: 0 });
  assert.deepEqual(h.ceiling, { read: 34, p95: 48.8 });
  assert.equal(Math.round(h.slopeHour as number), 39000);
  assert.deepEqual(h.catchUp, { kind: 'in', ms: 9480000 });
  assert.equal(h.lossInMs, 604800000);
  assert.equal(h.crossed, null);
  assert.equal(headlineText(h, words), 'ceiling(c=34,p=48.8) slopeUp(v=39000) catchIn(d=9480000ms) loss(d=604800000ms)');
});

test('headline, real case 3: retention exceeded and never caught up', () => {
  const catchup = { state: 'never', hypothesis: { read_p95: 1.6 } } as unknown as CatchUp;
  const behind = [{ t: 100, v: 3600 }, { t: 200, v: 400000 }, { t: 300, v: 700000 }];
  const h = trajectoryHeadline({ ceiling: 1.6, p95: 1.6, net: 84.8, producedNow: 86.4, catchup, lossInMs: 5, lost: true, behind, retentionMs: 604800 * 1000 * 0.5, windowStart: 0 });
  assert.equal(h.ceiling, null);
  assert.deepEqual(h.crossed, { at: 200000, before: false });
  assert.equal(h.lossInMs, null);
  assert.deepEqual(h.catchUp, { kind: 'never', p95: 1.6, produced: 86.4 });
  assert.equal(headlineText(h, words), 'crossed(time=t200000) neverProd(p=1.6,prod=86.4)');
});

test('retention crossing: before the window, never', () => {
  assert.deepEqual(retentionCrossing([{ t: 50, v: 900 }], 600000, 70000), { at: 50000, before: true });
  assert.equal(retentionCrossing([{ t: 50, v: 10 }], 600000, 0), null);
  assert.equal(retentionCrossing([], 600000, 0), null);
});

test('rebalances come from the events of the chronicle, the first read excepted', () => {
  const ans = {
    items: [
      { source: 'event', type: 'group_rebalanced', ts: 30, ref: 7, details: {} },
      { source: 'event', type: 'group_rebalanced', ts: 10, details: { baseline: true } },
      { source: 'event', type: 'group_state_changed', ts: 20 },
      { source: 'event', type: 'group_rebalanced', ts: 5, details: {} },
    ],
  } as unknown as ChronicleAnswer;
  assert.deepEqual(trajectoryRebalances(ans), [{ at: 5 }, { at: 30, ref: 7 }]);
});

test('the history begins at the earliest measure', () => {
  assert.equal(historySince(null, []), null);
  assert.equal(historySince({ from: 100, step: 10, produced: [null, 1], read: [null, null], lag: [null, null] }, [{ t: 200, v: 1 }]), 110000);
  assert.equal(historySince(null, [{ t: 200, v: 1 }]), 200000);
});
