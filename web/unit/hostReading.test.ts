// What the panel of a machine says of its speeds: the ones the server serves for the partitions its members hold; what is not read
// is said, never 0 msg/s. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hostReading } from '../src/lib/topology.ts';

test('a machine says what it reads and what is produced for it', () => {
  assert.deepEqual(hostReading({ read_rate: 3.9, produced_rate: 7.9, rate_known: true }, false), { kind: 'known', read: 3.9, produced: 7.9 });
  assert.deepEqual(hostReading({ read_rate: 0, produced_rate: 0, rate_known: true }, false), { kind: 'known', read: 0, produced: 0 });
});

test('a speed that is not known is not a zero: not measured now, not read again at a date', () => {
  assert.deepEqual(hostReading({ read_rate: 1, produced_rate: 2, rate_known: false }, false), { kind: 'unmeasured' });
  assert.deepEqual(hostReading({ read_rate: 0, produced_rate: 0, rate_known: false }, true), { kind: 'past' });
});
