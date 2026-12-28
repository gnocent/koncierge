import { test } from 'node:test';
import assert from 'node:assert/strict';
import { askedPlace, brokersSaid, understood, withoutWords } from '../src/pages/flow/understood.ts';

const say = (k: string, v: Record<string, string>) => `${k}:${Object.values(v).join('|')}`;

test('a place is one token with its brokers, or its rack when they are exactly its own', () => {
  const brokers = understood({ search: { places: ['dc-a'], brokers: [1, 2, 3, 4] } }, say);
  assert.deepEqual(brokers, [{ id: 'read:place', title: 'flowp.broker.names:1, 2, 3, 4', words: ['dc-a'] }]);
  assert.equal(understood({ search: { places: ['broker 3'], brokers: [3] } }, say)[0].title, 'flowp.broker.name:3');
  const rack = understood({ search: { places: ['dc-a'], brokers: [1, 2] }, asked_rack: 'dc-a' }, say);
  assert.equal(rack[0].title, 'flowp.broker.rackZoom:dc-a');
  // The word of the machine, when its brokers are also those of the rack: it is the machine that is named.
  const both = { asked_rack: 'dc-a', asked_host: 'kafka-7' };
  assert.equal(understood({ search: { places: ['kafka-7'], brokers: [1, 2] }, ...both }, say)[0].title, 'flowp.broker.hostZoom:kafka-7');
  assert.equal(understood({ search: { places: ['dc'], brokers: [1, 2] }, ...both }, say)[0].title, 'flowp.broker.rackZoom:dc-a');
});

test('several brokers are named by their machine when the link says so, or when they are no rack', () => {
  const both = { asked_rack: 'dc-a', asked_host: 'kafka-7' };
  assert.deepEqual(askedPlace(both), { kind: 'rack', name: 'dc-a' });
  assert.deepEqual(askedPlace(both, 'host:kafka-7'), { kind: 'host', name: 'kafka-7' });
  // The name of the address counts only when the server says the same of these brokers.
  assert.deepEqual(askedPlace(both, 'host:kafka-8'), { kind: 'rack', name: 'dc-a' });
  assert.deepEqual(askedPlace({ asked_host: 'kafka-7' }), { kind: 'host', name: 'kafka-7' });
  assert.equal(askedPlace({}, 'host:kafka-7'), undefined);
  assert.equal(brokersSaid({}, '1,2', say, 'host:kafka-7'), 'flowp.broker.names:1, 2');
  assert.equal(brokersSaid(undefined, '3', say), 'flowp.broker.name:3');
});

test('each consumer and each connector is a token named by its word; names and unknown words are none', () => {
  const out = understood({ search: { names: ['orders'], consumers: ['app-1'], connectors: ['jdbc'], unknown: ['zz'] } }, say);
  assert.deepEqual(out.map((o) => [o.id, o.title]), [['read:consumer:app-1', 'app-1'], ['read:connector:jdbc', 'jdbc']]);
  assert.deepEqual(understood({}, say), []);
});

test('the cross takes out the word read, not the others', () => {
  assert.equal(withoutWords('Orders broker 3 APP-1', ['broker 3']), 'Orders APP-1');
  assert.equal(withoutWords('orders app-1', ['app-1']), 'orders');
  assert.equal(withoutWords('orders', ['orders']), '');
});
