// The sentence of « Que faire ? » on the History tab of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Change, ConfigChanged, PastFacts } from '../src/pages/topic/past/facts.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { effectOf } = await import('../src/pages/topic/past/effect.ts');
const { advice } = await import('../src/pages/topic/past/advice.ts');
const { fr, en } = await import('../src/lib/i18n/topicPast.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: t } as never;
const topic = (over = {}) => ({ summary: { state: 'ok', readers: 1, ...over }, partitions: [{ id: 0, replicas: [1, 2], isr: [1] }] }) as never;
const facts = { changes: [], stopped: null, sum: 1000, read: [10] } as never;

test('advice: the chosen partition; without a choice, only since when nothing is written', () => {
  assert.match(advice({ pick: { kind: 'partition', id: 0 }, facts, topic: topic(), words })!, /copie ne suit pas/);
  assert.equal(advice({ pick: { kind: 'messages' }, facts, topic: topic({ state: 'late', reader: { group: 'g', age_s: 60 } }), words }), null);
  assert.equal(advice({ pick: { kind: 'messages' }, facts, topic: topic(), words }), null);
  assert.match(advice({ pick: { kind: 'messages' }, facts: { changes: [], stopped: 5, sum: 0, read: [0] } as never, topic: topic(), words })!, /écrit depuis/);
});

test('advice: what ended on another day is said with its day', () => {
  const DAY = 86_400;
  const until = (to: number) => ({ pick: { kind: 'change' as const, id: 'l', change: { kind: 'leaders', key: 'l', at: 3600, since: 3600, until: 7200, broker: 3, moved: [], shrunk: [] } }, facts: { changes: [], stopped: null, sum: 1000, read: [10], to } as never, topic: topic(), words }) as never;
  assert.equal(advice(until(DAY - 1)), 'C’est fini : le broker 3 est revenu à 02:00.');
  assert.equal(advice(until(2 * DAY - 1)), 'C’est fini : le broker 3 est revenu le 01/01 à 02:00.');
});

test('advice: a broker that is back, and leaders that stayed where they went', () => {
  const said = (spans: { id: number; left: boolean; from: number; to: number | null }[], leader = 2) => advice({
    pick: { kind: 'change', change: { kind: 'leaders', key: 'l', at: 3600, since: 3600, until: null, broker: 3, moved: [], shrunk: [], spans } },
    facts, topic: { summary: { state: 'ok', readers: 1 }, partitions: [0, 1].map((id) => ({ id, leader, replicas: [3, 2], isr: [2, 3] })) } as never,
    words: { t, tn: (key: string, n: number) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n }) } as never,
  });
  const gone = (id: number, left: boolean, to: number | null) => ({ id, left, from: 3600, to });
  assert.equal(said([gone(0, true, null), gone(0, false, 3700), gone(1, true, null)]), 'Les copies sont revenues. 2 partitions sont encore menées par un autre broker.');
  // A copy that is still missing, or a partition that nobody leads: the broker is not back.
  assert.equal(said([gone(0, true, null), gone(0, false, null)]), 'Voir le broker 3 : il n’est pas revenu.');
  assert.equal(said([gone(0, true, null)], -1), 'Voir le broker 3 : il n’est pas revenu.');
});

test('advice: the two languages have the same sentences', () => {
  assert.deepEqual(Object.keys(en).sort(), Object.keys(fr).sort());
});
