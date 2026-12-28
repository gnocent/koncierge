// A figure of an alert in words: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AlertMeasure } from '../src/lib/api/alerts';
import { plain, words } from './alertsWords.ts';

const { measureSaid } = await import('../src/lib/alertMeasure.ts');

const NOW = Date.UTC(2026, 11, 23, 3, 30);
const m = (what: string, value: number, unit: string, more: object = {}): AlertMeasure => ({ name: 'eta', what, value, unit, ...more });
const said = (kind: string, measure: AlertMeasure | undefined, total = 1, objects = '') => plain(measureSaid({ kind, total, measures: measure && [measure] }, objects, NOW, words).text);

test('each figure with its unit', () => {
  assert.equal(said('growing_lag', m('age', 720, 's')), '12 min de retard');
  assert.equal(said('growing_lag', m('unread', 1, 'messages')), '1 message non lu');
  assert.equal(said('replicas_out_of_isr', m('partitions', 44, 'partitions')), '44 partitions en retard de copie');
  assert.equal(said('partitions_offline', m('partitions', 1, 'partitions')), '1 partition hors ligne');
  assert.equal(said('disk_full', m('used', 0.96, 'ratio')), 'disque plein à 96 %');
  assert.equal(said('request_threads_saturated', m('idle', 0.04, 'ratio')), 'threads libres à 4 %');
  assert.equal(said('retention_risk', m('erased', 2, 'topics')), '2 topics effacés avant lecture');
  assert.equal(said('retention_risk', m('margin', 7200, 's')), '2 h 00 avant effacement');
  assert.equal(said('cert_expiring', m('until', NOW - 1, 'ms')), 'certificat expiré');
  assert.equal(said('rule_crossed', m('metric', 120, 'messages/s', { metric: 'topic.produce' })), 'topic.produce à 120 msg/s');
  assert.equal(said('rule_crossed', m('metric', 576_000, 's', { metric: 'group.lag_seconds' })), '6 j 16 h de retard');
  assert.equal(said('rule_crossed', m('metric', 2, 'messages', { metric: 'group.lag_messages' })), '2 messages non lus');
  assert.equal(said('rule_crossed', m('metric', 5, 'count', { metric: 'broker.request_queue_size' })), `${words.t('rules.metric.broker.request_queue_size')} à 5`);
});

test('several objects: how many, and the worst', () => {
  assert.equal(said('growing_lag', m('age', 1020, 's'), 5, '5 consumer groups'), '5 en retard, jusqu’à 17 min');
  // The name the server gives to the unread of a consumer group: said as the alerts of the product say it.
  assert.match(said('rule_crossed', m('metric', 38_543_320, 'messages', { metric: 'group.lag_messages' }), 6, '6 consumer groups'), /^6 en retard, jusqu’à 38\s?543\s?320 messages non lus$/);
  assert.equal(said('partitions_offline', m('partitions', 12, 'partitions'), 3, '3 topics'), '3 topics, au pire : 12 partitions hors ligne');
  assert.equal(said('request_threads_saturated', m('idle', 0.04, 'ratio'), 2, '2 brokers'), '2 brokers, au pire : threads libres à 4 %');
});

test('no figure: the name of the kind, said as not measured, never 0', () => {
  const r = measureSaid({ kind: 'growing_lag', total: 3 }, '3 consumer groups', NOW, words);
  assert.deepEqual([r.text, r.measured], ['Retard croissant', false]);
});
