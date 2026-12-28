// The drawer of the filters of the list of consumer groups: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { drawer, picked } = await import('../src/pages/groups/filters.ts');

const words = { title: (p: string) => p, option: (p: string, v: string) => `${p} ${v}` };
const counts = {
  coordination: { coordinated: 3, manual: 0 }, verdict: { slow: 2 }, state: { Stable: 3, Assigning: 0 }, trend: { rising: 1 },
  nature: { app: 3 }, type: { classic: 3, consumer: 0, share: 0, streams: 0 }, balance: { balanced: 3, idle: 0 },
} as never;
const drawn = (query: string, teams: string[] = [], c = counts) => drawer({ counts: c, query: new URLSearchParams(query), teams, words });
const ids = (d: ReturnType<typeof drawn>, group: string) => d.groups.find((g) => g.id === group)?.options.map((o) => o.id);

test('the groups come from the counts, what the cluster has none of is left out unless chosen', () => {
  const d = drawn('');
  assert.deepEqual(d.groups.map((g) => g.id), ['trend', 'nature', 'balance', 'coordination', 'state', 'health', 'verdict']);
  assert.deepEqual(ids(d, 'balance'), ['balanced']);
  assert.ok(!ids(d, 'state')!.includes('Assigning'));
  assert.deepEqual(ids(drawn('balance=idle&state=Assigning'), 'balance'), ['balanced', 'idle']);
  assert.ok(ids(drawn('state=Assigning'), 'state')!.includes('Assigning'));
  assert.deepEqual(ids(drawn('', ['sales']), 'team'), ['sales', '-']);
});

test('the identifiers are those of the former blocks, and what is in the address is on', () => {
  const d = drawn('trend=rising&team=sales', ['sales']);
  assert.equal(d.testids['trend:rising'], 'org-trend-rising');
  assert.equal(d.testids['team:-'], 'org-team-none');
  assert.equal(d.testids['team:sales'], 'org-team-sales');
  assert.deepEqual(d.active, ['team:sales', 'trend:rising']);
});

test('one value a group: the one just taken replaces the other, and only what changes is written', () => {
  const d = drawn('trend=rising');
  assert.deepEqual(picked(['trend:rising', 'trend:stable'], d), { trend: 'stable' });
  assert.deepEqual(picked(['trend:rising', 'health:bad'], d), { health: 'bad' });
  assert.deepEqual(picked([], d), { trend: null });
});
