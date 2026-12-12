import { test, expect } from '@playwright/test';
import { replayFigures } from '../src/lib/replaysFigures';
import type { ReplayJob } from '../src/lib/api';

// v34 E3a.5: the band of the replays, outside the browser (pure function).
const job = (id: number, o: Partial<ReplayJob> = {}): ReplayJob => ({
  id,
  cluster: 'demo',
  actor: 'claire',
  source: 'orders',
  target: 'orders.again',
  spec: { keep_partitions: true },
  state: 'running',
  created: 0,
  updated: 0,
  partitions: 4,
  partitions_done: 1,
  messages: 1000,
  bytes: 0,
  done_messages: 400,
  done_bytes: 0,
  lost: 0,
  ...o,
});

test.describe('the figures of the replays', () => {
  test('nothing: zeros, and no gauge or cap invented', () => {
    expect(replayFigures([])).toEqual({ running: 0, firstShare: null, paused: 0, messages: 0, rate: null, lost: 0, partitions: 0, partitionsDone: 0, partitionsShare: null });
  });
  test('the gauge of the running ones is the first one; the paused are counted apart', () => {
    const f = replayFigures([job(1, { state: 'done', done_messages: 1000 }), job(2, { done_messages: 250 }), job(3, { done_messages: 900 }), job(4, { state: 'paused' })]);
    expect(f.running).toBe(2);
    expect(f.firstShare).toBe(25);
    expect(f.paused).toBe(1);
    expect(f.messages).toBe(1000 + 250 + 900 + 400);
  });
  test('a first replay with nothing to replay has no gauge', () => {
    expect(replayFigures([job(1, { messages: 0, done_messages: 0 })]).firstShare).toBeNull();
  });
  test('the cap is the one of the first running replay, else of the first paused; none without a cap', () => {
    expect(replayFigures([job(1, { state: 'paused', spec: { keep_partitions: true, rate: 50 } }), job(2, { spec: { keep_partitions: true, rate: 200 } })]).rate).toBe(200);
    expect(replayFigures([job(1, { state: 'done', spec: { keep_partitions: true, rate: 50 } }), job(2, { state: 'paused', spec: { keep_partitions: true, rate: 80 } })]).rate).toBe(80);
    expect(replayFigures([job(1, { state: 'done', spec: { keep_partitions: true, rate: 50 } })]).rate).toBeNull();
    expect(replayFigures([job(1)]).rate).toBeNull();
  });
  test('lost offsets and partitions add up over all the replays, the gauge is rounded and capped', () => {
    const f = replayFigures([job(1, { lost: 3, partitions: 3, partitions_done: 1 }), job(2, { lost: 4, partitions: 3, partitions_done: 3 })]);
    expect(f.lost).toBe(7);
    expect([f.partitions, f.partitionsDone, f.partitionsShare]).toEqual([6, 4, 67]);
  });
});
