// The link of a problem of the cluster: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { linkName } from '../src/pages/place/map/problemLink.ts';

const broker = (id: string) => `Broker ${id}`;

test('a link that leads to a broker says which object the number is', () => {
  assert.equal(linkName('/c/agents/b/3', '3', broker), 'Broker 3');
});

test('a machine, a mount point, a topic or a directory keeps its own name', () => {
  assert.equal(linkName('/c/agents/m/kafka-b', 'kafka-b /data/broker-5', broker), 'kafka-b /data/broker-5');
  assert.equal(linkName('/c/demo/t/orders', 'orders', broker), 'orders');
  assert.equal(linkName('/c/demo/b/2', '/data/broker-2', broker), '/data/broker-2');
});
