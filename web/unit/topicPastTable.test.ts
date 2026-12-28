// The table of the changes of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { changeRows } = await import('../src/pages/topic/past/table.ts');

const words = { t: (k: string) => k, tn: (k: string) => k } as never;
const facts = { from: 100, changes: [{ kind: 'born', key: 'born:1', at: 200, partitions: 2 }] } as never;
const state = (from: number, leader: number, isr: number[]) => ({ from, leader, replicas: [1, 2], isr });
const history = [
  { partition: 0, states: [state(50_000, 1, [1, 2]), state(300_000, 2, [2])] },
  { partition: 1, states: [state(50_000, 2, [1, 2]), state(60_000, 1, [1, 2])] },
];

test('changes: the latest first, the topic and its partitions, nothing before the period', () => {
  const rows = changeRows({ facts, history, partition: null, words });
  assert.deepEqual(rows.map((r) => [r.at, r.partition, r.state]), [[300_000, 0, 'warn'], [200_000, null, 'ok']]);
  assert.equal(rows[0].what, 'chrono.ev.leader · chrono.ev.shrink');
});

test('changes: one partition alone', () => {
  assert.deepEqual(changeRows({ facts, history, partition: 1, words }), []);
  assert.equal(changeRows({ facts, history, partition: 0, words }).length, 1);
});
