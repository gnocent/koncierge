// What the detail of a job and its table by broker read from the progress.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { MoveBrokerLoad, MoveProgress, MoveSample } from '../src/lib/api/actions.ts';
import { brokerRows, curveCells, goingFor, hourRate } from '../src/pages/moves/model.ts';

const MIN = 60_000;
const at = (min: number, copied: number, o: Partial<MoveSample> = {}): MoveSample => ({ at: min * MIN, copied, running: true, receivers: 1, rate: 0, ...o });
const progress = (o: Partial<MoveProgress> = {}): MoveProgress => ({ copied: 0, to_copy: 100, bytes_known: true, throttle: 0, samples: [], ...o });

test('the speed of the last hour, or of what the job has lived when it is younger', () => {
  assert.deepEqual(hourRate(progress({ samples: [at(0, 0), at(30, 100), at(90, 3700)] })), { rate: 1, span: 60 * MIN });
  assert.deepEqual(hourRate(progress({ samples: [at(0, 0), at(10, 600)] })), { rate: 1, span: 10 * MIN });
  assert.equal(hourRate(progress({ samples: [at(0, 0)] })), null);
  // Sizes not read, or a broker set aside: not measured, never 0.
  assert.equal(hourRate(progress({ bytes_known: false, samples: [at(0, 0), at(10, 600)] })), null);
  assert.equal(hourRate(progress({ copied_at_least: true, samples: [at(0, 0), at(10, 600)] })), null);
  assert.equal(hourRate(progress({ samples: [at(0, 0), at(10, 600, { muted: 1 })] })), null);
});

test('the curve takes the last reading of each slice, and nothing before the first', () => {
  const c = curveCells([at(2, 10), at(3, 30)], 0, 4)!;
  assert.deepEqual(c.cells, [null, null, 10, 30]);
  assert.equal(c.step, 45);
  assert.equal(curveCells([at(2, 10)], 0, 4), null);
});

test('how long the job is going for, and whether it is past its estimate', () => {
  const job = { created: 0, estimate_low_s: 60, estimate_high_s: 120 };
  assert.deepEqual(goingFor(job, 180_000), { ms: 180_000, late: true });
  assert.deepEqual(goingFor(job, 100_000), { ms: 100_000, late: false });
  assert.equal(goingFor(job, undefined), null);
  assert.equal(goingFor({ created: 0 }, 100_000), null);
});

test('a job by broker: what each still has to receive and to send', () => {
  const rec = { broker: 2, host: 'h', rack: 'b', partitions: 3, moving: 1, pending: 1, done: 1, failed: 0, total_bytes: 300, copied_bytes: 100, fresh: false, lost: false };
  const give = { broker: 1, host: 'h', rack: 'a', partitions: 3, done: 1, bytes: 300, serve_bytes: 0 };
  const load: MoveBrokerLoad = { broker: 2, receive_bytes: 200, send_bytes: 0, receiving: 1, giving: 0 };
  const rows = brokerRows(progress({ receivers: [rec], givers: [give], brokers: [load] }));
  assert.deepEqual(rows.map((r) => [r.broker, r.rack, r.done, r.partitions, r.copied, r.receive, r.send, r.receiving]), [
    [1, 'a', null, null, null, 0, 0, 0],
    [2, 'b', 1, 3, 100, 200, 0, 1],
  ]);
  // Without the sizes, no byte is a figure.
  const blind = brokerRows(progress({ bytes_known: false, receivers: [rec], brokers: [load] }))[0];
  assert.deepEqual([blind.copied, blind.receive, blind.send, blind.receiving], [null, null, null, 1]);
  // A job that is over says no load.
  assert.equal(brokerRows(progress({ receivers: [rec] }))[0].receive, undefined);
});

test('no speed of the last hour while the sizes are not read', () => {
  const samples = [at(0, 0), at(10, 600)];
  for (const state of ['interrupted', 'partial'] as const) assert.equal(hourRate(progress({ samples, eta: { state, rate: 0, rate_per_receiver: 0, receivers: 1, window_s: 0 } })), null, state);
});

test('bytes to send with no known leader: no broker is said to have nothing left to send', () => {
  const rows = brokerRows(progress({ receivers: [], send_unknown_bytes: 50, brokers: [{ broker: 1, send_bytes: 0 } as MoveBrokerLoad, { broker: 2, send_bytes: 30 } as MoveBrokerLoad] }));
  assert.deepEqual(rows.map((r) => [r.send, r.sendAtLeast]), [[null, true], [30, true]]);
});
