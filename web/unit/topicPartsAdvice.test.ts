// « Que faire ? » of the Partitions tab of a topic: one gesture and its scope by sentence. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { PartsFacts, PartsPartition } from '../src/pages/topic/parts/facts.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { advice, rebalanceOf } = await import('../src/pages/topic/parts/advice.ts');
const { fr } = await import('../src/lib/i18n/topicParts.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const part = (id: number, over: Partial<PartsPartition> = {}) => ({ id, leader: 1, replicas: [1, 3], isr: [1, 3], off: false, behind: [], last: [], away: false, late: null, weight: { size: 100, produced: 10, read: null, lag: 0 }, ...over }) as PartsPartition;
const broker = (id: number, leads: number[] = [0]) => ({ id, rack: '', host: '', lost: false, copies: [], leads, behind: [] });

function said(over: Partial<PartsFacts> = {}, stale?: number) {
  const partitions = over.partitions ?? [part(0), part(1)];
  const facts = {
    racks: [], brokers: [broker(1), broker(3), broker(5, [])], off: [], behind: [], away: [], moving: [], one: [], heavy: { size: [], produced: [], read: [], lag: [] },
    median: { size: 100, produced: 10, read: null, lag: 0 }, heavyBrokers: [], unbalanced: false, broken: [], late: [], copies: 4, many: false, ...over, partitions,
  } as PartsFacts;
  return advice({ facts, stale, words });
}

const only = (over: Partial<PartsFacts> = {}, stale?: number) => said(over, stale).map((a) => [a.texte, a.gesture?.to ?? null]);

test('its own lines: unreachable, a move in progress, a single partition', () => {
  assert.deepEqual(only({}, 100), [['Vérifier l’accès au cluster : Koncierge ne le joint plus.', 'koncierge']]);
  const m = [part(0, { adding: [5] })];
  assert.deepEqual(only({ partitions: m, moving: m }), [['Rien : 1 copie en route vers le broker 5.', 'moves']]);
  assert.equal(only({ partitions: [part(0)] }).length, 1);
});

test('what the topic as a whole has to be done is the common advice', () => {
  const off = part(0, { off: true, leader: -1, behind: [3, 5] });
  for (const over of [{}, { off: [off], behind: [off] }, { away: [part(0)] }, { late: [part(0)] }, { unbalanced: true }]) assert.deepEqual(only(over), []);
});

test('the rebalance stays within the topic, and is not offered while a partition has no leader', () => {
  const facts = (more: object) => ({ off: [], unbalanced: false, broken: [], one: [], ...more }) as unknown as PartsFacts;
  assert.deepEqual(rebalanceOf(facts({ unbalanced: true }), 'orders'), { kind: 'placement.rebalance', within: { topics: ['orders'] } });
  assert.ok(rebalanceOf(facts({ broken: [part(0)] }), 'orders'));
  assert.equal(rebalanceOf(facts({}), 'orders'), null);
  assert.equal(rebalanceOf(facts({ one: [part(0)], off: [part(0)] }), 'orders'), null);
});
