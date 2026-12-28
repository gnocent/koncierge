// The geometry of what is kept on the Configuration tab of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { EffectivePartition } from '../src/lib/api/topics.ts';
import type { SettingsFacts } from '../src/pages/topic/settings/facts.ts';
import { keptFrame, keptMin } from '../src/pages/topic/settings/kept.ts';

const DAY = 86_400_000;
const GIB = 1024 ** 3;
const part = (partition: number, over: Partial<EffectivePartition> = {}): EffectivePartition => ({ partition, verdict: 'time', size: GIB, kept_ms: 7 * DAY, ...over });
const facts = (partitions: EffectivePartition[], over: Partial<SettingsFacts> = {}) =>
  ({ partitions, many: partitions.length > 30, compact: false, erase: true, setMs: 7 * DAY, limit: 5 * GIB, high: 7 * DAY, reader: null, ...over }) as SettingsFacts;
const list = (n: number, over: (i: number) => Partial<EffectivePartition> = () => ({})) => Array.from({ length: n }, (_, i) => part(i, over(i)));
const size = { w: 1400, h: 500 };

test('twelve partitions: a row each, the one erased early loses a part of the time set', () => {
  const f = keptFrame({ facts: facts(list(12, (i) => (i === 1 ? { verdict: 'size', kept_ms: 6 * DAY, size: 5 * GIB } : {})), { reader: { group: 'a', behind_ms: 30 * DAY } }), ...size });
  assert.equal(f.rows.length, 12);
  assert.equal(f.shape, null);
  assert.deepEqual(f.rows.filter((r) => r.early).map((r) => r.id), [1]);
  assert.equal(f.rows[1].lost, f.setX);
  assert.ok(f.rows[1].from! > f.rows[0].from!);
  assert.equal(f.rows[1].to, f.limitX);
  assert.ok(f.readerX! >= f.left.a && f.readerX! < f.setX!);
});

test('five hundred partitions: one silhouette, the erased early counted first', () => {
  const f = keptFrame({ facts: facts(list(500, (i) => (i < 3 ? { verdict: 'size', kept_ms: DAY } : {}))), ...size });
  assert.equal(f.rows.length, 0);
  assert.deepEqual([f.shape!.early, f.shape!.rest], [3, 497]);
  assert.ok(f.shape!.lost);
});

test('compacted: the principle, no time', () => {
  const f = keptFrame({ facts: facts(list(3, () => ({ verdict: 'compacted', kept_ms: undefined })), { compact: true, erase: false }), ...size });
  assert.ok(f.principle);
  assert.deepEqual([f.setX, f.readerX, f.timeTicks.length, f.rows[0].from], [null, null, 0, null]);
});

test('without a limit: neither line', () => {
  const f = keptFrame({ facts: facts(list(2, () => ({ verdict: 'unlimited', kept_ms: undefined })), { setMs: -1, limit: -1, high: null }), ...size });
  assert.deepEqual([f.setX, f.limitX, f.principle], [null, null, false]);
  assert.ok(f.sizeTicks.length);
});

test('a date or a size not known draws nothing for it, never a zero', () => {
  const f = keptFrame({ facts: facts([part(0, { kept_ms: undefined }), part(1, { verdict: 'unknown', reason: 'no_size', size: 0 })]), ...size });
  assert.deepEqual([f.rows[0].from, f.rows[1].to], [null, null]);
});

test('past thirty partitions the silhouette asks for no row height', () => {
  assert.equal(keptMin(facts(list(200))), 240);
  assert.equal(keptMin(facts(list(30))), 486);
});

test('a retention of thousands of years draws a few ticks, not one a month', () => {
  const f = keptFrame({ facts: facts(list(3), { setMs: 6_048_000_007_200_000 }), ...size });
  assert.ok(f.timeTicks.length > 0 && f.timeTicks.length <= 8);
});
