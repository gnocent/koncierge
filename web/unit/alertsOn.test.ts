import assert from 'node:assert/strict';
import { test } from 'node:test';
import { about, aboutAny, onParam, parseOn } from '../src/lib/alertsOn.ts';

test('the objects of an address, written and read back', () => {
  const on = [{ kind: 'topic' as const, name: 'orders' }, { kind: 'group' as const, name: 'a, b:c 100%' }];
  assert.deepEqual(parseOn(onParam(on)), on);
  assert.deepEqual(parseOn(new URLSearchParams(new URLSearchParams({ on: onParam(on) }).toString()).get('on')), on);
});

test('what an address does not say well is left out', () => {
  assert.deepEqual(parseOn(null), []);
  assert.deepEqual(parseOn('disk:3,broker:,broker,:3,group:100%'), [{ kind: 'group', name: '100%' }]);
});

test('an alert is about the objects it names', () => {
  const late = { kind: 'growing_lag', object: { kind: 'group' }, items: ['billing', 'audit'] };
  assert.ok(about(late, { kind: 'group', name: 'audit' }));
  assert.ok(!about(late, { kind: 'group', name: 'aud' }), 'a part of a name is another object');
  assert.ok(about({ kind: 'connector_failed', subject: 'main/s3', object: { kind: 'connector', name: 'main/s3' } }, { kind: 'connector', name: 'main/s3' }));
});

test('a number is a broker where the alert lists brokers, and never a topic there', () => {
  const full = { kind: 'disk_full', object: { kind: 'cluster' }, items: ['1', '3'] };
  assert.ok(about(full, { kind: 'broker', name: '3' }));
  assert.ok(!about(full, { kind: 'broker', name: '2' }));
  assert.ok(!about(full, { kind: 'topic', name: '3' }));
});

test('a broker out of the ISR is about itself and about the topics it holds', () => {
  const out = { kind: 'replicas_out_of_isr', subject: '5', object: { kind: 'broker', name: '5' }, items: ['orders', 'payments'] };
  assert.ok(about(out, { kind: 'broker', name: '5' }));
  assert.ok(about(out, { kind: 'topic', name: 'orders' }));
  assert.ok(!about(out, { kind: 'topic', name: '5' }));
});

test('a machine is known by the start of the name of its disks and of its listeners', () => {
  const disk = { kind: 'host_disk_full', object: { kind: 'cluster' }, items: ['kafka-a /data/broker-1', 'kafka-ab /data/broker-2'] };
  assert.ok(about(disk, { kind: 'host', name: 'kafka-a' }));
  assert.ok(!about({ ...disk, items: ['kafka-ab /data/broker-2'] }, { kind: 'host', name: 'kafka-a' }));
  assert.ok(about({ kind: 'cert_expiring', items: ['kafka-a:9093'] }, { kind: 'host', name: 'kafka-a' }));
});

test('no object asked for keeps every alert, several keep those of any', () => {
  const late = { kind: 'growing_lag', object: { kind: 'group' }, items: ['billing'] };
  assert.ok(aboutAny(late, []));
  assert.ok(aboutAny(late, [{ kind: 'topic', name: 'orders' }, { kind: 'group', name: 'billing' }]));
  assert.ok(!aboutAny(late, [{ kind: 'topic', name: 'orders' }]));
});

test('an object that the server found past the cut of the list keeps its alert', () => {
  const cut = { kind: 'growing_lag', object: { kind: 'group' }, items: ['billing'], about: ['group:a%2Cb'] };
  assert.ok(aboutAny(cut, [{ kind: 'group', name: 'a,b' }]));
  assert.ok(!aboutAny(cut, [{ kind: 'group', name: 'other' }]));
});

test('a topic and a consumer group of the same name are two objects', () => {
  const late = { kind: 'growing_lag', object: { kind: 'group', name: 'orders' }, items: ['orders'] };
  assert.ok(about(late, { kind: 'group', name: 'orders' }));
  assert.ok(!about(late, { kind: 'topic', name: 'orders' }));
  assert.ok(!about({ kind: 'rule_crossed', subject: 'r', object: { kind: 'group' }, items: ['orders'] }, { kind: 'topic', name: 'orders' }));
  const offline = { kind: 'partitions_offline', object: { kind: 'topic', name: 'orders' }, items: ['orders'] };
  assert.ok(about(offline, { kind: 'topic', name: 'orders' }));
  assert.ok(!about(offline, { kind: 'group', name: 'orders' }));
  assert.ok(!about({ kind: 'machine_lost', subject: 'kafka-a', object: { kind: 'machine' }, items: ['orders'] }, { kind: 'group', name: 'orders' }));
});
