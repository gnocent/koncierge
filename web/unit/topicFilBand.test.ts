// Unit tests of the model of the five tiles and of the line of identity: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { topicFil, partitionsOf } from '../src/lib/topicFil.ts';
import { topicBand } from '../src/lib/topicFilBand.ts';
import type { Flow } from '../src/lib/api/flow.ts';
import type { EffectiveRetention, TopicRow, TopicTimeline } from '../src/lib/api/topics.ts';

const g = (name: string, rate: number, lag: number) => ({ id: `g:${name}`, kind: 'group', name, rate, lag });
const flow = (groups: ReturnType<typeof g>[]) =>
  ({ groups, series_from: 0, series_step: 60, produced_series: { 't:orders': { cells: [100, 100] } } }) as unknown as Flow;
const tl = (n: number, hot = 0): TopicTimeline =>
  ({ from: 0, to: 0, step: 10, items: Array.from({ length: n }, (_, p) => ({ partition: p, produced: p < hot ? [500, 500] : [10, 10] })) }) as unknown as TopicTimeline;
const row = (x: Partial<TopicRow> = {}) => ({ name: 'orders', partitions: 48, replication: 3, min_isr: 2, rate: 100, ...x }) as unknown as TopicRow;
const input = (groups: ReturnType<typeof g>[], x: Partial<Parameters<typeof topicBand>[0]> = {}, parts = partitionsOf(tl(48, 2))) =>
  ({ summary: row(), fil: topicFil(flow(groups), 'orders'), parts, ...x });

test('five tiles and the identity on a topic with readers and a skew', () => {
  const ret = { set_ms: 604800000, set_bytes: 1000, fill_max: 0.5 } as unknown as EffectiveRetention;
  const b = topicBand(input([g('a', 100, 0), g('slow', 10, 9000)], { retention: ret, oneCopyBytes: 5000, summary: row({ bytes_rate: 2000, messages_approx: 77, team: 'pay', readers: 2, usual: { rate: { value: 100, days: 7 } } }) }));
  assert.equal(b.load.rate, 100);
  assert.equal(b.load.bytesRate, 2000);
  assert.equal(b.load.vsUsual, 1);
  assert.equal(b.load.tone, '');
  assert.deepEqual([b.flow?.reader, b.flow?.read, b.flow?.produced], ['slow', 10, 100]);
  assert.equal(b.flow?.tone, 'warn');
  assert.deepEqual(b.lag?.worst, { group: 'slow', seconds: 900, messages: 9000 });
  assert.equal(b.lag?.tone, 'bad');
  assert.equal(b.lag?.upToDate, 1);
  assert.deepEqual([b.size.copyBytes, b.size.messages, b.size.limitMs, b.size.limitBytes], [5000, 77, 604800000, 1000]);
  assert.equal(b.balance?.heavy.length, 2);
  assert.equal(b.balance?.tone, 'warn');
  assert.equal(b.balance?.skew, 50);
  assert.deepEqual(b.identity, { partitions: 48, replication: 3, minIsr: 2, retentionMs: 604800000, readers: 2, team: 'pay' });
});

test('no reader: no lag, no read, the other tiles stay', () => {
  const b = topicBand(input([]));
  assert.equal(b.lag, null);
  assert.equal(b.flow?.read, null);
  assert.equal(b.flow?.reader, null);
  assert.equal(b.flow?.tone, '');
  assert.equal(b.identity.readers, 0);
});

test('a stopped reader (reads nothing, lag behind) is bad; all up to date is ok', () => {
  const stopped = topicBand(input([g('a', 0, 500)]));
  assert.equal(stopped.lag?.tone, 'bad');
  assert.deepEqual(stopped.lag?.worst, { group: 'a', seconds: null, messages: 500 });
  const ok = topicBand(input([g('a', 50, 0), g('b', 50, 0)]));
  assert.equal(ok.lag?.tone, 'ok');
  assert.equal(ok.lag?.worst, null);
  assert.equal(ok.lag?.upToDate, 2);
});

test('no size limit: -1 is a flag, not a number', () => {
  const ret = { set_ms: 1000, set_bytes: -1 } as unknown as EffectiveRetention;
  const b = topicBand(input([], { retention: ret }));
  assert.equal(b.size.limitBytes, null);
  assert.equal(b.size.noSizeLimit, true);
  assert.equal(b.size.limitMs, 1000);
  assert.equal(b.size.noTimeLimit, false);
  assert.equal(b.size.fill, null);
  assert.equal(b.size.tone, '');
});

test('a past date: no usual, no live figure, no retention', () => {
  const ret = { set_ms: 604800000, set_bytes: 1000, fill_max: 0.5 } as unknown as EffectiveRetention;
  const b = topicBand(input([], { past: true, retention: ret, oneCopyBytes: 5000, summary: row({ bytes_rate: 5, messages_approx: 9, retention_set_ms: 604800000, usual: { rate: { value: 1, days: 7 } } }) }));
  assert.equal(b.load.vsUsual, null);
  assert.equal(b.load.bytesRate, null);
  assert.equal(b.size.messages, null);
  assert.equal(b.size.limitMs, null);
  assert.equal(b.size.limitBytes, null);
  assert.equal(b.size.noSizeLimit, false);
  assert.equal(b.size.noTimeLimit, false);
  assert.equal(b.identity.retentionMs, null);
});

test('a past date: the bytes come from the last valued cell of topic_est, none without a series', () => {
  const at = (estBytes?: (number | null)[] | null) => topicBand(input([], { past: true, estBytes, summary: row({ rate: 5, bytes_rate: 99 }) })).load.bytesRate;
  assert.equal(at([10, 20, null]), 20);
  assert.equal(at([null, null]), null);
  assert.equal(at([]), null);
  assert.equal(at(null), null);
  assert.equal(at(undefined), null);
  assert.equal(at([0, null]), 0);
});

test('live: the bytes stay those of the summary, topic_est is ignored', () => {
  assert.equal(topicBand(input([], { estBytes: [7], summary: row({ rate: 5, bytes_rate: 99 }) })).load.bytesRate, 99);
});

test('usual: twice the usual is a warning', () => {
  const b = topicBand(input([], { summary: row({ rate: 300, usual: { rate: { value: 100, days: 7 } } }) }));
  assert.equal(b.load.vsUsual, 3);
  assert.equal(b.load.tone, 'warn');
});

test('1 partition: no balance tile', () => {
  const b = topicBand(input([], {}, partitionsOf(tl(1))));
  assert.equal(b.balance, null);
});

test('balanced partitions: ok; a retention fill of 1 is bad', () => {
  const ret = { set_ms: 1, set_bytes: 1, fill_max: 1 } as unknown as EffectiveRetention;
  const b = topicBand(input([], { retention: ret }, partitionsOf(tl(10, 0))));
  assert.equal(b.balance?.tone, 'ok');
  assert.equal(b.size.tone, 'bad');
});
