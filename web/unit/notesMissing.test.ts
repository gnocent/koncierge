// The note that is missing: what is known, and the draft. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GridObject } from '../src/pages/notes/grid.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { facts, asks, draft } = await import('../src/pages/notes/missing.ts');

const t = (key: string, vars: Record<string, string | number> = {}) => `${key}${Object.values(vars).map((v) => ` ${v}`).join('')}`;
const words = { t, tn: (key: string, n: number) => `${key} ${n}` };
const o = (more: Partial<GridObject> = {}): GridObject => ({ kind: 'group', name: 'billing', level: 'alert', told: 'none', ...more });
const now = Date.UTC(2026, 11, 23, 12);

test('what is known', () => {
  assert.deepEqual(facts(o({ team: 'Pay', stopped: true, since: Date.UTC(2026, 11, 11) }), { reads: ['a', 'b'] }, now, words), [
    ['fi.missing.reads', 'a, b'],
    ['fi.missing.team', 'Pay'],
    ['fi.missing.stoppedSince', 'fi.missing.onDay 11/12'],
  ]);
  assert.deepEqual(facts(o({ since: now - 3_600_000, cause: 'flow' }), {}, now, words), [['fi.missing.team', 'fi.missing.noTeam'], ['fi.missing.lateSince', '11:00']]);
  assert.deepEqual(facts(o({ kind: 'topic', level: 'critical' }), { readers: 0 }, now, words)[0], ['fi.missing.readBy', 'fi.missing.nobody']);
  assert.deepEqual(facts(o({ kind: 'topic' }), { readers: 3 }, now, words)[0], ['fi.missing.readBy', 'fi.missing.groups 3']);
});

test('only a consumer group whose cause is its lag is « behind since »: anything else is in alert', () => {
  const last = (x: GridObject) => facts(x, {}, now, words).at(-1)![0];
  assert.equal(last(o({ kind: 'topic', cause: 'under_min_isr', since: now - 1 })), 'fi.missing.alertSince');
  assert.equal(last(o({ cause: 'broker_lost', since: now - 1 })), 'fi.missing.alertSince');
  assert.equal(last(o({ cause: 'group_late', since: now - 1 })), 'fi.missing.lateSince');
});

test('the draft', () => {
  assert.equal(asks('topic', words)[2], 'fi.missing.dont');
  assert.deepEqual(draft(o(), 'c1', words), { title: 'billing', keywords: [], body: '## fi.missing.what\n\n## fi.missing.who\n\n## fi.missing.lag\n\n', cluster: 'c1' });
  const d = draft(o({ team: 'Pay', name: 'x'.repeat(249) }), 'c1', words);
  assert.deepEqual([d.team, d.cluster, d.title.length], ['Pay', undefined, 200]);
});
