// The summary by zone name: columns of 23 or 25 hours, taken as they come: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { auditFigures } from '../src/lib/auditFigures.ts';
import { columnBounds, slotsOf } from '../src/lib/audit.ts';
import { stackOf, type StackWords } from '../src/lib/auditStack.ts';
import type { AuditSummary } from '../src/lib/api/platform.ts';

const H = 3_600_000;
const D = 24 * H;
// Europe/Paris, 24 to 27 October 2026: the 25th lasts 25 hours.
const S = Date.UTC(2026, 9, 23, 22);
const starts = [S, S + D, S + 2 * D + H, S + 3 * D + H];
const summary = {
  from: Date.UTC(2026, 9, 24), to: Date.UTC(2026, 9, 27) - 1, days: 3, clamped: false, counts: true, total: 9, natures: {}, families: {}, actors: [], clusters: [],
  width: D, offset: 0, zone: 'Europe/Paris', retention: { gestures: { days: 30 }, changes: [] },
  columns: starts.map((start, i) => ({ start, total: i === 1 ? 9 : 0, natures: i === 1 ? { gesture: 4, denied: 5 } : {} })),
} as AuditSummary;
const words: StackWords = { when: (ms) => `w${ms}`, at: (ms) => `at${ms}`, nature: (id, n) => `${n} ${id}`, peak: (n, when) => `${n} ${when}` };

test('a column ends where the next one starts: the 25th is 25 hours', () => {
  const slots = slotsOf(summary);
  assert.equal(slots.length, 4);
  assert.equal(slots[1].end - slots[1].start, 25 * H);
  assert.equal(columnBounds(summary, slots[1].start, slots[1].end).to, slots[1].end - 1);
});

test('the stack of a 25-hour day goes to the next start', () => {
  const c = stackOf(summary, words)!.columns[0];
  assert.equal(c.to, starts[2]);
});

test('the refusals curve starts at noon of the first day, so that each cell reads its own day', () => {
  const f = auditFigures({ summary, show: 'all', changesAsked: false, lines: [], retention: null } as never);
  assert.equal(f.deniedFrom * 1000, S + D / 2);
  assert.equal(f.deniedStep * 1000, D);
  assert.deepEqual(f.deniedCells, [0, 5, 0, 0]);
  // A cell of the 26th is read an hour away from the middle of that day at most.
  const at = (i: number) => f.deniedFrom * 1000 + i * f.deniedStep * 1000;
  assert.ok(at(2) >= starts[2] && at(2) < starts[3]);
});
