import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StreamItem } from '../src/lib/api/ecosystem.ts';
import type { Col } from '../src/pages/streams/table.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { sorted, stepAge } = await import('../src/pages/streams/table.ts');
const { lagBubble } = await import('../src/pages/streams/facts.ts');

const app = (name: string, more: Partial<StreamItem> = {}) =>
  ({ name, sources: [], steps: [], findings: [], lag: 0, lag_known: true, behind_ms: null, ...more }) as unknown as StreamItem;

test('what is not known stays last in both directions', () => {
  const list = [app('unknown', { lag_known: false, kept_total: null, findings: undefined }), app('small', { lag: 1, kept_total: 1 }), app('big', { lag: 9, kept_total: 9 })];
  for (const col of ['lag', 'kept', 'wrong'] as Col[]) {
    for (const down of [true, false]) assert.equal(sorted(list, col, down).at(-1)!.name, 'unknown', `${col} ${down}`);
  }
  assert.deepEqual(sorted(list, 'lag', true).map((a) => a.name), ['big', 'small', 'unknown']);
  assert.deepEqual(sorted(list, 'lag', false).map((a) => a.name), ['small', 'big', 'unknown']);
});

test('the column of what is wrong, downwards, keeps the order of the screen', () => {
  const list = [app('calm'), app('watch', { findings: [{ code: 'not_compacted', level: 'warn' }] }), app('down', { findings: [{ code: 'stopped', level: 'bad' }] })];
  assert.deepEqual(sorted(list, 'wrong', true).map((a) => a.name), ['down', 'watch', 'calm']);
});

test('the rise the server judged is said in the bubble of the unread', () => {
  const words = { t: (key: string) => key } as never;
  assert.equal(lagBubble(app('a', { lag_rising: true }), words), 'slist.lag.rising');
  assert.equal(lagBubble(app('a'), words), undefined);
  assert.equal(lagBubble(app('a', { lag_known: false }), words), 'streams.lag.unknown.help');
});

test('the tip of a step says its age: nothing when not known, up to date under a minute', () => {
  assert.equal(stepAge(null), null);
  assert.equal(stepAge(undefined), null);
  assert.equal(stepAge(0), 'upToDate');
  assert.equal(stepAge(5_000), 'upToDate');
  assert.equal(stepAge(90_000), 90_000);
});
