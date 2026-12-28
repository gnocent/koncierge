// The gap of the speed of reading to its usual, beside it in the table of the list of consumer groups: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { deviation } from '../src/lib/usual.ts';

test('39 msg/s against a usual of 60 is a gap of −35 %; 58 against 60 is not told', () => {
  assert.deepEqual(deviation({ value: 60, now: 39, days: 7 }), { state: 'pct', pct: -35, value: 60, now: 39, weekly: false });
  assert.deepEqual(deviation({ value: 60, now: 58, days: 7 }), { state: 'quiet' });
});

test('the column « Lu / produit » of the table carries it, live only', () => {
  const src = readFileSync(new URL('../src/pages/groups/Table.svelte', import.meta.url), 'utf8');
  assert.match(src, /\{#if at === undefined\} <Deviation figure=\{r\.usual\?\.read\} unit="rate" \/>\{\/if\}/);
});
