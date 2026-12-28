// The cases where the Configuration tab of a topic said more than it knew, or advised against the data: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ConfigEntry, EffectivePartition, TopicDetail } from '../src/lib/api/topics.ts';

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
const { advice } = await import('../src/pages/topic/settings/advice.ts');
const { settingSay, fromSay } = await import('../src/pages/topic/settings/say.ts');
const { keptFrame } = await import('../src/pages/topic/settings/kept.ts');
const { fr } = await import('../src/lib/i18n/topicSettings.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const DAY = 86_400_000;
const GIB = 1024 ** 3;
const part = (partition: number, over: Partial<EffectivePartition> = {}): EffectivePartition => ({ partition, verdict: 'time', size: GIB, kept_ms: 7 * DAY, ...over });
const parts = (n: number, over: (i: number) => Partial<EffectivePartition> = () => ({})) => Array.from({ length: n }, (_, i) => part(i, over(i)));
const entry = (key: string, value: string, over: Partial<ConfigEntry> = {}): ConfigEntry => ({ key, value, source: 'DYNAMIC_TOPIC_CONFIG', ...over });

function read({ items = [] as ConfigEntry[], partitions = parts(2), policy = 'delete', rf = 3, setMs = 7 * DAY, denied = false } = {}) {
  const topic = { summary: { replication: rf, policy }, config: {}, retention: { set_ms: setMs, set_bytes: -1, early: 0, verdict: 'time', partitions } } as unknown as TopicDetail;
  const facts = settingsFacts({ topic, config: { items, ...(denied ? { reason: 'denied' as const } : {}) }, readers: [{ group: 'a' }] as never });
  const top = topline({ facts, words });
  return { facts, top, said: `${top.verdict.niveau} | ${top.verdict.nom} | ${top.verdict.texte}`, todo: advice({ facts, words }).map((a) => a.texte).join(' / ') };
}

test('one partition without a measure: no green, no « Rien », and how many were measured', () => {
  for (const reason of ['no_rate', 'no_size'] as const) {
    const r = read({ partitions: parts(12, (i) => (i ? { verdict: 'unknown', reason } : {})) });
    assert.equal(r.said, 'mute | Réglé à 7 j | mesuré sur 1 partition de 12');
    assert.equal(r.todo, '');
    assert.doesNotMatch(read({ setMs: -1, partitions: parts(2, (i) => (i ? { verdict: 'unknown', reason } : {})) }).said, /^ok/);
  }
});

test('compact and delete: the old messages are erased too', () => {
  const r = read({ policy: 'compact,delete' });
  assert.equal(r.said, 'mute | Compacté et effacé après 7 j | les vieux messages sont aussi effacés');
  assert.equal(r.todo, '');
  const s = r.facts;
  assert.equal(settingSay({ ...entry('cleanup.policy', 'compact,delete'), mine: true, same: false, origin: 'topic', ok: true, level: null }, s, words).says, 'Compacté, et les vieux effacés');
  const soon = topline({ facts: { ...s, state: 'size_soon', soon: { inMs: DAY, keptMs: 2 * DAY } }, words });
  assert.equal(soon.verdict.nom, 'La place va effacer avant 7 j');
  assert.equal(read({ policy: 'compact' }).todo, '');
});

const minIsr = (value: string, rf: number) =>
  entry('min.insync.replicas', value, { effect: { ok: false, level: 'warn', code: 'none_may_stop', params: { replicas: rf } } });

test('min.insync.replicas is never brought down to 1', () => {
  const two = read({ rf: 2, items: [minIsr('2', 2)] });
  assert.equal(two.todo, 'Ajouter une troisième copie. En attendant, un broker arrêté bloque les écritures acks=all.');
  const three = read({ rf: 3, items: [minIsr('3', 3)] });
  assert.match(three.todo, /^Ramener min.insync.replicas à 2 /);
});

test('more copies required than there are: the writes are already refused, in red', () => {
  const r = read({ rf: 2, items: [minIsr('3', 2)] });
  assert.equal(r.said, 'bad | Écritures acks=all refusées | 3 copies exigées, le topic en a 2');
  assert.equal(r.todo, 'Ajouter des copies : les écritures acks=all sont déjà refusées, min.insync.replicas vaut 3 pour un facteur de réplication de 2.');
  assert.equal(r.facts.settings[0].level, 'bad');
  assert.equal(settingSay(r.facts.settings[0], r.facts, words).says, 'Les écritures acks=all sont refusées');
  assert.equal(r.top.items[3].niveau, 'bad');
});

test('a value without an origin is never « Kafka default »', () => {
  const inherited = [
    read({ denied: true, items: [entry('segment.bytes', '10', { source: '' })] }),
    read({ items: [entry('retention.ms', '10', { source: 'DEFAULT_CONFIG' })] }),
  ];
  for (const r of inherited) {
    assert.equal(r.facts.settings[0].origin, 'unknown');
    assert.equal(fromSay(r.facts.settings[0], words), 'hérité, origine non donnée');
  }
  assert.equal(read({ items: [entry('segment.bytes', '10', { source: 'DEFAULT_CONFIG' })] }).facts.settings[0].origin, 'kafka');
});

test('a setting at fault: no green, no « Rien », and it is named', () => {
  const unclean = entry('unclean.leader.election.enable', 'true', { effect: { ok: false, level: 'bad', code: 'stale_leader' } });
  const r = read({ items: [unclean] });
  assert.equal(r.said, 'bad | Un leader en retard peut être élu | unclean.leader.election.enable = true');
  assert.equal(r.todo, 'Revoir unclean.leader.election.enable = true : un leader en retard peut être élu.');
  const one = read({ items: [entry('min.insync.replicas', '1', { effect: { ok: false, level: 'warn', code: 'one_copy' } })] });
  assert.equal(one.said, 'warn | Une seule copie suffit | min.insync.replicas = 1');
  assert.doesNotMatch(one.todo, /^Rien/);
});

test('what is still to come is not drawn as kept, an unknown size is not 0', () => {
  for (const n of [4, 40]) {
    const r = read({ partitions: parts(n, (i) => (i === 0 ? { verdict: 'not_yet' } : i === 1 ? { verdict: 'size_soon', kept_ms: 30 * DAY } : i === 2 ? { verdict: 'unknown', reason: 'no_size', size: 0, kept_ms: undefined } : { kept_ms: 2 * DAY })) });
    assert.deepEqual([r.facts.low, r.facts.high], [2 * DAY, 2 * DAY]);
    const f = keptFrame({ facts: r.facts, w: 1400, h: 500 });
    if (n === 4) assert.deepEqual([f.rows[0].from, f.rows[1].from, f.rows[2].to], [null, null, null]);
    else {
      assert.equal(f.shape!.unsized.match(/M/g)?.length, 1);
      assert.equal(f.shape!.time!.match(new RegExp(`H${f.left.b.toFixed(1)}V`, 'g'))?.length, 3);
    }
  }
});

test('the size on disk of which a partition was not read is a floor', () => {
  const onDisk = (partitions: EffectivePartition[]) => read({ partitions }).top.items.find((i) => i.id === 'kept')!.valeur;
  const unread = { verdict: 'unknown', reason: 'no_size', size: 0, kept_ms: undefined } as const;
  assert.match(onDisk(parts(2, (i) => (i ? unread : { verdict: 'unknown', reason: 'no_rate', kept_ms: undefined }))), /^≥ 1/);
  assert.match(onDisk(parts(2, () => ({ verdict: 'unknown', reason: 'no_rate', kept_ms: undefined }))), /^2/);
});
