// The facts, the verdict and the figures at the head of the Partitions tab of a topic, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ClusterMap } from '../src/lib/api/home.ts';
import type { DistAxis, Distribution, PartitionInfo, TopicDetail } from '../src/lib/api/topics.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { partsFacts, producersSaid } = await import('../src/pages/topic/parts/facts.ts');
const { topline } = await import('../src/pages/topic/parts/top.ts');
const { fr } = await import('../src/lib/i18n/topicParts.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
/** Six brokers, two by rack. */
const map = { racks: ['a', 'b', 'c'].map((name, r) => ({ name, machines: [{ name: `h${r}`, brokers: [2 * r + 1, 2 * r + 2].map((id) => ({ id, host: `h${r}`, lost: false })) }] })) } as unknown as ClusterMap;
const part = (id: number, over: Partial<PartitionInfo> = {}): PartitionInfo => ({ id, leader: 1 + (id % 2), replicas: [1 + (id % 2), 3, 5], isr: [1 + (id % 2), 3, 5], size: 300, rate: 10, ...over });
const axis = (key: DistAxis['key'], values: number[], over: Partial<DistAxis> = {}): DistAxis => ({ key, values: values.map((value, i) => ({ id: String(i), value })), reference: 10, reference_kind: 'median', level: 'ok', ...over });

interface Case { parts?: PartitionInfo[]; produced?: number[]; heavy?: string[]; size?: string[]; late?: Distribution['late']; lag?: number[]; stale?: number; unmeasured?: boolean }

function read({ parts = range(4).map((i) => part(i)), produced, heavy, size, late = [], lag, stale, unmeasured }: Case = {}) {
  const n = parts.length;
  const none = unmeasured ? { note: 'unmeasured' as const, values: [] } : {};
  const dist = {
    axes: [
      axis('size', range(n).map(() => 100), { reference: 100, ...(size ? { outliers: size } : {}), ...none }),
      axis('produced', produced ?? range(n).map(() => 10), { ...(heavy ? { outliers: heavy } : {}), ...none }),
      axis('lag', lag ?? range(n).map(() => 0)),
    ],
    late,
  } as unknown as Distribution;
  const topic = { partitions: parts, summary: {} } as unknown as TopicDetail;
  const facts = partsFacts(topic, map, dist);
  const top = topline({ facts, topic, stale, words });
  return { facts, ...top, said: `${top.verdict.niveau} | ${top.verdict.nom} | ${top.verdict.texte}`, figures: Object.fromEntries(top.items.map((i) => [i.id, i.valeur])) };
}

const late = (partition: number, level: 'warn' | 'bad' = 'bad', behind_ms = 400_000) => ({ partition, group: 'billing', lag: 100, behind_ms, level, others: 0 });

test('evenly spread, and the four figures', () => {
  const r = read();
  assert.equal(r.said, 'ok | Bien réparties | aucune ne pèse plus que les autres');
  assert.deepEqual(r.figures, { disk: '1,2 Kio', rate: '40 msg/s', copies: '12 sur 12', leaders: '4 sur 4' });
});

test('a single partition, and nothing measured', () => {
  assert.equal(read({ parts: [part(0)] }).said, 'ok | Une seule partition | un seul membre peut la lire à la fois');
  assert.equal(read({ unmeasured: true }).said, 'mute | Répartition pas mesurée | ');
});

test('a cluster that cannot be reached comes first', () => {
  assert.equal(read({ stale: 3600, parts: [part(0, { leader: -1 })] }).said, 'warn | Cluster injoignable | depuis 01:00, voici la dernière lecture');
});

test('offline, before the copies behind', () => {
  const r = read({ parts: [part(0, { leader: -1, isr: [] }), part(1)] });
  assert.equal(r.said, 'bad | 1 partition hors ligne | ni écrites ni lues : plus de leader');
  assert.equal(r.figures.leaders, '1 sur 2');
});

test('copies behind, all on one broker', () => {
  const r = read({ parts: [part(0, { isr: [1, 3] }), part(1, { isr: [2, 3] })] });
  assert.equal(r.said, 'bad | 2 copies en retard | toutes sur le broker 5');
  assert.equal(r.figures.copies, '4 sur 6');
  assert.deepEqual(r.facts.brokers.find((b) => b.id === 5)!.behind, [0, 1]);
});

test('a partition that stands out: its share, how many times an ordinary one', () => {
  const r = read({ produced: [70, 10, 10, 10], heavy: ['0'], late: [late(0)] });
  assert.equal(r.said, 'warn | p0 : 70 % | des messages produits, sur 4 partitions');
  assert.equal(r.figures.skew, '×7,0');
  assert.equal(r.items.at(-1)!.libelle, 'p0, face à une ordinaire');
  assert.equal(read({ size: ['2'] }).verdict.texte, 'de la place, sur 4 partitions');
});

test('read late: the partitions of `late`, the colour of the worst', () => {
  const r = read({ late: [late(2, 'warn', 90_000), late(0, 'warn')], lag: [60, 0, 20, 20] });
  assert.equal(r.said, 'warn | Retard sur p0 et p2 | 80 % des messages non lus');
  assert.deepEqual(r.facts.late!.map((p) => p.id), [0, 2]);
  assert.equal(read({ late: [late(1)], lag: [1, 999, 0, 0] }).said, 'bad | Retard sur p1 | plus de 99 % des messages non lus');
});

test('moving, then copies of one rack', () => {
  const r = read({ parts: [part(0, { adding: [6], replicas: [1, 3, 5, 6], isr: [1, 3, 5] }), part(1)] });
  assert.equal(r.said, 'mute | 1 partition en déplacement | réaffectation en cours');
  assert.equal(r.figures.copies, '6 sur 6');
  const one = read({ parts: [part(0, { replicas: [1, 2], isr: [1, 2] }), part(1)] });
  assert.equal(one.figures['one-rack'], '1 sur 2');
});

test('what is not measured is null, never 0', () => {
  const r = read({ unmeasured: true, parts: [part(0, { size: undefined, rate: undefined }), part(1, { size: undefined, rate: undefined })] });
  assert.deepEqual(r.facts.partitions[0].weight, { size: null, produced: null, read: null, lag: 0 });
  assert.equal(r.figures.disk, '–');
  assert.equal(r.figures.rate, '–');
});

test('a measured zero of producers is written 0, only an absent count is unknown', () => {
  assert.equal(producersSaid(0, 'inconnu', String), '0');
  assert.equal(producersSaid(undefined, 'inconnu', String), 'inconnu');
});
