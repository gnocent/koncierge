// The objects of the teams, their cells and their address: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { TeamObject, Teams } from '../src/lib/api/flow.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { commitRate, curveKeys, objectCells, readQuery, ruleWords } = await import('../src/pages/teams/objects.ts');
const { fr } = await import('../src/lib/i18n/teamsBoard.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
const data = { items: [{ name: 'A' }, { name: 'B', lag_unknown: 1 }], none: {}, groups: [{ name: 'g', rate_partial: true }] } as unknown as Teams;
const cells = (more: Partial<TeamObject>) => objectCells({ type: 'group', name: 'g', team: 'A', ...more } as TeamObject, data, words);

test('what is not measured', () => {
  assert.deepEqual([cells({}).rate.text, cells({ type: 'topic', name: 'x' }).size.text, cells({ type: 'topic', name: 'x' }).links.text], ['–', '–', '–']);
  assert.match(cells({ rate: 5 }).rate.text, /^au moins 5/);
  assert.deepEqual([cells({}).state.text, cells({ team: 'B' }).state.text], ['à jour', '–']);
  assert.deepEqual([cells({ late: true, age_s: 7200 }).state.tone, cells({ late: true, stopped: true, age_s: 60 }).state.text], ['bad', 'arrêté']);
});

test('the rule and the address', () => {
  assert.deepEqual(['^orders\\.', '^legacy$', '^a.*'].map(ruleWords), ['orders.*', 'legacy', '^a.*']);
  const q = (s: string) => readQuery(new URLSearchParams(s), ['A, B']);
  assert.deepEqual([q('team=A%2C+B').teams, q('team=x,-').teams, q('team=x&team=y').teams], [['A, B'], ['x', '-'], ['x', 'y']]);
  assert.deepEqual([q('').sort, q('').desc, q('sort=rate').desc, q('type=principal,topic').types], ['todo', false, true, ['topic']]);
});

test('the curves of a page are asked by kind: topics by their end, consumer groups by their commits', () => {
  const o = (type: string, name: string) => ({ type, name }) as TeamObject;
  assert.deepEqual(curveKeys([o('topic', 'a'), o('group', 'g'), o('topic', 'b')]), { topic: ['a', 'b'], group: ['g'] });
  assert.deepEqual(curveKeys([]), { topic: [], group: [] });
});

test('the commits of a slice of 30 s are shown per second', () => {
  assert.deepEqual(commitRate([60, null, 0]), [2, null, 0]);
});

test('the keys of the curves are sorted, so that the same page asks the same thing', () => {
  const o = (name: string) => ({ type: 'group', name }) as TeamObject;
  assert.deepEqual(curveKeys([o('b'), o('a')]).group, ['a', 'b']);
});
