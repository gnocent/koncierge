import { test } from 'node:test';
import assert from 'node:assert/strict';
import { bolded, breakable, held, loose, measured } from '../src/lib/boldNames.ts';

test('a sentence is cut around the names it says', () => {
  assert.deepEqual(bolded('move web.raw to broker 1, now', ['web.raw', 'broker 1']), ['move ', 'web.raw', ' to ', 'broker 1', ', now']);
  assert.deepEqual(bolded('Move from broker-1 to broker-2.', ['broker-1', 'broker-2']), ['Move from ', 'broker-1', ' to ', 'broker-2', '.']);
  assert.deepEqual(bolded('Cut a.b on the disk.', ['a.b', '', null, undefined]), ['Cut ', 'a.b', ' on the disk.']);
  assert.deepEqual(bolded('nothing to do.', []), ['nothing to do.']);
});

test('a name is not found inside a longer one', () => {
  assert.deepEqual(bolded('stop broker 12', ['broker 1']), ['stop broker 12']);
  assert.deepEqual(bolded('open orders.v2 of orders', ['orders', 'orders.v2']), ['open ', 'orders.v2', ' of ', 'orders', '']);
});

test('a name goes to the next line after a dot, a dash or an underscore', () => {
  assert.deepEqual(breakable('web.click-stream_raw.v1'), ['web.', 'click-', 'stream_', 'raw.', 'v1']);
  assert.deepEqual(breakable('orders'), ['orders']);
  assert.deepEqual(breakable('__consumer_offsets'), ['__consumer_', 'offsets']);
  assert.deepEqual(breakable('a.-b__c'), ['a.-', 'b__', 'c']);
});

test('a figure keeps its unit on its line', () => {
  assert.equal(measured('more than 24 / h, 3 min, 12 %'), 'more than 24\u00a0/\u00a0h, 3\u00a0min, 12\u00a0%');
  assert.equal(measured('broker 1 and 2'), 'broker 1\u00a0and 2');
});

test('a sign that a space comes before never starts a line', () => {
  assert.equal(held('Restart it : about 1 min ; then wait ?'), 'Restart it\u00a0: about 1 min\u00a0; then wait\u00a0?');
  assert.equal(held('Its topics ↗'), 'Its topics\u00a0↗');
  assert.equal(held('the rule « late reader » rings !'), 'the rule «\u00a0late reader\u00a0» rings\u00a0!');
  assert.equal(held('at 10:30, a:b'), 'at 10:30, a:b');
});

test('a duration of two units stays on one line', () => {
  assert.equal(measured('jusqu’à 6 j 4 h'), 'jusqu’à 6\u00a0j\u00a04\u00a0h');
  assert.equal(measured('3 min 20 s'), '3\u00a0min\u00a020\u00a0s');
});

test('a text to paste leaves with ordinary spaces', () => {
  assert.equal(loose(held('Restart it : now ?')), 'Restart it : now ?');
});
