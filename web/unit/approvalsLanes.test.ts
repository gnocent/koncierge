import assert from 'node:assert/strict';
import { test } from 'node:test';
import { sorted, tally } from '../src/pages/approvals/lanes.ts';
import type { ApprovalRequest } from '../src/lib/api/actions.ts';

const r = (id: number, more: Partial<ApprovalRequest>) => ({ id, state: 'pending', author: 'ana', created: id, expires: 100 - id, destructive: false, ...more }) as ApprovalRequest;

test('the sorts of the lanes: deadline, asking (latest first), author', () => {
  const list = [r(1, { author: 'zoe' }), r(2, { author: 'bob' }), r(3, { author: 'bob' })];
  assert.deepEqual(sorted(list, 'due').map((x) => x.id), [3, 2, 1]);
  assert.deepEqual(sorted(list, 'created').map((x) => x.id), [3, 2, 1]);
  assert.deepEqual(sorted(list, 'author').map((x) => x.id), [3, 2, 1]);
  assert.deepEqual(sorted([r(1, { expires: 1 }), r(2, { expires: 9 })], 'due').map((x) => x.id), [1, 2]);
});

test('the tally of a lane: states in their order, destructive, waiting, and what a person decided', () => {
  const all = [r(1, { state: 'failed', destructive: true }), r(2, {}), r(3, { state: 'executed', author: 'bob', decided_by: 'ana' })];
  const t = tally(all, (x) => x.author === 'ana', 'ana');
  assert.deepEqual(t, { stack: [{ state: 'pending', n: 1 }, { state: 'failed', n: 1 }], waiting: 1, destructive: 1, decided: 1 });
});

test('the table says the counts of a lot, red as soon as one is refused', async () => {
  const { stateCell } = await import('../src/pages/approvals/lanes.ts');
  const r = { kind: 'connector.bulk', state: 'executed' as const, result: JSON.stringify({ items: [{ outcome: 'refused' }, { outcome: 'refused' }] }) };
  assert.deepEqual(stateCell(r, 'Exécutée', ['Faits', 'Refusés', 'En échec'], String), { text: 'Exécutée · Faits 0 · Refusés 2 · En échec 0', tone: 'bad' });
  const ok = { ...r, result: JSON.stringify({ items: [{ outcome: 'done' }] }) };
  assert.equal(stateCell(ok, 'Exécutée', ['F', 'R', 'E'], String).tone, 'ok');
  assert.deepEqual(stateCell({ kind: 'topic.delete', state: 'pending' as const }, 'En attente', ['F', 'R', 'E'], String), { text: 'En attente', tone: 'warn' });
});
