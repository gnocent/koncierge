// The Partitions tab of a topic where it must not mislead: who reopens a partition offline, what is green, what a gesture takes. `npm run test:unit`.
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
const { partsFacts } = await import('../src/pages/topic/parts/facts.ts');
const { axisSaid, brokerBubble, cellBubble, topline } = await import('../src/pages/topic/parts/top.ts');
const { advice, moveOf } = await import('../src/pages/topic/parts/advice.ts');
const { fr } = await import('../src/lib/i18n/topicParts.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const map = (lost: number[] = []) => ({ racks: ['a', 'b', 'c'].map((name, r) => ({ name, machines: [{ name: `h${r}`, brokers: [r + 1].map((id) => ({ id, host: `h${r}`, lost: lost.includes(id) })) }] })) }) as unknown as ClusterMap;
const part = (id: number, over: Partial<PartitionInfo> = {}): PartitionInfo => ({ id, leader: 1, replicas: [1, 2, 3], isr: [1, 2, 3], size: 300, rate: 10, ...over });
const axis = (key: DistAxis['key'], values: number[], over: Partial<DistAxis> = {}): DistAxis => ({ key, values: values.map((value, i) => ({ id: String(i), value })), reference: 10, reference_kind: 'median', level: 'ok', ...over });

function read(parts: PartitionInfo[], axes: DistAxis[] = [], more: Partial<Distribution> = {}, lost: number[] = []) {
  const n = parts.length;
  const base = [axis('size', range(n).map(() => 100)), axis('produced', range(n).map(() => 10))];
  const dist = { axes: [...base.filter((a) => !axes.some((o) => o.key === a.key)), ...axes], late: [], ...more } as unknown as Distribution;
  const topic = { partitions: parts, summary: {} } as unknown as TopicDetail;
  const facts = partsFacts(topic, map(lost), dist);
  const { verdict } = topline({ facts, topic, words });
  return { facts, verdict, said: advice({ facts, topic: 'orders', words }).map((a) => a.texte) };
}

test('offline with a last copy in the ISR or the ELR: that broker is named, and its copy is not « up to date »', () => {
  const isr = read([part(0, { leader: -1, isr: [2] })]);
  assert.deepEqual(isr.facts.partitions[0].last, [2]);
  assert.match(cellBubble({ p: isr.facts.partitions[0], value: 100, broken: false }, 'size', words), /^p0, hors ligne, broker 2 : dernière copie à jour/);
  assert.deepEqual(read([part(0, { leader: -1, isr: [], elr: [3] })]).facts.partitions[0].last, [3]);
});

test('green and « nothing » only when all is measured and nothing is uneven or offered', () => {
  const two = [part(0), part(1)];
  const skew = read(two, [axis('size', [100, 100], { level: 'orange', skew: 10 })]);
  assert.equal(skew.verdict.niveau, 'warn');
  assert.doesNotMatch(skew.said.join(), /Rien/);
  const partial = read(two, [axis('size', [100])]);
  assert.equal(`${partial.verdict.niveau} ${partial.verdict.nom}`, 'mute 1 partition pas mesurée');
  assert.doesNotMatch(partial.said.join(), /Rien/);
  assert.equal(read([part(0, { replicas: [1], isr: [1] }), part(1)], [], { concentrated: true }).verdict.niveau, 'warn');
  const away = read([part(0, { preferred: 2 }), part(1)]);
  assert.equal(away.verdict.niveau, 'warn');
  assert.deepEqual(away.said, []);
});

test('an axis is off only without a value', () => {
  const one = read([part(0)], [axis('size', [100], { note: 'unmeasured' }), axis('lag', [500], { note: 'unmeasured' })]).facts;
  assert.equal(axisSaid(one, 'size', false, words).off, false);
  assert.equal(axisSaid(one, 'lag', false, words).off, false);
  assert.deepEqual(axisSaid(one, 'read', true, words), { off: true, why: 'Débit, lecture et retard n’existent qu’en direct.' });
  const two = [part(0), part(1)];
  assert.equal(axisSaid(read(two, [axis('size', [1, 2], { skew: 1.6 })]).facts, 'size', false, words).tag, '×1,6');
  assert.equal(axisSaid(read(two, [axis('size', [0, 5], { note: 'one_carries_all' })]).facts, 'size', false, words).tag, 'une seule porte tout');
  assert.equal(axisSaid(read(two, [axis('size', [0, 0], { note: 'nothing_to_spread' })]).facts, 'size', false, words).why, 'rien à répartir');
});

test('read late is never « up to date » in a square', () => {
  const p = read([part(0)], [], { late: [{ partition: 0, group: 'g', lag: 50, behind_ms: 259_200_000, level: 'bad', others: 0 }] }).facts.partitions[0];
  assert.equal(cellBubble({ p, value: 50, broken: false }, 'lag', words), 'p0, broker 1, 50 non lus');
});

test('the bubble of a broker: lost, and against the equal share', () => {
  const { facts } = read([part(0)], [axis('replicas_by_broker', [1, 1, 1], { reference: 1 }), axis('leaders_by_broker', [1, 0, 0], { reference: 1 })], {}, [2]);
  assert.match(brokerBubble(facts, facts.brokers[1], words), /broker perdu, machine h1, part égale : 1 copie, 1 leader/);
});

test('« move it » takes the chosen partition alone', () => {
  assert.deepEqual(moveOf('orders', 7), { kind: 'placement.move', topic: 'orders', only: [7] });
});
