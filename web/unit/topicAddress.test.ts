// Unit tests of the addresses of the tabs of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { topicPartition, readChoice, topicRedirect, writeChoice } from '../src/lib/topics/address.ts';
import { paneQuery } from '../src/lib/topicPanes.ts';

const WIRED = { partitions: 1, config: 1, activity: 1 };

/** The address after the redirection, or null when it stays. */
function moved(query: string, tabs: object = WIRED): string | null {
  const q = new URLSearchParams(query);
  const set = topicRedirect(q, tabs);
  if (!set) return null;
  for (const [k, v] of Object.entries(set)) {
    if (v === null) q.delete(k);
    else q.set(k, v);
  }
  q.sort();
  return decodeURIComponent(q.toString());
}

test('partitions: the old views and the partition', () => {
  assert.equal(moved('tab=partitions&view=placement'), 'tab=partitions');
  assert.equal(moved('tab=partitions&view=balance'), 'by=size&tab=partitions');
  assert.equal(moved('tab=partitions&view=table'), 'form=table&tab=partitions');
  assert.equal(moved('tab=partitions&partition=3'), 'lu=partition:3&tab=partitions');
  assert.equal(moved('tab=partitions&view=table&partition=0&win=24h'), 'form=table&lu=partition:0&tab=partitions&win=24h');
});

test('config: retention and list move, the other views stay', () => {
  assert.equal(moved('tab=config&view=retention'), 'tab=config');
  assert.equal(moved('tab=config&view=list'), 'form=table&tab=config');
  for (const v of ['schemas', 'access', 'masking', 'batches']) assert.equal(moved(`tab=config&view=${v}`), null, v);
});

test('activity: feed, changes, history and the partition; the curves keep theirs', () => {
  assert.equal(moved('tab=activity&view=feed'), 'tab=activity');
  assert.equal(moved('tab=activity&view=old'), 'tab=activity');
  assert.equal(moved('tab=activity&view=changes&marks=all'), 'marks=all&tab=activity');
  assert.equal(moved('tab=activity&view=history'), 'parts=1&tab=activity');
  assert.equal(moved('tab=activity&partition=3'), 'lu=partition:3&parts=1&tab=activity');
  assert.equal(moved('tab=activity&view=history&partition=3'), 'lu=partition:3&parts=1&tab=activity');
  assert.equal(moved('tab=activity&view=curves&partition=3&before=500'), null);
});

test('consumers: the table keeps its form, the drawing of the flow is left', () => {
  const wired = { consumers: 1 };
  assert.equal(moved('tab=consumers&view=table&q=pay', wired), 'form=table&q=pay&tab=consumers');
  assert.equal(moved('tab=consumers&view=flow', wired), 'tab=consumers');
  assert.equal(moved('tab=consumers&lu=group:a:b', wired), null);
});

test('an address that is already new, or of another tab, stays', () => {
  for (const q of ['', 'tab=partitions&by=lag&lu=split', 'tab=config&lu=setting:retention.ms', 'tab=activity&parts=1&lu=partition:2', 'tab=messages&partition=3&view=raw', 'tab=consumers&view=table']) assert.equal(moved(q), null, q);
});

test('a tab that is not wired keeps its old address', () => {
  for (const q of ['tab=partitions&view=table', 'tab=config&view=list', 'tab=activity&partition=3']) {
    assert.equal(moved(q, {}), null, q);
  }
  assert.equal(moved('tab=config&view=list', { partitions: 1 }), null);
});

test('the choice of the address', () => {
  for (const v of ['partition:3', 'split', 'setting:retention.ms', 'change:config:1700', 'messages']) {
    const c = readChoice(v);
    assert.ok(c, v);
    assert.equal(writeChoice(c), v);
  }
  for (const v of [null, '', 'partition:', 'partition:-1', 'partition:x', 'setting:', 'change', 'broker:x', 'split:1']) assert.equal(readChoice(v), null, String(v));
  assert.equal(topicPartition(new URLSearchParams('lu=partition:3')), '3');
  assert.equal(topicPartition(new URLSearchParams('partition=2&lu=partition:3')), '2');
  assert.equal(topicPartition(new URLSearchParams('lu=split')), undefined);
});

test('Messages and Activity take the chosen partition', () => {
  const q = new URLSearchParams('tab=partitions&lu=partition:3');
  assert.equal(paneQuery('messages', q).partition, '3');
  assert.equal(paneQuery('activity', q).partition, '3');
  assert.equal(paneQuery('config', q).partition, undefined);
});

test('the choices of the first two tabs, and the older reader of the first', () => {
  assert.deepEqual(readChoice('group:a:b'), { kind: 'group', key: 'a:b' });
  assert.deepEqual(readChoice('rack:par1-a'), { kind: 'rack', key: 'par1-a' });
  assert.deepEqual(readChoice('kept'), { kind: 'kept' });
  assert.equal(readChoice('broker:x'), null);
  assert.deepEqual(topicRedirect(new URLSearchParams('reader=g'), { summary: 1 }), { reader: null, lu: 'group:g' });
  assert.equal(topicRedirect(new URLSearchParams('reader=g'), {}), null);
});
