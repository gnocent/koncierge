// The word, the colour and the rank of the state of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fr } from '../src/lib/i18n/topicsBoard.ts';
import { RED_STATES, STATE_CODES, statePills, stateKey, stateRank, TOPIC_STATES } from '../src/lib/topicState.ts';

test('every code has its word in the catalogue, seven words in all', () => {
  for (const c of STATE_CODES) assert.ok(stateKey(c) in fr, c);
  assert.equal(new Set(STATE_CODES.map((c) => TOPIC_STATES[c].word)).size, 7);
});

test('the colours: what is read late is red, under the ISR too, under-replicated amber', () => {
  assert.deepEqual(RED_STATES, ['offline', 'under_min_isr', 'late', 'abandoned']);
  assert.deepEqual([TOPIC_STATES.under_replicated.niveau, TOPIC_STATES.watch.niveau, TOPIC_STATES.unmeasured.niveau], ['warn', 'warn', 'mute']);
});

test('the rank is the order of the server', () => {
  assert.ok(stateRank('offline') < stateRank('late') && stateRank('late') < stateRank('ok'));
});

test('one pill for each word, with the sign of the worst code present and none for what no topic is in', () => {
  const pills = statePills({ under_replicated: 2, abandoned: 1, late: 3, ok: 5 }, ['no_reader']);
  assert.deepEqual(pills.map((p) => [p.word, p.count, p.stroke, p.on]), [
    ['underReplicated', 2, 'warn', false],
    ['late', 4, 'bad', false],
    ['noReader', 0, 'dashed', true],
    ['ok', 5, 'plain', false],
  ]);
  assert.deepEqual(pills[1].codes, ['late', 'abandoned']);
});
