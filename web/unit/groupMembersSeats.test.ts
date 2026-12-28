// The labels in front of the empty seat: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Row } from '../src/lib/groupModel.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { seats, worst } = await import('../src/pages/group/members/seats.ts');

const row = (partition: number, o: Partial<Row> = {}) => ({ key: `orders|${partition}`, topic: 'orders', partition, member: null, host: null, lag: 0, ...o }) as Row;

test('ten labels at most: the last one stands for the others', () => {
  const few = seats([row(0), row(1)]);
  assert.deepEqual([few.shown.map((r) => r.partition), few.more], [[0, 1], 0]);
  const ten = seats(Array.from({ length: 10 }, (_, i) => row(i)));
  assert.deepEqual([ten.shown.length, ten.more], [10, 0]);
});

test('beyond ten, the nine with the most left to read, in the order of the partitions', () => {
  const s = seats(Array.from({ length: 14 }, (_, i) => row(i, { lag: i === 0 ? 100 : i })));
  assert.deepEqual([s.shown.map((r) => r.partition), s.more], [[0, 6, 7, 8, 9, 10, 11, 12, 13], 5]);
});

test('the partition that waits the most', () => {
  assert.equal(worst([row(0, { lag: 3 }), row(1, { lag: 9 }), row(2, { lag: null })])?.partition, 1);
  assert.equal(worst([]), null);
});

test('what is deleted is not left to read', () => {
  assert.equal(worst([row(0, { lag: 100, lost: 99 }), row(1, { lag: 50 })])?.partition, 1);
  const s = seats(Array.from({ length: 11 }, (_, i) => row(i, i ? { lag: 10 + i } : { lag: 1000, lost: 1000 })));
  assert.ok(!s.shown.some((r) => r.partition === 0));
});
