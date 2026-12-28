// The columns of the line "Gestes" stacked by nature, and the hour of the most refusals: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { PEAK_FROM, stackOf, summaryQueryOf, type StackWords } from '../src/lib/auditStack.ts';
import type { AuditSummary } from '../src/lib/api/platform.ts';

const H = 3_600_000;
const words: StackWords = { when: (ms) => `w${ms / H}`, at: (ms) => `at${ms / H}`, nature: (id, n) => `${n} ${id}`, peak: (n, when) => `${n} refus vers ${when}` };
const summary = (columns: AuditSummary['columns'], over: Partial<AuditSummary> = {}): AuditSummary =>
  ({ from: 0, to: 4 * H - 1, days: 1, clamped: false, counts: true, total: 99, natures: {}, families: {}, actors: [], clusters: [], width: H, offset: 0, columns, retention: { gestures: { days: 30 }, changes: [] }, ...over }) as AuditSummary;

test('each column is stacked gestures, reads, changes seen, then refusals on top, in the order of the summary', () => {
  const s = stackOf(summary([{ start: H, total: 15, natures: { denied: 3, gesture: 4, read: 7, change: 1 } }]), words)!;
  assert.deepEqual(s.columns[0].parts.map((p) => p.id), ['gesture', 'read', 'change', 'denied']);
  assert.equal(s.columns[0].total, 15);
  assert.equal(s.columns[0].title, 'w1 : 4 gesture, 7 read, 1 change, 3 denied');
});

test('empty hours draw nothing, and a nature of zero is not a part', () => {
  const s = stackOf(summary([{ start: 0, total: 2, natures: { gesture: 2, denied: 0 } }]), words)!;
  assert.equal(s.columns.length, 1);
  assert.deepEqual(s.columns[0].parts, [{ id: 'gesture', n: 2 }]);
});

test('the peak is the hour with the most refusals, from five of them', () => {
  const s = stackOf(summary([{ start: H, total: 6, natures: { denied: 14 - 9 } }, { start: 2 * H, total: 14, natures: { denied: 14 } }, { start: 3 * H, total: 8, natures: { denied: 8 } }]), words)!;
  assert.equal(s.peak?.text, '14 refus vers at2.5');
  assert.equal(PEAK_FROM, 5);
});

test('four refusals are no peak', () => {
  assert.equal(stackOf(summary([{ start: 0, total: 4, natures: { denied: 4 } }]), words)!.peak, undefined);
});

test('a summary that counts nothing by hour, or no entry, gives no column', () => {
  assert.equal(stackOf(summary([{ start: 0, total: 1, natures: { gesture: 1 } }], { counts: false }), words), null);
  assert.equal(stackOf(summary([], { total: 0 }), words), null);
});

test('the summary of a journal is asked under its filters, with the changes the collection saw', () => {
  const q = summaryQueryOf('{"actor":["ana"],"q":["x"]}', { from: 1, to: 2 }, 'prod');
  assert.deepEqual(q, { actor: ['ana'], q: ['x'], from: 1, to: 2, cluster: ['prod'], changes: true });
  assert.deepEqual(summaryQueryOf('{}', { from: 1, to: 2 }), { from: 1, to: 2, changes: true });
});
