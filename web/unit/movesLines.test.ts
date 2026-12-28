// The lines of a job on the Reassignments screen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { lineCount, linesStale } from '../src/pages/moves/lines.ts';
import { outsideDrawing } from '../src/pages/moves/outsideModel.ts';

test('a job that ends under the eyes has its lines read again', () => {
  const read = { job: 7, at: 1_000, state: 'running' };
  assert.equal(linesStale(read, { id: 7, state: 'done', active: false }, 2_000), true);
  assert.equal(linesStale(read, { id: 7, state: 'running', active: true }, 2_000), false);
  assert.equal(linesStale(read, { id: 7, state: 'running', active: true }, 11_000), true);
  assert.equal(linesStale({ ...read, state: 'done' }, { id: 7, state: 'done', active: false }, 99_000), false);
});

test('a list kept on one reason counts that reason, not every failure', () => {
  const counts = { done: 80, failed: 120 };
  const failures = [{ error: 'a', n: 117 }, { error: 'b', n: 3 }];
  assert.equal(lineCount(counts, 'failed', 'b', failures), 3);
  assert.equal(lineCount(counts, 'failed', undefined, failures), 120);
  assert.equal(lineCount(counts), 200);
});

test('the forms asked from the column are not held in one pane', () => {
  const page = readFileSync(new URL('../src/pages/moves/Moves.svelte', import.meta.url), 'utf8');
  assert.ok(page.indexOf('{#if told && job}') > 0 && page.indexOf('{#if told && job}') < page.indexOf("{#if pane !== 'job'}"));
});

test('a list cut by topic, without the flag, says no rest of a giver', () => {
  const receiver = { broker: 3, host: 'h3', rack: 'a', partitions: 300, moving: 300, pending: 0, done: 0, failed: 0, total_bytes: 30_000, copied_bytes: 400, fresh: false, lost: false };
  const giver = (broker: number) => ({ broker, host: `h${broker}`, rack: 'a', partitions: 150, done: 0, bytes: 15_000, serve_bytes: 0 });
  const d = outsideDrawing({
    moves_at: 1, move_partitions: 300, move_topics: 1, throttle_topics: 0, throttle_replicas: 0, topics: [], brokers: [],
    moves: [{ topic: 't', partitions: 300, parts: [{ partition: 2, adding: [3], removing: [1], to: [2, 3], size: 100, copied: 40 }] }],
    receivers: [receiver], givers: [giver(1), giver(4)],
  } as never)!;
  // Broker 4 has no listed partition: it must not read as done either.
  for (const id of [1, 4]) {
    const mine = d.model.pairs.filter((p) => p.from === id);
    assert.ok(mine.length > 0 && mine.some((p) => p.copied === null), `giver ${id}`);
  }
});
