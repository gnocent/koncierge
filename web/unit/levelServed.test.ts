// The level of a topic and of a group is the one the server served: list, page and band say the same. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { listFacts, listState, topicState } from '../src/lib/topics/state.ts';
import { groupTone, levelOf, troubleLevel } from '../src/lib/level.ts';

const say = (key: string) => key;
const row = (extra: Record<string, unknown>) => ({ name: 't', internal: false, offline: 0, under_min_isr: 0, under_replicated: 0, readers: 1, never_written: false, ...extra }) as never;
const page = (level: 'ok' | 'warn' | 'bad' | 'mute' | undefined) => topicState({ past: false, leaderless: [], future: [], level }, say).niveau;

test('a topic with one partition out of the ISR: the served level in the list and on its page', () => {
  const r = row({ under_replicated: 1, level: { state: 'warn' } });
  assert.equal(listState(listFacts([r]), say).niveau, 'warn');
  assert.equal(page(levelOf(r).niveau), 'warn');
});

test('a topic nobody reads, served ok: no warn invented in the list nor on the page', () => {
  const r = row({ readers: 0, level: { state: 'ok' } });
  assert.equal(listState(listFacts([r]), say).niveau, 'ok');
  assert.equal(page(levelOf(r).niveau), 'ok');
});

test('a topic without a served level is mute, never ok', () => {
  assert.equal(listState(listFacts([row({})]), say).niveau, 'mute');
  assert.equal(page(undefined), 'mute');
});

test('a group stopped with a lag: warn everywhere; served bad: bad everywhere; no level: unknown', () => {
  const g = (state?: 'warn' | 'bad') => ({ name: 'g', verdict: { name: 'stopped' }, ...(state ? { level: { state } } : {}) }) as never;
  assert.equal(groupTone(g('warn')), 'warn');
  assert.equal(troubleLevel({ trouble: [g('warn')] }), 'warn');
  assert.equal(groupTone(g('bad')), 'bad');
  assert.equal(troubleLevel({ trouble: [g('warn'), g('bad')] }), 'bad');
  assert.equal(groupTone(g()), 'unk');
  assert.equal(troubleLevel({ trouble: [g()] }), 'mute');
});

test('the tile under-replicated reads the worst served level among the faulty topics only', () => {
  const row = (name: string, level: { state: 'ok' | 'warn' | 'bad' | 'mute' } | undefined, f: { offline?: number; under_min_isr?: number; under_replicated?: number } = {}) => ({ name, level, internal: false, offline: 0, under_min_isr: 0, under_replicated: 0, readers: 1, never_written: false, ...f });
  // A topic to watch for another cause (dated in the future) does not colour the tile.
  assert.equal(listFacts([row('a', { state: 'warn' })]).underWorst, 'ok');
  assert.equal(listFacts([row('a', { state: 'warn' }), row('b', { state: 'warn' }, { under_replicated: 1 })]).underWorst, 'warn');
  assert.equal(listFacts([row('a', { state: 'warn' }, { under_replicated: 1 }), row('b', { state: 'bad' }, { offline: 1 })]).underWorst, 'bad');
  assert.equal(listFacts([row('b', undefined, { under_min_isr: 1 })]).underWorst, 'mute');
  assert.equal(listFacts([]).underWorst, 'ok');
});
