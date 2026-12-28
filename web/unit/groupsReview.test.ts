// What the list of consumer groups says of what is late, calm or not measured: `npm run test:unit`.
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
const { stateOf, foldStates, aged } = await import('../src/pages/groups/row.ts');
const { plan } = await import('../src/pages/groups/plan.ts');
const { chain } = await import('../src/pages/groups/chain.ts');
const { detailOf } = await import('../src/pages/groups/detail.ts');
const { topline } = await import('../src/pages/groups/top.ts');
const { fr } = await import('../src/lib/i18n/groupsBoard.ts');

const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), (fr as Record<string, string>)[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
const row = (name: string, more: Partial<BoardRow> = {}): BoardRow => ({ name, state: 'Stable', members: 2, topics: 1, coordinator: 1, lag: 0, ...more });
const late = (name: string, age: number) => row(name, { behind: { lo: age, age }, lag: 5 });
const sum = (more: Partial<BoardSummary> = {}): BoardSummary => ({ total: 12, late: 0, retention: 0, no_member: { count: 0 }, restless: 0, trouble: 0, stopped: 0, undated: 0, ...more });
const top = (s: BoardSummary, at?: number) => topline({ summary: s, rows: [], at, narrow: false, words });

test('a healthy consumer group that is not late is not said slow', () => {
  assert.equal(stateOf(row('a', { verdict: 'healthy' })).word, 'à jour');
  assert.deepEqual(stateOf(row('a', { verdict: 'healthy', commits_refused: true, lag: undefined })), { word: 'commits refusés', tone: 'unk' });
});

test('the folded line counts what it holds, and says when the period was not read', () => {
  const rows = [row('a'), row('b', { commits_refused: true }), row('c', { lag: undefined })];
  assert.deepEqual(foldStates(rows).map((s) => [s.ok, s.text.replace(/^.*gboard\./, '')]).map(([ok]) => ok), [true, false, false]);
  assert.equal(foldStates([row('a')]).length, 1);
  const many = Array.from({ length: 80 }, (_, i) => row(`g${i}`));
  const p = plan({ rows: many, ages: new Map([['g0', [0]]]), width: 1131, height: 568, from: 0, now: 100, past: false, offsetMin: 0 });
  assert.equal(p.calmFold!.unseen, 79);
});

test('nothing is all right while something is not measured or in trouble', () => {
  for (const s of [sum({ undated: 1 }), sum({ undated: undefined }), sum({ trouble: 1 }), sum({ stopped: 1, trouble: 1 })]) {
    const r = top(s);
    assert.notEqual(r.verdict.niveau, 'ok');
    assert.doesNotMatch(r.verdict.texte!, /suiv/);
    assert.doesNotMatch(r.advice!, /^Rien\./);
  }
  assert.match(top(sum({ undated: 1 })).verdict.texte!, /1 consumer group pas mesuré/);
  assert.equal(top(sum({ undated: 3, lag: 0 })).items[0].indisponible, true);
});

test('at a date the unstable ones are not known', () => {
  assert.equal(top(sum(), 1).items[3].indisponible, true);
});

test('the colour follows the age', () => {
  const two = late('a', 120_000);
  assert.equal(aged(two), 'warn');
  assert.equal(top(sum({ late: 1, level: 'bad', lag: 5, oldest: { name: 'a', age: 120_000 } })).items[0].niveau, 'warn');
  const of = (lu: string) => detailOf({ lu, rows: [two], values: [], nets: [], folded: { late: [two], calm: [] }, past: false, mayAlert: false, words, state: stateOf, icon: () => 'people' })!;
  assert.equal(of('fold:late').rows[1].tone, 'warn');
  assert.equal(of('family:a').rows[1].tone, 'warn');
});

test('an age known by topic accuses no value', () => {
  const rows = [late('a', 7_200_000)];
  const p = plan({ rows, ages: new Map(), width: 1131, height: 568, from: 0, now: 100, past: 100, offsetMin: 0 });
  const values = [{ value: '1', partitions: 2, groups: [{ name: 'a', of: 2, late_of: 1 }] }];
  const red = (byTopic: boolean) => chain({ plan: p, values: values as never, byTopic, from: 0, now: 100, past: 100, offsetMin: 0 }).boxes.some((b) => b.kind === 'value' && b.red);
  assert.deepEqual([red(false), red(true)], [true, false]);
});
