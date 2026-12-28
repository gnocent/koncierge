// The mean size of what is read on a line of the topics: the topic's own, weighed by what each reads for several, absent when one is unknown. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { SaidFact } from '../src/pages/topics/says.ts';
import type { Words } from '../src/pages/topics/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { timeRows } = await import('../src/pages/topics/time.ts');
const words: Words = { t: (k) => k, tn: (k) => k };
const topic = (name: string, more: Record<string, unknown>) => ({ name, family: 'f', ...more }) as unknown as SaidFact;
const means = (rows: SaidFact[], families: boolean) => timeRows({ rows, axis: 'read', heat: {}, families, words })[0].means;

test('a topic read is of its own size; read is never the size of what is produced', () => {
  assert.deepEqual(means([topic('a', { rate: 10, bytes_rate: 1000, read: 5 })], false), { produced: 100, read: 100 });
  assert.deepEqual(means([topic('a', { rate: 10, bytes_rate: 1000 })], false), { produced: 100, read: undefined });
});

test('several topics: the size of each weighed by what it is read, none when one is unknown', () => {
  const a = topic('a', { rate: 10, bytes_rate: 1000, read: 10 });
  const b = topic('b', { rate: 10, bytes_rate: 3000, read: 30 });
  assert.equal(means([a, b], true)!.read, (10 * 100 + 30 * 300) / 40);
  const c = topic('c', { rate: 10, read: 5 });
  assert.equal(means([a, c], true)!.read, undefined);
});
