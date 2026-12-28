// The facts, the verdict and the figures at the head of the Configuration tab of a topic, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ConfigAnswer, ConfigEntry, EffectivePartition, TopicDetail, TopicReader } from '../src/lib/api/topics.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { settingsFacts } = await import('../src/pages/topic/settings/facts.ts');
const { topline } = await import('../src/pages/topic/settings/top.ts');
const { fr } = await import('../src/lib/i18n/topicSettings.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const DAY = 86_400_000;
const GIB = 1024 ** 3;
const entry = (key: string, value: string, over: Partial<ConfigEntry> = {}): ConfigEntry => ({ key, value, source: 'DEFAULT_CONFIG', default: { name: key, value, source: 'DEFAULT_CONFIG' }, ...over });
const set = (key: string, value: string, dflt: string, over: Partial<ConfigEntry> = {}) => entry(key, value, { source: 'DYNAMIC_TOPIC_CONFIG', default: { name: key, value: dflt, source: 'DEFAULT_CONFIG' }, ...over });
const part = (partition: number, over: Partial<EffectivePartition> = {}): EffectivePartition => ({ partition, verdict: 'time', size: GIB, kept_ms: 7 * DAY, ...over });

interface Case {
  items?: ConfigEntry[]; parts?: EffectivePartition[] | null; setMs?: number; setBytes?: number; early?: number; readers?: Partial<TopicReader>[];
  policy?: string; stale?: number; past?: boolean; denied?: boolean;
}

function read({ items = [entry('cleanup.policy', 'delete')], parts = [part(0), part(1)], setMs = 7 * DAY, setBytes = -1, early, readers = [], policy, stale, past, denied }: Case = {}) {
  const topic = {
    summary: { replication: 3, min_isr: 2, ...(policy ? { policy } : {}) },
    ...(parts ? { retention: { set_ms: setMs, set_bytes: setBytes, partitions: parts, ...(early ? { early } : {}) } } : {}),
    ...(past ? { config: { 'retention.ms': String(setMs) } } : {}),
  } as unknown as TopicDetail;
  const config = { items, ...(denied ? { reason: 'denied' } : {}) } as ConfigAnswer;
  const facts = settingsFacts({ topic, config, readers: readers as TopicReader[], past });
  const top = topline({ facts, stale, past, words });
  return { facts, ...top, said: `${top.verdict.niveau} | ${top.verdict.nom} | ${top.verdict.texte}`, figures: Object.fromEntries(top.items.map((i) => [i.id, i.valeur])) };
}

test('kept as set, and the five figures', () => {
  const r = read();
  assert.equal(r.said, 'ok | Gardés 7 j, comme réglé | sur 2 partitions');
  assert.deepEqual(r.figures, { time: '7 j', size: 'sans limite', kept: '7 j', copies: '2 sur 3', set: 'aucun' });
});

test('the cluster that cannot be reached comes first', () => {
  assert.equal(read({ stale: 3600, early: 1 }).said, 'warn | Cluster injoignable | depuis 01:00, voici la dernière lecture');
});

test('a reader that the retention catches up with', () => {
  const r = read({ readers: [{ group: 'far', behind: { lo: 9 * DAY } }, { group: 'billing', behind: { lo: 6 * DAY }, retention_risk: true }] });
  assert.equal(r.said, 'bad | La rétention rattrape un lecteur | un lecteur a 6 j de retard');
  assert.equal(r.facts.reader?.group, 'far');
  assert.equal(r.facts.eaten?.group, 'billing');
});

test('no broker may stop: only when the server says so', () => {
  const minIsr = (effect?: ConfigEntry['effect']) => set('min.insync.replicas', '3', '1', { effect });
  const r = read({ items: [minIsr({ ok: false, level: 'warn', code: 'none_may_stop', params: { replicas: 3 } })] });
  assert.equal(r.said, 'warn | Aucun broker ne peut tomber | 3 copies exigées sur 3 pour écrire');
  assert.equal(r.items[3].niveau, 'warn');
  const silent = read({ items: [minIsr()] });
  assert.equal(silent.verdict.niveau, 'ok');
  assert.equal(silent.facts.settings[0].ok, null);
});

test('the size erases before the time set', () => {
  const r = read({ parts: [part(0, { verdict: 'size', kept_ms: 2 * DAY }), part(1)], setBytes: GIB, early: 1 });
  assert.equal(r.said, 'warn | La place efface avant 7 j | 1 partition sur 2');
  assert.deepEqual([r.figures.size, r.figures.kept, r.items[2].niveau], ['1 Gio', '2 j à 7 j', 'warn']);
});

test('compacted, unlimited, and by the size alone', () => {
  const c = read({ policy: 'compact', items: [] });
  assert.equal(c.said, 'mute | Compacté | la dernière valeur de chaque clé reste');
  assert.equal(c.figures.time, 'sans limite');
  assert.equal(read({ setMs: -1 }).said, 'ok | Rien n’est effacé | sur 2 partitions');
  assert.equal(read({ setMs: -1, setBytes: GIB }).said, 'ok | Seule la place efface | sur 2 partitions');
});

test('nothing measured is never green: no history, a past date', () => {
  const none = read({ parts: [part(0, { verdict: 'unknown', reason: 'no_history', kept_ms: undefined })] });
  assert.equal(none.said, 'mute | Réglé à 7 j | ce qui est gardé en vrai n’est pas mesuré');
  const past = read({ past: true });
  assert.equal(past.said, 'mute | Réglé à 7 j | ce qui était gardé en vrai n’est pas connu à cette date');
  assert.deepEqual(past.figures, { time: '7 j', size: '–', kept: '–', copies: '2 sur 3', set: '1' });
});

test('refused settings: the measured retention stays', () => {
  const r = read({ items: [], denied: true });
  assert.equal(r.figures.set, 'illisibles');
  assert.equal(r.figures.kept, '7 j');
});

test('the settings: what bites first, then what leaves the default', () => {
  const r = read({
    items: [
      entry('compression.type', 'producer'),
      entry('retention.bytes', '-1'),
      set('segment.ms', '1000', '2000'),
      set('max.message.bytes', '10', '10'),
      entry('min.insync.replicas', '2', { source: 'STATIC_BROKER_CONFIG' }),
      set('unclean.leader.election.enable', 'true', 'false', { effect: { ok: false, level: 'bad', code: 'stale_leader' } }),
    ],
  });
  assert.deepEqual(r.facts.settings.map((s) => s.key), ['unclean.leader.election.enable', 'segment.ms', 'min.insync.replicas', 'max.message.bytes', 'retention.bytes', 'compression.type']);
  assert.deepEqual(r.facts.settings.map((s) => s.origin), ['topic', 'topic', 'brokers', 'topic', 'kafka', 'kafka']);
  assert.equal(r.figures.set, '3 sur 6');
});

test('the default written in hours is the same as the value in milliseconds', () => {
  const r = read({ items: [set('retention.ms', '604800000', '168', { readable: { kind: 'duration', value: 7 * DAY }, default: { name: 'log.retention.hours', value: '168', source: 'DEFAULT_CONFIG', readable: { kind: 'duration', value: 7 * DAY } } })] });
  assert.equal(r.facts.settings[0].same, true);
});

test('what the measures cannot say yet is said, and settings not read are never « no limit »', () => {
  const none = (over: Partial<EffectivePartition>) => [part(0, { kept_ms: undefined, ...over }), part(1, { kept_ms: undefined, ...over })];
  const unread = read({ parts: none({ verdict: 'unknown', reason: 'no_config' }), setMs: -1 });
  assert.equal(unread.said, 'mute | Configuration pas lue | impossible de dire ce qui efface les messages');
  assert.deepEqual([unread.figures.time, unread.figures.size], ['pas lue', 'pas lue']);
  const empty = read({ parts: none({ size: 0 }), setBytes: GIB });
  assert.equal(empty.said, 'mute | Aucun message gardé | Réglé à 7 j, 1 Gio par partition');
  assert.equal(empty.figures.kept, 'aucun');
  const full = read({ parts: none({ verdict: 'unknown', reason: 'no_rate' }), setBytes: GIB });
  assert.equal(full.verdict.nom, 'La limite de place est atteinte');
});

test('nothing deleted yet, and a size that is going to erase', () => {
  const facts = read({ parts: [part(0, { verdict: 'size_soon', kept_ms: 2 * DAY })] }).facts;
  const soon = topline({ facts: { ...facts, state: 'size_soon', soon: { inMs: DAY, keptMs: 2 * DAY } }, words });
  assert.equal(`${soon.verdict.nom} | ${soon.verdict.texte}`, 'La place va effacer avant 7 j | limite atteinte dans ≈ 1 j, il restera alors ≈ 2 j');
  const young = topline({ facts: { ...facts, state: 'not_yet' }, words });
  assert.equal(`${young.verdict.nom} | ${young.verdict.texte}`, 'Rien n’est encore supprimé | Réglé à 7 j');
  assert.equal(young.items.find((i) => i.id === 'kept')!.valeur, 'rien');
});

test('the bubble of the size says the partitions filling up and the tiered storage', () => {
  const soon = read({ setBytes: 2 * GIB, parts: [part(0), part(1, { verdict: 'size_soon', reached_in_ms: 2 * DAY }), part(2, { verdict: 'size_soon', reached_in_ms: DAY })] });
  assert.equal(soon.items.find((i) => i.id === 'size')?.bulle, 'Au débit actuel, 2 partitions atteindront leur limite de taille ; la première, p2, dans ≈ 1 j.');
  assert.equal(read().items.find((i) => i.id === 'size')?.bulle, undefined);
  const aged = read({ parts: [part(0, { age_min_ms: DAY, age_max_ms: 3 * DAY }), part(1)] });
  assert.equal(aged.facts.oldestMs, 2 * DAY);
});
