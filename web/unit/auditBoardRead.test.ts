// What the drawing of the Audit reads: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AuditGestures } from '../src/lib/api/platform';
import { readBoard } from '../src/pages/audit/read.ts';

const HOUR = 3_600_000;
const answer = (more: object) => ({ from: 0, to: 24 * HOUR, people: 4, natures: {}, rows: [{ total: 30, items: [] }], moment: { from: 2 * HOUR, to: 3 * HOUR, entered: { entry: 1, at: 2 * HOUR }, links: [] }, ...more }) as unknown as AuditGestures;

test('a row listed in part is asked again with the frame, and the head is read without what is shown', async () => {
  const asked: Record<string, unknown>[] = [];
  const got = await readBoard(async (q) => (asked.push(q), answer({ total: q.show ? 1 : 2 })), { show: 'denied' }, 'actor');
  assert.deepEqual([asked[1].focus_from, asked[1].focus_to], [2 * HOUR - 20 * 60_000, 2 * HOUR + 20 * 60_000]);
  assert.equal(asked[2].show, undefined);
  assert.deepEqual([got.answer.total, got.all.total], [1, 2]);
});

test('the head is read without the filters of the lines, the pills without what is shown only', async () => {
  const asked: Record<string, unknown>[] = [];
  const got = await readBoard(async (q) => (asked.push(q), answer({ total: q.actor ? 1 : 40 })), { actor: 'bob', q: 'x', kind: ['topics'], object: 'o', show: 'denied' }, 'actor');
  assert.deepEqual([got.answer.total, got.all.total, got.lines.total], [1, 40, 1]);
  const bare = asked.find((q) => !q.actor)!;
  assert.deepEqual([bare.object, bare.q, bare.kind, bare.show], [undefined, undefined, undefined, undefined]);
});
