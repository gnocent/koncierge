// Unit tests of the timeline and of the table of the cleanup screen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { candidateRows, friezeOf, monthTicks, startOf } from '../src/lib/menageFrieze.ts';
import { sortMenage } from '../src/lib/menageTable.ts';
import { prepare } from '../src/lib/menage.ts';
import type { CleanupCandidate, CleanupReport } from '../src/lib/api/cleanup.ts';

const GIB = 1024 ** 3;
const DAY = 86_400_000;
const AT = '2026-12-19T08:12:00Z';
const at = Date.parse(AT);
const ago = (d: number) => new Date(at - d * DAY).toISOString();
const topic = (name: string, reason: CleanupCandidate['reason'], o: Partial<CleanupCandidate> = {}): CleanupCandidate => ({ kind: 'topic', name, reason, partitions: 3, ...o });
const group = (name: string, o: Partial<CleanupCandidate> = {}): CleanupCandidate => ({ kind: 'group', name, reason: 'no_members', partitions: 3, ...o });
const report = (candidates: CleanupCandidate[], ctx: Partial<CleanupReport['context']> = {}): CleanupReport => ({
  candidates,
  totals: { candidates: candidates.length, partitions: 0, bytes: 0, by_reason: {} },
  context: { collected_at: AT, cluster_bytes: 100 * GIB, topics_total: 10, topics_partitions: 45, groups_total: 5, groups_incomplete: false, observed_days: 43, offsets_retention_minutes: 60 * 24 * 60, ...ctx },
  kept: [],
  kept_total: 0,
});
const sample = () =>
  prepare(
    report([
      topic('old', 'empty', { since: ago(74), bytes: 2 * GIB }),
      topic('mid', 'idle', { since: ago(62), bytes: 12 * GIB, partitions: 6 }),
      topic('never', 'never_written', { since_at_least_days: 43, bytes: 0 }),
      topic('unread', 'no_reader', { since: ago(9) }),
      group('stock', { since: ago(40) }),
    ]),
    30,
  );

test('the candidates are the topics of the map then the groups', () => {
  assert.deepEqual(candidateRows(sample()).map((r) => r.key), ['topic:mid', 'topic:old', 'topic:never', 'topic:unread', 'group:stock']);
});

test('a bar starts at the last sign, else at the days known since the watch began, else nowhere', () => {
  const m = sample();
  assert.equal(startOf(m, { since: at - 5 * DAY }), at - 5 * DAY);
  assert.equal(startOf(m, { atLeastDays: 43 }), at - 43 * DAY);
  assert.equal(startOf(m, {}), undefined);
});

test('the axis reaches the oldest date and the reading; bars end at the reading and keep their order', () => {
  const f = friezeOf(sample());
  assert.equal(f.from, at - 74 * DAY);
  assert.equal(f.to, at + 20 * DAY); // the group's offsets are erased 20 days after the reading
  assert.ok(Math.abs(f.nowPct - (74 / 94) * 100) < 1e-9);
  assert.deepEqual(f.topics.map((r) => r.item.name), ['old', 'mid', 'never', 'unread']);
  assert.equal(f.topics[0].left, 0);
  for (const r of [...f.topics, ...f.groups]) assert.ok(Math.abs(r.left + r.width - f.nowPct) < 1e-9 && !r.noDate);
  assert.ok(Math.abs(f.delayPct - (44 / 94) * 100) < 1e-9);
  assert.ok(Math.abs((f.observedPct ?? -1) - (31 / 94) * 100) < 1e-9);
});

test('an object with no date at all starts at the left edge and is marked', () => {
  const f = friezeOf(prepare(report([topic('x', 'idle', { bytes: GIB }), topic('y', 'idle', { since: ago(10) })]), 30));
  const x = f.topics.find((r) => r.item.name === 'x')!;
  assert.equal(x.noDate, true);
  assert.equal(x.left, 0);
});

test('a group whose offsets Kafka erases later stretches the axis past the reading', () => {
  const f = friezeOf(prepare(report([group('g', { since: ago(40) })]), 30));
  assert.equal(f.groups[0].item.offsetsErasedAt, at - 40 * DAY + 60 * 24 * 60 * 60_000);
  assert.equal(f.to, at + 20 * DAY);
  assert.ok(f.nowPct < 100);
  assert.equal(f.groups[0].erasePct, 100);
  // Offsets already erased: no mark past the reading.
  const g = friezeOf(prepare(report([group('g', { since: ago(90) })], { observed_days: 100 }), 30));
  assert.equal(g.groups[0].erasePct, undefined);
});

test('nothing is drawn when nothing is proposed', () => {
  const f = friezeOf(prepare(report([topic('t', 'idle', { since: ago(10) })], { observed_days: 12 }), 30)); // too short: nothing proposed
  assert.equal(f.topics.length + f.groups.length, 0);
});

test('the months that start inside the axis are marked', () => {
  const from = Date.UTC(2026, 9, 6);
  const to = Date.UTC(2026, 11, 19);
  const ticks = monthTicks(from, to, (ms) => ((ms - from) / (to - from)) * 100);
  assert.deepEqual(ticks.map((t) => new Date(t.at).toISOString().slice(0, 10)), ['2026-11-01', '2026-12-01']);
});

test('the table keeps the order of the screen, then sorts on a column both ways, the unknown always last', () => {
  const m = sample();
  const names = (c: Parameters<typeof sortMenage>[1], d: 1 | -1) => sortMenage(m, c, d).map((r) => r.name);
  assert.deepEqual(names(null, 1), ['mid', 'old', 'never', 'unread', 'stock']);
  assert.deepEqual(names('name', 1), ['mid', 'never', 'old', 'stock', 'unread']);
  assert.deepEqual(names('name', -1), ['unread', 'stock', 'old', 'never', 'mid']);
  assert.deepEqual(names('since', 1), ['old', 'mid', 'never', 'stock', 'unread']);
  assert.deepEqual(names('size', -1), ['mid', 'old', 'never', 'stock', 'unread']); // 12, 2, 0 GiB, then the size unknown, by name
  assert.deepEqual(names('partitions', -1), ['mid', 'never', 'old', 'unread', 'stock']);
});
