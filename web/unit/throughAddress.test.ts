// The address of the Activity tabs of a broker, a machine and a rack: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { asked, luParam, parseLu, readAddress, settle } from '../src/pages/through/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('what is chosen goes to the address and comes back', () => {
  for (const v of ['topic:orders.v1', 'family:web', 'group:a:b', 'broker:3', 'machine:kafka-par1-a', 'share', 'disk']) assert.equal(luParam(parseLu(v)), v);
  for (const v of [null, '', 'topic:', 'broker:x', 'other:a', 'group']) assert.equal(parseLu(v), null);
  assert.deepEqual(readAddress(q('lu=disk&family=web&q=ord&marks=1')), { lu: { kind: 'disk' }, family: 'web', q: 'ord' });
});

const topic = (key: string, more: object = {}) => ({ key, kind: 'topic', written: [1], ...more });
const broker = (id: number, v: number, more: object = {}) => ({ id, machine: 'm', leaders: 1, written: [v], estimated: false, ...more });
const answer = (o: object) => o as never;

test('a broker: the stopped group, else the topic out of its usual, else the first; an unknown choice gives the default', () => {
  const rows = [topic('a'), topic('b', { odd_since: 1 })];
  const stopped = answer({ topics: { rows }, groups: { rows: [{ name: 'g' }, { name: 'h', stopped_at: 5 }] } });
  assert.deepEqual(settle('broker', null, stopped), { kind: 'group', name: 'h' });
  assert.deepEqual(settle('broker', { kind: 'topic', name: 'gone' }, answer({ topics: { rows } })), { kind: 'topic', name: 'b' });
  assert.deepEqual(settle('broker', { kind: 'topic', name: 'a' }, stopped), { kind: 'topic', name: 'a' });
  assert.deepEqual(settle('broker', null, answer({ topics: { rows: [topic('a')] } })), { kind: 'topic', name: 'a' });
  assert.equal(settle('broker', null, answer({})), null);
});

test('a machine: the silent broker, else the first; a rack: its share, or its busiest broker', () => {
  const brokers = [broker(1, 2), broker(2, 9), broker(3, 1, { mute_since: 4 })];
  assert.deepEqual(settle('machine', null, answer({ brokers })), { kind: 'broker', id: 3 });
  assert.deepEqual(settle('machine', null, answer({ brokers: brokers.slice(0, 2) })), { kind: 'broker', id: 2 });
  assert.deepEqual(settle('rack', null, answer({ brokers, racks: { state: 'ok' } })), { kind: 'share' });
  assert.deepEqual(settle('rack', { kind: 'share' }, answer({ brokers, racks: { state: 'alone' } })), { kind: 'broker', id: 2 });
});

test('a family and a search are asked of the server, a choice is not', () => {
  const of = (s: string) => asked(readAddress(q(s)));
  assert.notEqual(of('family=web'), of(''));
  assert.notEqual(of('q=ord'), of(''));
  assert.equal(of('lu=disk'), of(''));
});
