import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { OperationAdvice } from '../src/lib/api';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte')) return { url: PREFS, shortCircuit: true };
    try {
      return next(specifier, context);
    } catch (e) {
      try {
        return next(`${specifier}.ts`, context);
      } catch {
        try {
          return next(`${specifier}/index.ts`, context);
        } catch {
          throw e;
        }
      }
    }
  },
});
const { adviceLevel, adviceText, declaredAdvice } = await import('../src/lib/operations.ts');

const c = { unit: 'r1', safe: true, offline: 0, under_min_isr: 0, structural: 0 };

test('a unit that can go with the quorum not placed is said with its reserve, never green', () => {
  const a: OperationAdvice = { kind: 'go', go: ['r1'], candidates: [{ ...c, quorum_unplaced: true }] };
  assert.equal(adviceLevel(a), 'warn');
  assert.match(adviceText(a, true, ''), /réserve|reserve/);
  assert.match(declaredAdvice({ kind: 'declared', advice: 'go', advice_unit: 'r1', advice_reserve: true }), /réserve|reserve/);
  assert.equal(adviceLevel({ ...a, candidates: [c] }), 'ok');
});

test('units nobody could judge are not said to lose partitions', () => {
  const a: OperationAdvice = { kind: 'blocked', candidates: [{ ...c, safe: false, unknown: true }] };
  assert.equal(adviceLevel(a), 'warn');
  assert.doesNotMatch(adviceText(a, true, ''), /hors ligne|offline/);
});
