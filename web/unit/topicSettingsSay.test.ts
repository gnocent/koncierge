// What each setting of a topic is said to do, by code of the server and by key, in French and in English: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ConfigEffect, ConfigEntry } from '../src/lib/api/topics.ts';
import type { SettingsFacts } from '../src/pages/topic/settings/facts.ts';

const PREFS = "data:text/javascript,export const prefs = globalThis.prefsOfTest ??= { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { settingSay, valueSay, originSay, fromSay } = await import('../src/pages/topic/settings/say.ts');
const catalogues = await import('../src/lib/i18n/topicSettings.ts');
const { prefs } = (await import('./prefs.svelte' as string)) as { prefs: { lang: 'fr' | 'en' } };

function wordsOf(lang: 'fr' | 'en') {
  const catalogue = catalogues[lang] as Record<string, string>;
  const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
  return { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
}

const DAY = 86_400_000;
const facts = (over: Partial<SettingsFacts> = {}) => ({ erase: true, compact: false, setMs: 7 * DAY, partitions: [], ...over }) as SettingsFacts;
const setting = (key: string, value: string, effect?: ConfigEffect) => ({ key, value, source: 'DYNAMIC_TOPIC_CONFIG', mine: true, same: false, origin: 'topic' as const, ok: effect?.ok ?? true, level: null, ...(effect ? { effect } : {}) });

function both(s: ReturnType<typeof setting>, f = facts()): [string, string] {
  return (['fr', 'en'] as const).map((lang) => {
    prefs.lang = lang;
    const r = settingSay(s, f, wordsOf(lang));
    return `${r.says} | ${r.why}`;
  }) as [string, string];
}

const judged: [string, ConfigEffect['code'], ConfigEffect['params'], boolean, string, string, Partial<SettingsFacts>?][] = [
  ['retention.bytes', 'unlimited', undefined, true, 'La place n’est pas limitée | Seul le temps efface', 'Space is not limited | Only time erases'],
  ['retention.bytes', 'size_first', { partitions: 1, partition: 3, kept_ms: 2 * DAY }, false, 'p3 l’atteint avant 7 j | Elle garde 2 j', 'p3 reaches it before 7 d | It keeps 2 d'],
  ['retention.bytes', 'size_first', { partitions: 4, kept_ms: 2 * DAY }, true, '4 partitions l’atteignent | Elles gardent 2 j au moins', '4 partitions reach it | They keep at least 2 d'],
  ['retention.bytes', 'not_reached', { fill: 0.42 }, true, 'Aucune partition ne l’atteint | La plus grosse en prend 42 %', 'No partition reaches it | The largest takes 42 % of it'],
  ['retention.ms', 'not_applied', undefined, true, 'Sans effet ici | Le topic est compacté, pas effacé', 'No effect here | The topic is compacted, not erased'],
  ['retention.ms', 'forever', undefined, true, 'Le temps n’efface rien | ', 'Time erases nothing | '],
  ['retention.ms', 'reader_at_end', { group: 'billing', behind_ms: 6 * DAY }, false, 'Un lecteur arrive au bout | billing : 6 j de retard', 'A reader is reaching the edge | billing: 6 d behind'],
  ['retention.ms', 'kept', { kept: 12, of: 12 }, true, 'Toutes les partitions les gardent | ', 'Every partition keeps them | '],
  ['retention.ms', 'kept', { kept: 9, of: 12 }, true, '9 partitions sur 12 les gardent | ', '9 partitions out of 12 keep them | '],
  ['min.insync.replicas', 'none_may_stop', { replicas: 3 }, false, 'Aucun broker ne peut tomber | Il faut les 3 copies pour écrire', 'No broker may stop | All 3 copies are required to write'],
  ['min.insync.replicas', 'one_copy', undefined, false, 'Une seule copie suffit | Un broker perdu peut perdre des messages', 'A single copy is enough | A lost broker may lose messages'],
  ['min.insync.replicas', 'may_stop', { brokers: 1 }, true, '1 broker peut tomber | Les écritures continuent', '1 broker may stop | Writes go on'],
  ['unclean.leader.election.enable', 'never_stale', undefined, true, 'Jamais un leader en retard | ', 'Never a leader that is behind | '],
  ['unclean.leader.election.enable', 'stale_leader', undefined, false, 'Un leader en retard peut être élu | ', 'A leader that is behind may be elected | '],
];

test('one sentence by code of the server', () => {
  for (const [key, code, params, ok, fr, en, over] of judged) assert.deepEqual(both(setting(key, '1', { ok, code, params }), facts(over)), [fr, en], code);
});

test('one sentence by key that is never judged', () => {
  const cases: [string, string, string, string, Partial<SettingsFacts>?][] = [
    ['cleanup.policy', 'delete', 'Les plus vieux sont effacés | ', 'The oldest are erased | '],
    ['cleanup.policy', 'compact', 'Chaque clé garde sa dernière valeur | ', 'Each key keeps its latest value | ', { compact: true }],
    ['segment.bytes', '3600000', 'Un segment rempli en 1 h 00 | On efface par segment entier', 'A segment filled in 1 h 00 | Erased one whole segment at a time', { partitions: [{ partition: 0, verdict: 'time', size: 1, write_bytes: 1000 }] }],
    ['segment.bytes', '3600000', 'Le log est coupé en segments | On efface par segment entier', 'The log is cut into segments | Erased one whole segment at a time'],
    ['segment.ms', '1000', 'Un segment dure ce temps au plus | ', 'A segment lasts this long at most | '],
    ['max.message.bytes', '1000', 'Un message plus gros est refusé | ', 'A larger message is refused | '],
    ['compression.type', 'producer', 'Gardée telle qu’elle arrive | ', 'Kept as it arrives | '],
    ['compression.type', 'zstd', 'Le broker recompresse | ', 'The broker recompresses | '],
    ['message.timestamp.type', 'LogAppendTime', 'Daté à l’écriture | ', 'Dated when written | '],
    ['message.timestamp.type', 'CreateTime', 'Daté par le producteur | ', 'Dated by the producer | '],
  ];
  for (const [key, value, fr, en, over] of cases) assert.deepEqual(both(setting(key, value), facts(over)), [fr, en], `${key}=${value}`);
});

test('no sentence without a judgement, nor for a key outside the catalogue', () => {
  assert.deepEqual(both(setting('retention.ms', '1')), [' | ', ' | ']);
  assert.deepEqual(both(setting('index.interval.bytes', '1')), [' | ', ' | ']);
});

test('the value, the origin and the default', () => {
  prefs.lang = 'fr';
  const words = wordsOf('fr');
  const entry: Pick<ConfigEntry, 'value' | 'readable'> = { value: '604800000', readable: { kind: 'duration', value: 7 * DAY } };
  assert.equal(valueSay(entry, 'retention.ms', words), '7 j');
  assert.equal(valueSay({ value: '-1', readable: { kind: 'bytes', code: 'unlimited' } }, 'retention.bytes', words), 'sans limite');
  assert.equal(valueSay({ value: '' }, 'x', words), 'vide');
  const mine = { ...setting('retention.ms', '1'), default: { name: 'log.retention.hours', value: '168', source: 'DEFAULT_CONFIG', readable: entry.readable } };
  assert.deepEqual([originSay(mine, words), fromSay(mine, words)], ['ce topic', 'défaut : 7 j']);
  assert.equal(fromSay({ ...mine, same: true }, words), 'posé, égal au défaut');
  assert.equal(fromSay({ ...mine, mine: false, origin: 'brokers' }, words), 'fixé sur les brokers');
});
