// What the right column of the Lag tab says of the retention of a partition: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupRetention } from '../src/lib/api/groups.ts';
import { ageTone, closestToLoss, retentionLines, retentionSaid, places, stuckSince } from '../src/pages/group/lag/detail.ts';

const read = (item: Record<string, unknown>, topic: Record<string, unknown> = { retention_ms: 604_800_000 }) =>
  ({ topics: [{ topic: 't', partitions: 1, ...topic }], items: [{ topic: 't', partition: 4, ...item }] }) as unknown as GroupRetention;
const of = { topic: 't', partition: 4, now: 1000, lost: null };

test('not read yet, or not read at all: a reason, never a figure', () => {
  assert.deepEqual(retentionLines(undefined, of), { keep: null, purge: 'reading', loss: 'reading' });
  assert.deepEqual(retentionLines(null, of), { keep: null, purge: 'failed', loss: 'failed' });
});

test('the deletion in messages a second, and the time left before the loss', () => {
  assert.deepEqual(retentionLines(read({ purge_rate: 7200, eta: 1_814_400_000 + 1_000_000 }), of), { keep: 604800, purge: 2, loss: 1_814_400 });
});

test('a compacted topic, one without limit, no loss at this pace, a date that is past', () => {
  assert.equal(retentionLines(read({}, { compacted: true }), of).loss, 'compacted');
  assert.deepEqual(retentionLines(read({}, { retention_ms: -1 }), of), { keep: null, purge: 'unlimited', loss: 'unlimited' });
  assert.equal(retentionLines(read({ no_overrun: true }), of).loss, 'noLoss');
  assert.equal(retentionLines(read({ eta: 500_000 }), of).loss, 'unprojected');
});

test('once messages are lost and no date is given, the line of the loss is left out', () => {
  assert.equal(retentionLines(read({ purge_rate: 3600 }), { ...of, lost: 10 }).loss, null);
});

test('the ink of an age', () => {
  assert.equal(ageTone(null, false), undefined);
  assert.equal(ageTone(2, false), 'ok');
  assert.equal(ageTone(299, true), 'warn');
  assert.equal(ageTone(300, true), 'bad');
});

const said = (status: Parameters<typeof retentionSaid>[0], item: Record<string, unknown>) => retentionSaid(status, item as unknown as GroupRetention['items'][number], 1000);

test('what the retention says in a sentence: resumed, due, and by age the dates between which the loss falls', () => {
  assert.deepEqual(said('resumed', { overrun_seen_at: 500, lost: 3 }), { say: 'resumed', at: 500, lost: 3 });
  assert.deepEqual(said('due', { eta: 900 }), { say: 'due' });
  assert.deepEqual(said('risk', { method: 'age', eta: 2000, eta_late: 3000 }), { say: 'between', from: 2000, to: 3000 });
  // An earliest date that has passed leaves the latest alone.
  assert.deepEqual(said('beyond', { method: 'age', eta: 900, eta_late: 3000 }), { say: 'latest', to: 3000 });
});

test('a loss dated by one moment is told by the line of the loss alone', () => {
  assert.equal(said('beyond', { eta: 5000 }), null);
  for (const status of ['risk', 'danger'] as const) assert.equal(said(status, { overrun_at: 3000 }), null);
});

test('the other states say nothing: a loss is told by its figures, a calm one by the line of the loss', () => {
  for (const status of ['overrun', 'safe', 'compacted', 'short', 'segments', 'past', 'unknown'] as const) assert.equal(said(status, {}), null);
});

test('the partition closest to a loss is looked for among those shown alone', () => {
  const positions = [
    { topic: 'a', partition: 0, retention_left_ms: 10 },
    { topic: 't', partition: 1, retention_left_ms: 900 },
    { topic: 't', partition: 2, retention_left_ms: 500 },
    { topic: 't', partition: 3 },
  ] as unknown as Parameters<typeof closestToLoss>[1];
  const rows = [1, 2, 3].map((partition) => ({ topic: 't', partition }));
  assert.deepEqual(closestToLoss(rows, positions), rows[1]);
  assert.equal(closestToLoss([rows[2]], positions), undefined);
});

test('where the messages of a position are read: one rule for the two tabs', () => {
  const at = (o: object) => places({ commit: 100, end: 90, past: 0, lost: null, ...o }, undefined).map((p) => [p.say, p.extra]);
  assert.deepEqual(at({}), [['position', { offset: 100 }], ['around', { around: 100 }]]);
  assert.deepEqual(at({ lost: 3 }), [['start', { from: 0 }]]);
  assert.deepEqual(at({ past: 10 }), [['end', { around: 90 }]]);
  assert.deepEqual(places({ commit: 100, end: 90, past: 0, lost: null }, 5), []);
});

test('segments too far apart and a past date say why nothing is projected', () => {
  for (const why of ['segments', 'past'] as const) assert.equal(retentionLines(read({ no_projection: why }), of).purge, why);
});

test('a partition that no longer advances says since when', () => {
  const row = { topic: 't', partition: 1, lastAdvance: 500 };
  const summary = { blocked: [{ topic: 't', partition: 1, since: 200_000, no_commit: true }] };
  assert.deepEqual(stuckSince(row, summary), { at: 500, atLeast: false });
  assert.deepEqual(stuckSince({ ...row, lastAdvance: null }, summary), { at: 200, atLeast: true });
  assert.equal(stuckSince({ ...row, lastAdvance: null }, {}), null);
});
