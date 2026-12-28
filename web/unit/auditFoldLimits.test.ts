// The throttle of a reassignment folds with its changes of replicas: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AuditEntry } from '../src/lib/api/platform';
import { fold } from '../src/lib/audit.ts';

let n = 0;
const change = (type: string, object: string, job?: number): AuditEntry => ({ id: 0, ts: 1000 - ++n, actor: '', action: `change.${type}`, target: `c/${object}`, change_id: `c/w/${n}`, job }) as unknown as AuditEntry;
const replicas = (p: number, job?: number) => change('replicas_changed', `orders/${p}`, job);
const topic = (job?: number) => change('topic_config_changed', 'orders', job);
const broker = (job?: number) => change('broker_config_changed', '3', job);
const shape = (items: AuditEntry[]) => fold(items).map((r) => (r.series ? [r.series.job, r.series.changes.length, r.series.replicas, r.series.limits, r.series.partitions] : r.e.action));

test('the limits of a job fold with its replicas, whatever their order', () => {
  assert.deepEqual(shape([topic(1), replicas(0, 1), broker(1), replicas(1, 1), topic(1)]), [[1, 5, 2, 3, 2]]);
  assert.deepEqual(shape([topic(1), broker(1)]), [[1, 2, 0, 2, 0]]);
});

test('another job or an unknown author cuts the fold', () => {
  assert.deepEqual(shape([replicas(0, 1), topic(1), topic(2), broker(), replicas(1, 1), replicas(2, 1)]), [
    [1, 2, 1, 1, 1],
    'change.topic_config_changed',
    'change.broker_config_changed',
    [1, 2, 2, 0, 2],
  ]);
});
