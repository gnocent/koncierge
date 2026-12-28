// The tones of a group: that of its level, and that of the state Kafka gives it. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import { groupTone } from '../src/lib/level.ts';

// The sources import each other without the extension (as the bundler resolves them); the words are not under test, and the translator needs
// the runes of Svelte.
registerHooks({
  resolve(spec, context, next) {
    if (spec === './i18n') return { url: 'data:text/javascript,export const t = (k) => k;', shortCircuit: true };
    const bare = spec.startsWith('.') && !spec.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${spec}.ts` : spec, context);
  },
});

const { kafkaStateTone } = await import('../src/lib/groupStateText.ts');

test('a verdict that says nothing is not coloured green', () => {
  const g = (name: string, state: 'ok' | 'warn' | 'bad') => ({ verdict: { name }, level: { state } }) as never;
  assert.equal(groupTone(g('unknown', 'ok')), 'unk');
  assert.equal(groupTone(g('unknown', 'warn')), 'warn');
  assert.equal(groupTone(g('unknown', 'bad')), 'bad');
  assert.equal(groupTone(g('healthy', 'ok')), 'ok');
});

test('the tone of a state is that of the state, not of the lag', () => {
  assert.equal(kafkaStateTone('Stable'), 'ok');
  for (const s of ['PreparingRebalance', 'CompletingRebalance', 'Assigning', 'Reconciling']) assert.equal(kafkaStateTone(s), 'warn', s);
  for (const s of ['Empty', 'Dead', 'Unknown', 'NotReady', 'Whatever']) assert.equal(kafkaStateTone(s), 'mute', s);
});
