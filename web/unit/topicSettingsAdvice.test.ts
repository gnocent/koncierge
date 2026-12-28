import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import type { SettingsFacts } from '../src/pages/topic/settings/facts.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };", shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { advice } = await import('../src/pages/topic/settings/advice.ts');
const { topline } = await import('../src/pages/topic/settings/top.ts');

const words = {
  t: ((k: string, v?: Record<string, unknown>) => `${k} ${JSON.stringify(v ?? {})}`) as never,
  tn: ((k: string, n: number) => `${k} ${n}`) as never,
};
const DAY = 86_400_000;
const facts = (more: Partial<SettingsFacts> = {}): SettingsFacts => ({
  partitions: [], replication: 3, minIsr: 2, compact: false, erase: true, setMs: 7 * DAY, limit: -1, early: 0, low: null, high: null, bytes: null,
  measured: true, reader: null, eaten: null, erased: false, erasedInMs: null, proposal: null, readerless: false,
  settings: [], mine: [], rest: [], denied: false, refused: false, stale: null, collected: null, many: false, ...more,
});
const slow = { group: 'archiver', behind_ms: 6 * DAY };
const said = (f: SettingsFacts) => advice({ facts: f, words });
const verdict = (f: SettingsFacts) => topline({ facts: f, words }).verdict.nom;

test('who the retention catches up with is the common advice: here, only how little a partition keeps', () => {
  assert.deepEqual(said(facts({ eaten: slow, erasedInMs: DAY })), []);
  assert.match(verdict(facts({ eaten: slow, erasedInMs: DAY })), /^tset\.top\.erasedIn /);
  assert.match(verdict(facts({ eaten: slow })), /^tset\.top\.eaten /);
  const short = { partition: 3, verdict: 'size', kept_ms: DAY } as never;
  assert.match(said(facts({ eaten: slow, early: 1, low: DAY, partitions: [short] }))[0].texte, /^tset\.advice\.oneKeeps /);
});

test('« erased unread » is written only when the loss is proven', () => {
  assert.match(verdict(facts({ eaten: slow, erased: true })), /^tset\.top\.erased /);
});

test('partitions over their size: the proposal, and nobody reading is said', () => {
  const [a] = said(facts({ early: 2, proposal: 500, readerless: true }));
  assert.match(a.texte, /^tset\.advice\.sized 2 tset\.advice\.noReader/);
  assert.deepEqual(a.gesture, { kind: 'propose', bytes: 500, label: 'tset.advice.propose {}' });
  assert.equal(said(facts({ early: 2 }))[0].gesture, undefined);
});

test('never « nothing to do » of its own; settings refused, a mute cluster', () => {
  assert.deepEqual(said(facts()), []);
  assert.deepEqual(said(facts({ readerless: true })), []);
  assert.match(said(facts({ denied: true }))[0].texte, /^tset\.advice\.refused /);
  assert.equal(advice({ facts: facts(), stale: 1, words })[0].texte, 'tset.advice.unreachable {}');
});

test('who only reads is told so first', () => {
  const [a, b] = advice({ facts: facts(), reader: true, words });
  assert.equal(a.testid, 'config-reader-only');
  assert.equal(b, undefined);
});

test('a refused reading keeps the collected values, dated, and does not say the cluster is mute', async () => {
  const { settingsFacts } = await import('../src/pages/topic/settings/facts.ts');
  const topic = { summary: { replication: 3 }, config: {} } as never;
  const items = [{ key: 'retention.ms', value: '604800000', source: 'DYNAMIC_TOPIC_CONFIG' }];
  const f = settingsFacts({ topic, config: { items, reason: 'denied', stale_at: 5000 }, readers: [] });
  assert.deepEqual([f.refused, f.collected, f.stale, f.settings.length], [false, 5000, null, 1]);
  assert.equal(settingsFacts({ topic, config: { items: [], reason: 'denied' }, readers: [] }).refused, true);
});
