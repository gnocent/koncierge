// The Tableau of the teams, its cells and its order: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { TeamOwnership } from '../src/lib/api/flow.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { teamCells, orderTeams } = await import('../src/pages/teams/table.ts');
const { fr } = await import('../src/lib/i18n/teamsBoard.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
const team = (name: string, more: Partial<TeamOwnership> = {}) => ({ name, topics: 1, groups: 1, principals: 2, late: 0, ...more }) as TeamOwnership;
const plain = (v: string) => v.replace(/\s/g, ' ');
const cells = (o: TeamOwnership, principals: 'ok' | 'denied' = 'ok') => teamCells(o, { channel: (id) => `canal ${id}`, principals: principals as never, rows: [o], words });

test('what is not measured is never 0, a floor says it', () => {
  const none = cells(team('A', { lag_unknown: 2 }), 'denied');
  assert.deepEqual([none.size.text, none.rate.text, none.accounts.text, none.lag.text], ['–', '–', '–', 'retard pas encore mesuré']);
  assert.equal(none.size.bar, undefined);
  const floor = cells(team('A', { bytes: 1024, bytes_partial: true, rate: 5, rate_partial: true }));
  assert.match(plain(floor.size.text), /^au moins 1/);
  assert.match(plain(floor.rate.text), /^au moins 5/);
});

test('lag and channel', () => {
  assert.deepEqual([cells(team('A', { late: 1, age_s: 7200, lag_unknown: 1 })).lag.tone, plain(cells(team('A', { late: 1, age_s: 7200 })).lag.text)], ['bad', '2 h 00']);
  assert.equal(cells(team('A')).lag.text, 'à jour');
  assert.equal(cells(team('A', { groups: 0 })).lag.text, '–');
  assert.deepEqual([cells(team('A')).told.text, cells(team('')).told.text, cells(team('A', { channels: ['webhook', 'mail'] })).told.text], ['aucun canal', '–', 'canal webhook, canal mail']);
});

test('the order: the oldest delay first, the unknown last both ways', () => {
  const rows = [team('ok'), team('blind', { lag_unknown: 1 }), team('late', { late: 1, age_s: 100 }), team('', { late: 1, age_s: 900 })];
  assert.deepEqual(orderTeams(rows, 'lag', true).map((o) => o.name), ['', 'late', 'ok', 'blind']);
  assert.deepEqual(orderTeams(rows, 'lag', false).map((o) => o.name), ['ok', 'late', '', 'blind']);
  assert.deepEqual(orderTeams([team('a', { rate: 1 }), team('b'), team('c', { rate: 9 })], 'rate', false).map((o) => o.name), ['a', 'c', 'b']);
});
