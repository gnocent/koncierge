// The level of a topic and of a group is the one the server served: its page says it. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { topicState } from '../src/lib/topics/state.ts';
import { groupTone, levelOf, troubleLevel } from '../src/lib/level.ts';

const say = (key: string) => key;
const row = (extra: Record<string, unknown>) => ({ name: 't', internal: false, offline: 0, under_min_isr: 0, under_replicated: 0, readers: 1, never_written: false, ...extra }) as never;
const page = (level: 'ok' | 'warn' | 'bad' | 'mute' | undefined) => topicState({ past: false, leaderless: [], future: [], level }, say).niveau;

test('a topic with one partition out of the ISR: the served level on its page', () => {
  const r = row({ under_replicated: 1, level: { state: 'warn' } });
  assert.equal(page(levelOf(r).niveau), 'warn');
});

test('a topic nobody reads, served ok: no warn invented on the page', () => {
  const r = row({ readers: 0, level: { state: 'ok' } });
  assert.equal(page(levelOf(r).niveau), 'ok');
});

test('a topic without a served level is mute, never ok', () => {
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

test('the sheet of a topic takes its word and colour from the state served, not from the level', () => {
  const sheet = (state: 'late' | 'no_reader' | 'under_replicated', mute?: { since: string }) => topicState({ past: false, leaderless: [], future: [], level: 'ok', state, mute }, say);
  assert.deepEqual([sheet('late').niveau, sheet('late').texte], ['bad', 'tboard.state.late']);
  // Nobody reads it: a fact, neither good nor bad.
  assert.deepEqual([sheet('no_reader').niveau, sheet('no_reader').texte], ['mute', 'tboard.state.noReader']);
  assert.equal(sheet('under_replicated').niveau, 'warn');
  assert.deepEqual([sheet('late', { since: '' }).niveau, sheet('late', { since: '' }).texte], ['mute', 'topic.state.mute']);
  // The advice does not change with the state.
  assert.deepEqual(sheet('late').conseils?.map((c) => c.texteTestid), ['topic-advice-none']);
});
