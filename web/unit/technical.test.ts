import assert from 'node:assert/strict';
import { test } from 'node:test';
import { topicsAll, topicsOf } from '../src/lib/technical.ts';

test('the topics of the cluster leave the technical ones apart, and the phrase writes its numbers with the thousands', () => {
  assert.equal(topicsOf(12, 2).n, 10);
  assert.equal(topicsOf(1, 3).n, 0);
  const tn = (key: string, n: number, vars: Record<string, string | number> = {}) => `${key}:${n}:${Object.values(vars).join('|')}`;
  assert.equal(topicsOf(12, 0, tn).tip, undefined);
  const tip = topicsOf(12345, 2345, tn, (n) => `<${n}>`).tip!;
  assert.ok(tip.includes('|<2345>') && tip.includes('<10000>'), tip);
});

test('the topics of an object are all of them, and the bubble says how many are technical', () => {
  const tn = (key: string, n: number, vars: Record<string, string | number> = {}) => `${key}:${n}:${Object.values(vars).join('|')}`;
  assert.equal(topicsAll(0, 7).n, 0);
  assert.equal(topicsAll(84, 7).n, 84);
  assert.equal(topicsAll(7, 7, tn, (n) => `<${n}>`).tip, 'tech.in:7:<7>');
  assert.equal(topicsAll(7, 0, tn).tip, undefined);
});
