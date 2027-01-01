import { test } from 'node:test';
import assert from 'node:assert/strict';
import { beside, kindRows, pastCurve, places, readable, steps } from '../src/pages/events/tall.ts';
import type { LanesRead } from '../src/lib/api/chronicle.ts';

const answer = {
  step_ms: 100, focus: { from: 0, to: 10, step_ms: 5 },
  events: {
    total: 3, severities: {},
    told: [{ ts: 1, type: 'offsets_rewound', level: 'warn', subject: 'pay', count: 1 }, { ts: 2, type: 'partition_offline', level: 'severe', subject: 't-0', count: 2 }],
    kinds: [{ kind: 'partitions', total: null, cells: [] }, { kind: 'groups', total: 3, cells: [[0, 3, 0, 1, 0]], inner: [[2, 1, 0, 0, 0]] }],
  },
} as unknown as LanesRead;

test('a row for each kind, with what is told of it', () => {
  const [p, g] = kindRows(answer);
  assert.deepEqual([p.total, p.told.map((x) => x.subject)], [null, ['t-0']]);
  assert.deepEqual([g.cells, g.inner[0].step, g.told[0].subject], [[{ at: 0, step: 100, n: 3, expected: 0, warn: 1, bad: 0 }], 5, 'pay']);
});

test('the rows fill the lane, the told kinds of a cause taller', () => {
  const [a, b] = places(['brokers', 'topics'], 100, 36 + 197, true);
  assert.deepEqual([a.y, Math.round(a.h), Math.round(b.y), Math.round(b.h)], [132, 125, 257, 72]);
});

test('the steps of the missing copies', () => {
  assert.deepEqual(steps([[2, 4], [5, 1]], 1, 9), [[1, 0], [2, 0], [2, 4], [5, 4], [5, 1], [9, 1]]);
  assert.deepEqual(steps([[2, 4], [5, 0]], 1, 9).at(-1), [5, 0]);
});

test('the words of a cause near the end of the frame are written before it, and a few letters are not written', () => {
  assert.deepEqual(beside(200, 300, 100, 1000), { x: 346, anchor: 'start', room: 648 });
  assert.deepEqual(beside(200, 900, 100, 1000), { x: 894, anchor: 'end', room: 788 });
  assert.deepEqual(beside(200, 150, 100, 300), { x: 196, anchor: 'start', room: 98 });
  assert.equal(readable('3…', '33 partitions'), false);
  assert.equal(readable('ledger…yer', 'ledger-replayer'), true);
});

test('the words go past the end of the curve when they fit, not over it', () => {
  assert.deepEqual(pastCurve(200, 400, 346, 1000), { x: 414, anchor: 'start', room: 582 });
  assert.deepEqual(pastCurve(200, 100, 346, 1000), { x: 346, anchor: 'start', room: 650 });
  assert.equal(pastCurve(200, 900, 346, 1000), null);
  assert.equal(pastCurve(200, 1000, 346, 1000), null);
});
