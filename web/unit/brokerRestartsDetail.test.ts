// The column on the right of the tab Restarts: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerRuns } from '../src/lib/api/home';
import type { RestartReady } from '../src/lib/api/operations';
import { caseOf, exportRows } from '../src/pages/broker/restarts/detail.ts';

const ready = (verdict: RestartReady['ready']['verdict'], more: Partial<RestartReady> = {}): RestartReady => ({ unit: '1', kind: 'broker', brokers: [1], at: 9, ready: { verdict, reasons: [], quorum: 'kept', counts: {} }, ...more });
const runs = (phase?: 'away' | 'catching'): BrokerRuns => ({ state: 'live', at: 9, items: [{ left_at: 1, how: 'abrupt' }], ...(phase && { now: { phase, left_at: 1, in_sync: 0, partitions: 3 } }) });

test('the broker away or catching up is said before the answer, for the broker alone', () => {
  assert.equal(caseOf({ by: 'broker', ready: ready('yes'), runs: runs('catching'), lost: false }), 'catching');
  assert.equal(caseOf({ by: 'broker', lost: true }), 'away');
  assert.equal(caseOf({ by: 'rack', ready: ready('yes'), runs: runs('away'), lost: false }), 'yes');
});

test('a wait names what is waited for, the active controller goes last, an unplaced quorum is not a yes', () => {
  const of = (r: RestartReady | undefined) => caseOf({ by: 'broker', ready: r, lost: false });
  assert.equal(of(ready('wait', { stopped: [{ broker: 5 }] })), 'stopped');
  assert.equal(of(ready('wait', { late: [{ broker: 5, partitions: 2 }] })), 'late');
  assert.equal(of(ready('yes', { last: true })), 'mover');
  assert.equal(of(ready('yes', { quorum: { voters: [7], left: [], unknown: [7], need: 1 } })), 'unknown');
  assert.equal(of(undefined), null);
});

test('the export keeps every departure and leaves out what is not measured', () => {
  const [line] = exportRows(runs());
  assert.equal(line!.how, 'abrupt');
  assert.equal(line!.down_ms, undefined);
});

test('a minimum not read is said with what is under it', async () => {
  const { underMin } = await import('../src/pages/broker/restarts/detail.ts');
  const tn = (k: string, n: number) => `${k}:${n}`;
  assert.equal(underMin({ under_min_isr: 0 }, String, tn).value, '0');
  assert.equal(underMin({ under_min_isr: 0, min_unknown: 2 }, String, tn).value, 'impact.minUnread:2');
  assert.equal(underMin({ under_min_isr: 1, min_unknown: 2 }, String, tn).value, 'impact.minUnreadAtLeast:2');
});
