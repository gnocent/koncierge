// Unit tests of the axis Write over time: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { rebin, sinceColumn, writeColumn, writeLines, writePlan, writeShapes } from '../src/pages/place/map/writeTime.ts';

const grid = (rows: Record<string, (number | null)[]>) => ({ from: 1000, step: 60, cols: 4, speed: false, kind: 'broker_metric', rows: Object.entries(rows).map(([key, cells]) => ({ key, cells })) }) as never;

test('a column with no step and no mean is a hole, never 0; the response is the sum of its two parts', () => {
  const m = grid({ '1|produce_queue_ms': [0.1, null, 0.1, null], '1|produce_local_ms': [0.2, null, 0.2, null], '1|produce_response_queue_ms': [0.1, null, 0.1, null], '1|produce_send_ms': [0.2, null, null, null] });
  const l = writeLines(1, m, null, 10);
  assert.equal(l.cols[1], null);
  assert.ok(Math.abs(l.cols[0]!.steps.response! - 0.3) < 1e-9);
  assert.equal(l.cols[2]!.steps.response, 0.1);
  assert.equal(l.cols[0]!.steps.copies, null);
  assert.equal(l.first, 0);
});

test('without steps the mean time stands for the total, as one layer', () => {
  const l = writeLines(1, grid({ '1|produce_mean_ms': [null, 5, 6, null] }), null, 10);
  assert.deepEqual(l.cols.map((c) => c?.total ?? null), [null, 5, 6, null]);
  assert.ok(l.cols[1]!.whole);
  assert.equal(l.first, 0.25);
  assert.equal(writeLines(2, grid({}), null, 10).first, 1);
});

test('the scale is the same for all brokers: the smallest that holds the longest total', () => {
  const m = grid({ '1|produce_remote_ms': [1, 2, 3, 4], '2|produce_remote_ms': [50, 40, null, 1] });
  assert.equal(writePlan([1, 2], m, null, 10).scale, 60);
  assert.equal(writePlan([1], m, null, 10).scale, 20);
});

test('rebin keeps a hole when nothing is measured in the group', () => {
  assert.deepEqual(rebin([1, 3, null, null, 5, 7], 3), [2, null, 6]);
  assert.deepEqual(rebin([1, 2], 5), [1, 2]);
});

test('the amber piece starts at since, on the step at fault only; a hole cuts the shape', () => {
  const m = grid({ '1|produce_queue_ms': [1, 1, 1, 1], '1|produce_remote_ms': [1, 1, null, 30] });
  const l = writeLines(1, m, grid({ '1|bytes_in': [10, 20, 30, 40] }), 10);
  const { stack, bytes } = writeShapes(l, { x0: 0, x1: 400, base: 40, k: 0.5, below: 8, bytesMax: 40, fault: 'copies', amberFrom: 3 });
  assert.equal(stack.filter((s) => s.amber).length, 1);
  assert.equal(stack.filter((s) => s.step === 'copies' && !s.amber).length, 1, 'cut by the hole');
  assert.equal(bytes.length, 1);
  assert.equal(writeShapes(l, { x0: 0, x1: 400, base: 40, k: 0.5, below: 8, bytesMax: 40, amberFrom: null }).stack.some((s) => s.amber), false);
});

test('sinceColumn: the column of the date, null after the window', () => {
  const p = { from: 1000, step: 60, n: 4 };
  assert.equal(sinceColumn(1000_000 + 130_000, p), 2);
  assert.equal(sinceColumn(1000_000 - 5_000, p), 0);
  assert.equal(sinceColumn(1000_000 + 400_000, p), null);
  assert.equal(sinceColumn(undefined, p), null);
});

test('the pointer reads the total, the longest step and the bytes; nothing for a column that is a hole of all', () => {
  const l = writeLines(1, grid({ '1|produce_queue_ms': [1, null, 1, 1], '1|produce_remote_ms': [9, null, 1, 1] }), grid({ '1|bytes_in': [5, null, null, null] }), 10);
  assert.deepEqual(writeColumn(l, 0), { total: 10, step: 'copies', stepMs: 9, bytes: 5 });
  assert.equal(writeColumn(l, 1), null);
});
