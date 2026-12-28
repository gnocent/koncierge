import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import { carried } from '../src/lib/groupChoice.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { calmReading, lagReading } = await import('../src/pages/group/lag/read.ts');

test('the tabs Retard and Membres are led to the object Activity shows by itself', () => {
  const host = { kind: 'host' as const, key: 'h1' };
  assert.equal(carried('topics', host), 'host:h1');
  assert.equal(carried('members', host), 'host:h1');
  assert.equal(carried('topics', { kind: 'topic', key: 't' }), 'topic:t');
  // Membres draws no topic: it keeps its own choice.
  assert.equal(carried('members', { kind: 'topic', key: 't' }), undefined);
  assert.equal(carried('access', host), undefined);
  assert.equal(carried('topics', null), undefined);
});

test('the oldest of a column: not measured and up to date are said, a curve without ages has no such line', () => {
  const win = { from: 1_700_000_000, step: 900 };
  const said = (age?: number | null) => lagReading(win, 0, 5, age).lines.map((l) => l.value);
  assert.equal(said().length, 1);
  assert.equal(said(null)[1], null);
  assert.match(String(said(0)[1]), /jour|up to date/);
  assert.match(String(said(3600)[1]), /1 h/);
});

test('an age that is a lower bound says « more than » under the pointer', () => {
  const win = { from: 0, step: 3600 };
  const said = (r: { lines: { value: string | null }[] }) => r.lines.at(-1)?.value ?? '';
  assert.match(said(lagReading(win, 0, 10, 261_300, true)), /^(plus de|more than) /);
  assert.doesNotMatch(said(lagReading(win, 0, 10, 261_300)), /^(plus de|more than) /);
  assert.match(said(calmReading(win, 0, 261_300, true)), /^(plus de|more than) /);
});
