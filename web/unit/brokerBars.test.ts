import test from 'node:test';
import assert from 'node:assert/strict';
import { brokerBars } from '../src/components/topology/brokerBars.ts';

const b = (id: number, coordinated: number, commits_rate?: number) => ({ id, coordinated, commits_rate }) as never;
const say = (x: { id: number }, v: number | undefined) => `${x.id}:${v}`;

test('one bar per broker, by number, this one marked', () => {
  const bars = brokerBars([b(2, 3), b(1, 0), b(3, 1)], 2, (x: any) => x.coordinated, say);
  assert.deepEqual(bars.map((x) => [x.id, x.v, x.me, x.label]), [[1, 0, false, '1'], [2, 3, true, '2'], [3, 1, false, '3']]);
});

test('a figure not known stays undefined, and nothing is drawn when no broker has one', () => {
  const some = brokerBars([b(1, 0, 5), b(2, 0)], 1, (x: any) => x.commits_rate, say);
  assert.equal(some[1].v, undefined);
  assert.deepEqual(brokerBars([b(1, 0), b(2, 0)], 1, (x: any) => x.commits_rate, say), []);
});

test('above 24 brokers: the 11 busiest and this one, no number', () => {
  const all = Array.from({ length: 30 }, (_, i) => b(i + 1, i));
  const bars = brokerBars(all, 1, (x: any) => x.coordinated, say);
  assert.equal(bars.length, 12);
  assert.ok(bars.some((x) => x.me) && bars.every((x) => x.label === ''));
  assert.ok(bars.filter((x) => !x.me).every((x) => x.v! >= 19));
});

test('a single broker has nothing to compare with', () => {
  assert.deepEqual(brokerBars([b(1, 2)], 1, (x: any) => x.coordinated, say), []);
});
