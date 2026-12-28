// The sense of the lag beside the unread messages of a consumer group of the list, and « dont 1 se résorbe » above: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { BoardRow, BoardSummary } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { arrow, arrowTip } = await import('../src/pages/groups/row.ts');
const { topline } = await import('../src/pages/groups/top.ts');
const { fr } = await import('../src/lib/i18n/groupsBoard.ts');

const row = (more: Partial<BoardRow>): BoardRow => ({ name: 'g', state: 'Stable', topics: 1, coordinator: 1, ...more });

test('an arrow for a lag that rises and one for a lag that drains, nothing for the others', () => {
  assert.equal(arrow(row({ class: 'act', trend: 'rising' })), '↗');
  // To deal with, but stable or not measured: nothing says that it rises.
  assert.equal(arrow(row({ class: 'act', trend: 'stable' })), '');
  assert.equal(arrow(row({ class: 'act' })), '');
  assert.equal(arrow(row({ class: 'easing' })), '↘');
  assert.equal(arrow(row({})), '');
  assert.equal(arrowTip(row({ class: 'act', trend: 'rising' })), 'monte');
  assert.equal(arrowTip(row({ class: 'act' })), '');
  assert.equal(arrowTip(row({ class: 'easing' })), 'se résorbe');
  assert.match(arrowTip(row({ class: 'easing', drains_at: Date.UTC(2026, 11, 25, 14, 20) })), /^se vide vers .*14.*20/);
});

test('the sentence above says how many of the late groups drain, only when some do', () => {
  const catalogue = fr as Record<string, string>;
  const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
  const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
  const sum = (more: Partial<BoardSummary>): BoardSummary => ({ total: 11, late: 3, retention: 0, no_member: { count: 0 }, restless: 0, trouble: 0, stopped: 0, undated: 0, level: 'warn', ...more });
  const say = (s: BoardSummary) => topline({ summary: s, rows: [], at: undefined, narrow: false, words }).verdict.texte;
  assert.match(say(sum({ late_easing: 1 })), /^dont 1 se résorbe/);
  assert.match(say(sum({ late_easing: 2 })), /^dont 2 se résorbent/);
  assert.doesNotMatch(say(sum({})), /résorb/);
});
