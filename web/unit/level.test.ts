// Unit tests of the level read from an object: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { capLevel, groupLevel, lagTone, levelOf } from '../src/lib/level.ts';
import { placeState } from '../src/lib/placeState.ts';

const say = (key: string) => key;

test('levelOf reads the served level and its cause', () => {
  assert.deepEqual(levelOf({ level: { state: 'bad', cause: 'disk_full' } }), { niveau: 'bad', cause: 'disk_full' });
  assert.deepEqual(levelOf({ level: { state: 'ok' } }), { niveau: 'ok' });
});

test('levelOf without a served level is mute, never ok', () => {
  assert.equal(levelOf({}).niveau, 'mute');
  assert.equal(levelOf(null).niveau, 'mute');
  assert.equal(levelOf(undefined).niveau, 'mute');
});

test('a group nothing can be said of is never green in the list, as one not measured', () => {
  const g = (name: string, state: 'ok' | 'bad') => ({ verdict: { name }, level: { state } });
  assert.equal(groupLevel(g('unknown', 'ok')), 'mute');
  assert.equal(groupLevel(g('healthy', 'ok')), 'ok');
  assert.equal(groupLevel(g('unknown', 'bad')), 'bad');
});

test('a broker bad on disk_full makes its rack bad, from the level served', () => {
  const broker = { level: { state: 'bad' as const, cause: 'disk_full' } };
  const rack = { level: { state: 'bad' as const, cause: 'disk_full' } };
  assert.equal(levelOf(broker).niveau, 'bad');
  assert.equal(placeState({ scope: 'rack', lost: false, own: [], level: rack.level }, say).niveau, 'bad');
});

test('capLevel: a tile is never graver than its object served ok or warn', () => {
  assert.equal(capLevel('bad', 'ok'), 'ok');
  assert.equal(capLevel('bad', 'warn'), 'warn');
  assert.equal(capLevel('warn', 'ok'), 'ok');
  assert.equal(capLevel('ok', 'warn'), 'ok');
  assert.equal(capLevel('warn', 'warn'), 'warn');
});

test('capLevel leaves the tile alone for a bad or unserved object, and keeps empty or mute tiles', () => {
  assert.equal(capLevel('bad', 'bad'), 'bad');
  assert.equal(capLevel('bad', 'mute'), 'bad');
  assert.equal(capLevel('bad', undefined), 'bad');
  assert.equal(capLevel(undefined, 'ok'), undefined);
  assert.equal(capLevel('mute', 'ok'), 'mute');
});

test('lagTone: the colour of the pill where it speaks of a lag, else the age: amber, red from 5 min', () => {
  assert.equal(lagTone({ level: { state: 'warn' } }, 400), 'warn');
  assert.equal(lagTone({ level: { state: 'bad' } }, 70), 'bad');
  for (const level of [undefined, { state: 'ok' as const }, { state: 'mute' as const }]) {
    assert.equal(lagTone({ level }, 299), 'warn');
    assert.equal(lagTone({ level }, 300), 'bad');
    assert.equal(lagTone({ level }, null), 'warn');
  }
});
