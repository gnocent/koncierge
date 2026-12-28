import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pageOf } from '../src/lib/objectPage.ts';

const at = (address: string, lu: string) => {
  const [path, query] = address.split('?');
  const page = pageOf(path, new URLSearchParams(query), lu);
  return page && page.path + (page.query ? `?${new URLSearchParams(page.query)}` : '');
};

test('a thing opens its page from the screens of the same menu', () => {
  assert.equal(at('/c/k/org?tab=topics', 'topic:a.b'), '/c/k/t/a.b');
  assert.equal(at('/c/k/org?tab=groups&by=host', 'group:g 1'), '/c/k/g/g%201');
  assert.equal(at('/c/k/flow?group=g', 'group:g'), '/c/k/g/g');
  assert.equal(at('/c/k/spread', 'broker:3'), '/c/k/b/3');
  assert.equal(at('/c/k/moves?broker=3', 'machine:kafka-a'), '/c/k/m/kafka-a');
  assert.equal(at('/c/k/connect', 'connector:main/s3'), '/c/k/connect/main/s3');
  assert.equal(at('/c/k/streams', 'app:orders'), '/c/k/streams/orders');
});

test('a page of another menu is not opened by a click: its link in the column says where it leads', () => {
  assert.equal(at('/c/k/org?tab=groups&by=topic', 'topic:a'), null);
  assert.equal(at('/c/k/flow', 'broker:3'), null);
  assert.equal(at('/c/k/t/a?tab=consumers', 'group:g'), null);
  assert.equal(at('/c/k/b/3?tab=replicas', 'topic:a'), null);
  assert.equal(at('/c/k/alerts', 'broker:3'), null);
});

test('a family opens on its topics, from the families only', () => {
  assert.equal(at('/c/k/org', 'family:orders'), '/c/k/org?tab=topics&family=orders');
  assert.equal(at('/c/k/org?tab=topics&family=orders', 'family:orders'), null);
  assert.equal(at('/c/k/org?tab=groups', 'family:orders'), null);
});

test('what has no page, a fold, the screen in view and an address without a cluster open nothing', () => {
  for (const lu of ['partition:3', 'fold:late', 'member:m', 'setting:x', 'team:a', '12', 'topic:', ':a', '']) assert.equal(at('/c/k/org?tab=topics', lu), null, lu);
  assert.equal(at('/c/k/t/a', 'topic:a'), null);
  assert.equal(at('/c/k/rack/a', 'rack:a'), null);
  assert.equal(at('/', 'topic:a'), null);
});
