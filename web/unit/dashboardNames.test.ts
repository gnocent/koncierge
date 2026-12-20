// Unit tests of the prefix shared by the names of a block: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { commonPrefix, shortName } from '../src/lib/dashboardNames.ts';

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
