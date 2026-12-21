// Unit tests of the prefix shared by the names of a block: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clusterShortNames, commonPrefix, shortName } from '../src/lib/dashboardNames.ts';

const topics = ['orders.status-changed.v1', 'orders.created.v1', 'orders.created.v0-legacy', 'orders.created.dlq'];

test('the shared prefix is cut after its last separator when the title says it', () => {
  assert.equal(commonPrefix(topics, 'Débit entrant — topics orders'), 'orders.');
  assert.equal(shortName('orders.created.v1', 'orders.'), 'created.v1');
});

test('no prefix when the title does not say it, with one name, or when a name would be left empty', () => {
  assert.equal(commonPrefix(topics, 'Débit entrant'), '');
  assert.equal(commonPrefix(['orders.created.v1'], 'orders'), '');
  assert.equal(commonPrefix(['orders.', 'orders.created'], 'orders'), '');
});

test('a prefix shorter than two characters or without separator is not cut', () => {
  assert.equal(commonPrefix(['a.x', 'a.y'], 'a'), '');
  assert.equal(commonPrefix(['billing', 'billboard'], 'bill'), '');
});

test('the prefix stops at the last separator shared, never inside a word', () => {
  assert.equal(commonPrefix(['order-service-consumer', 'order-analytics-consumer'], 'groups order'), 'order-');
  assert.equal(shortName('payments', 'order-'), 'payments');
});

test('the short name of a cluster is its last segment', () => {
  const m = clusterShortNames(['kafka-prod-par1', 'kafka-prod-lyo2', 'kafka_dev.ams3']);
  assert.equal(m.get('kafka-prod-par1'), 'par1');
  assert.equal(m.get('kafka-prod-lyo2'), 'lyo2');
  assert.equal(m.get('kafka_dev.ams3'), 'ams3');
});

test('two clusters never share a short name: neither gets one', () => {
  const m = clusterShortNames(['eu-prod-main', 'us-prod-main', 'eu-prod-edge']);
  assert.equal(m.has('eu-prod-main'), false);
  assert.equal(m.has('us-prod-main'), false);
  assert.equal(m.get('eu-prod-edge'), 'edge');
});

test('a name with no separator or a segment under two characters has no short name', () => {
  const m = clusterShortNames(['production', 'kafka-prod-a', 'kafka-prod-', 'kafka-prod-par1']);
  assert.equal(m.has('production'), false);
  assert.equal(m.has('kafka-prod-a'), false);
  assert.equal(m.has('kafka-prod-'), false);
  assert.equal(m.get('kafka-prod-par1'), 'par1');
});

test('a list of one cluster gets its short name', () => {
  assert.equal(clusterShortNames(['kafka-prod-par1']).get('kafka-prod-par1'), 'par1');
  assert.equal(clusterShortNames([]).size, 0);
});
