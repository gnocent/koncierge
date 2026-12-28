import { test, expect } from '@playwright/test';
import { streamEtat } from '../src/lib/streams';

// The state of a Kafka Streams application: pure functions, no server.

test('the state of an application: stopped, then an anomaly, then an old reading, then a lag that rises, else nothing to report', () => {
  const base = { anomalies: [], members: 3, instances: { known: true }, lags: [{ rising: false }] } as never;
  expect(streamEtat(base, false)).toEqual({ niveau: 'ok', why: 'ok' });
  expect(streamEtat({ ...(base as object), lags: [{ rising: true }] } as never, false).why).toBe('rising');
  expect(streamEtat(base, true)).toEqual({ niveau: 'warn', why: 'stale' });
  expect(streamEtat({ ...(base as object), anomalies: [{}] } as never, true).why).toBe('anomaly');
  expect(streamEtat({ ...(base as object), members: 0 } as never, true)).toEqual({ niveau: 'bad', why: 'stopped' });
  // Members that were not read are not a stop.
  expect(streamEtat({ ...(base as object), members: 0, instances: { known: false } } as never, false).why).toBe('ok');
});
