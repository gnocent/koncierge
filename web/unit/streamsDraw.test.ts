// What the drawings of the Streams screens share: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { areaOf, bare } from '../src/lib/streamsDraw.ts';
import type { StreamSeries } from '../src/lib/api/ecosystem.ts';

const words = (key: string, vars: Record<string, string | number>) => `${key}:${vars.n}`;

test('a name once the application, the operator and the zeros are gone', () => {
  assert.equal(bare('app-KSTREAM-AGGREGATE-STATE-STORE-0000000009-repartition', 'app', words), 'sdraw.repartition:0009');
  assert.equal(bare('app-orders-store-changelog', 'app', words), 'orders-store');
  assert.equal(bare('app-by-key-repartition', 'app', words), 'by-key-repartition');
  // Only the prefix goes: the name of the application inside a store name stays.
  assert.equal(bare('a-data-a-store-changelog', 'a', words), 'data-a-store');
});

const series = (step: number, n: number): StreamSeries => ({ from: 1_000_000, step, lag: Array.from({ length: n }, (_, i) => (i === n - 2 ? null : i)), behind: Array.from({ length: n }, () => null) });
const day = series(900, 96), hours = series(14400, 90);

test('the cells of a period: the day up to 24 h, the hours beyond, the holes kept', () => {
  const h = areaOf(day, hours, '1h')!;
  assert.deepEqual([h.step, h.lag, h.behind.length], [900, [92, 93, null, 95], 4]);
  assert.equal(h.from, 1_000_000 + 92 * 900_000);
  assert.equal(areaOf(day, hours, '24h')!.lag.length, 96);
  assert.equal(areaOf(day, hours, '7d')!.lag.length, 42);
  assert.equal(areaOf(day, hours, '15d')!.lag.length, 90);
});

test('a series that is not served is not measured, never a flat zero', () => {
  assert.equal(areaOf(null, hours, '6h'), null);
  assert.equal(areaOf(day, undefined, '7d'), null);
  // A history shorter than the period is shown as it is.
  assert.equal(areaOf(series(900, 10), hours, '6h')!.lag.length, 10);
});
