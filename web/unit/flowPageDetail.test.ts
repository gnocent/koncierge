// The right column of the Flow screen: the advice and the chosen object: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Flow, FlowNode } from '../src/lib/api/flow.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { detailOf, nodeOf, peopleOf } = await import('../src/pages/flow/detail.ts');
const { adviceOf } = await import('../src/pages/flow/advice.ts');
const { fr } = await import('../src/lib/i18n/flowPage.ts');
const { fr: frame } = await import('../src/lib/i18n/frame.ts');

const catalogue = { ...frame, ...fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const tn = (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars });
const words = { t, tn, bytes: (n: number) => `${n} o`, state: (s: string) => s } as never;
const node = (id: string, more: Partial<FlowNode> = {}) => ({ id, kind: id.startsWith('g:') ? 'group' : 'topic', name: id.slice(2), count: 1, rate: 10, pairs: 1, trouble: 0, readers: 1, ...more }) as FlowNode;
const flow = {
  at: 1_000_000, level: 'topics', reads: { total: 1, late: 1, bad: 1 }, producers: [{ id: 'p:t:orders', count: 3 }],
  topics: [node('t:orders', { rate: 100, trouble: 1, bad: 1, lag: 5000 }), node('t:lone', { readers: 0, no_reader: 1 })],
  groups: [node('g:billing', { rate: 20, lag: 5000, worst_topic: 'orders', trouble: 1, bad: 1 })],
  links: [{ kind: 'read', source: 't:orders', target: 'g:billing', rate: 20, lag: 5000, delay: 250, pairs: 1, trouble: 1, state: 'bad' }],
} as unknown as Flow;
const of = (kind: 'topic' | 'group', name: string, operates = true) => detailOf({ flow, lu: { kind, name }, mute: false, past: false, operates, words })!;
const values = (d: ReturnType<typeof of>) => Object.fromEntries(d.rows.map((r) => [r.label, r.value]));

test('a topic: who reads it, how far, and only what the server gives', () => {
  const v = values(of('topic', 'orders'));
  assert.equal(v['Lu par'], 'billing');
  assert.equal(v['Producteurs'], '3');
  assert.equal(v['Lectures en retard'], '1 sur 1');
  assert.equal(v['Habitude'], undefined);
  assert.equal(v['Volume'], undefined);
});
test('a consumer group: the way to the messages is shut without the right', () => {
  assert.equal(of('group', 'billing', false).ways.find((w) => w.id === 'messages')?.off, true);
  assert.equal(of('group', 'billing').ways.find((w) => w.id === 'messages')?.query?.topic, 'orders');
});
test('the advice names the latest reader, and keeps the topics nobody reads apart', () => {
  const a = adviceOf({ flow, axis: 'topic', zoom: null, mute: false, words: words });
  assert.match(a.text, /^Ouvrir billing : il lit 20 msg\/s quand 100 msg\/s/);
  assert.match(a.note ?? '', /lone/);
});
test('the advice does not say that a consumer group reads « 0 msg/s »: it reads nothing more', () => {
  const none = { ...flow, groups: [{ ...flow.groups![0], rate: 0 }], links: [{ ...flow.links![0], rate: 0 }] } as unknown as Flow;
  assert.equal(adviceOf({ flow: none, axis: 'topic', zoom: null, mute: false, words }).text, 'Ouvrir billing : il est en retard et ne lit plus rien.');
  // The collection mute, no rate is known: nothing says that it stopped.
  assert.doesNotMatch(adviceOf({ flow: none, axis: 'topic', zoom: null, mute: true, words }).text, /ne lit plus/);
});
test('a consumer group that reads faster than its topic is written catches up: another late one comes first, else nothing is urgent', () => {
  const link = (source: string, target: string, rate: number, delay: number) => ({ ...flow.links![0], source, target, rate, delay, trouble: 1 });
  const fast = { ...flow, links: [link(flow.links![0].source, 'g:billing', 300, 900)] } as unknown as Flow;
  assert.equal(adviceOf({ flow: fast, axis: 'topic', zoom: null, mute: false, words }).text, 'Rien d’urgent : billing rattrape son retard, il lit 300 msg/s quand 100 msg/s sont produits.');
  const two = { ...fast, groups: [...flow.groups!, { ...flow.groups![0], id: 'g:slow', name: 'slow' }], links: [link(flow.links![0].source, 'g:billing', 300, 900), link(flow.links![0].source, 'g:slow', 40, 120)] } as unknown as Flow;
  assert.match(adviceOf({ flow: two, axis: 'topic', zoom: null, mute: false, words }).text, /^Ouvrir slow : il lit 40 msg\/s/);
});
test('the node of the chosen object, whose curves are drawn: a broker is named even where the flow has no node of it', () => {
  assert.equal(nodeOf(flow, { kind: 'group', name: 'billing' })?.id, 'g:billing');
  assert.equal(nodeOf(flow, { kind: 'broker', name: '3' })?.id, 'b:3');
  assert.equal(nodeOf(flow, { kind: 'topic', name: 'gone' }), undefined);
});
test('the members: the leader first, twelve partitions named, what nobody holds last', () => {
  const m = (id: string, more: Partial<FlowNode>) => ({ id: `m:${id}`, kind: 'member', name: id, count: 1, rate: 1, ...more }) as FlowNode;
  const l = peopleOf([
    m('free', { count: 0, partitions: 2 }),
    m('slow', { lag: 900 }),
    m('boss', { leader: true, partitions: 15, assigned: Array.from({ length: 13 }, (_, i) => `orders/${i}`) }),
  ]);
  assert.deepEqual(l.map((x) => [x.name, x.kind]), [['boss', 'member'], ['slow', 'member'], ['free', 'unheld']]);
  assert.equal(l[0].held, 'orders : 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11');
  assert.equal(l[0].more, 3);
  assert.equal(l[1].more, 0);
});

test('the ways to what a consumer group reads, and to the schemas and the messages of a topic', () => {
  const ids = (d: ReturnType<typeof of>) => d.ways.map((w) => w.id);
  assert.deepEqual(ids(of('group', 'billing')), ['group', 'groupTopics', 'position', 'onlyHim', 'messages']);
  assert.equal(of('group', 'billing').ways[2].path, '/g/billing/t/orders');
  assert.ok(!ids(of('topic', 'orders')).includes('schemas'));
  const d = detailOf({ flow, lu: { kind: 'topic', name: 'orders' }, mute: false, past: false, operates: true, registry: true, words })!;
  assert.deepEqual(d.ways.find((w) => w.id === 'schemas')?.query, { tab: 'config', view: 'schemas' });
  assert.deepEqual(d.ways.find((w) => w.id === 'topicMessages')?.query, { topic: 'orders' });
});
test('producers not counted say why: a past date, else the reading', () => {
  const none = { ...flow, producers: [] } as Flow;
  const why = (past: boolean) => detailOf({ flow: none, lu: { kind: 'topic', name: 'orders' }, mute: false, past, operates: true, words })!.rows.find((r) => r.label === 'Producteurs')!.title;
  assert.equal(why(true), 'Non comptés à une date passée');
  assert.equal(why(false), 'Non comptés : au-delà de 1 000 partitions, topic replié ou sans réponse');
});

test('the slope of a consumer group is the trend that the server gave, whatever the curve says', () => {
  const lag = { 'g:billing': { cells: [9000, 100] } }; // a curve that falls
  const slope = (trend?: 'rising' | 'stable' | 'falling') => {
    const g = { ...flow, lag_series: lag, groups: [node('g:billing', { rate: 20, lag: 5000, catchup: trend ? { state: 'eta', trend } : undefined })] } as unknown as Flow;
    return values(detailOf({ flow: g, lu: { kind: 'group', name: 'billing' }, mute: false, past: false, operates: true, words })!)['Pente'];
  };
  assert.deepEqual([slope('rising'), slope('stable'), slope('falling'), slope()], ['↗', '→', '↘ se vide', undefined]);
});

test('reduced to brokers, the column writes their part first, then the whole, named', () => {
  const reduced = { ...flow, unreduced: flow } as Flow;
  const here = { ...reduced, topics: [node('t:orders', { rate: 40 })], groups: [node('g:billing', { rate: 8 })] } as Flow;
  const told = (kind: 'topic' | 'group', name: string) => detailOf({ flow: reduced, here, lu: { kind, name }, mute: false, past: false, operates: true, words })!;
  const topic = told('topic', 'orders');
  assert.deepEqual(topic.rows.slice(0, 2).map((r) => [r.label, r.value]), [['Produits', '40 msg/s ici'], ['Sur tous les brokers', '100 msg/s']]);
  assert.equal(values(topic)['Lus'], '20 msg/s ici');
  assert.match(topic.said ?? '', /sans « ici » comptent tous les brokers/);
  const group = values(told('group', 'billing'));
  assert.deepEqual([group['Lit'], group['Sur tous les brokers']], ['8 msg/s ici', '20 msg/s']);
  assert.equal(of('topic', 'orders').said, undefined);
});

test('reduced to brokers, no share of the writes and no whole rack is made of those shown alone', () => {
  const load = (id: number) => ({ id, rack: 'a', rate: 50, read: 0, replication: 0, replicas: 3, partitions: 1, coordinates: 0 });
  const loads = { ...flow, broker_load: [load(1), load(2)] } as Flow;
  const told = (f: Flow, kind: 'broker' | 'rack', name: string) => detailOf({ flow: f, lu: { kind, name }, mute: false, past: false, operates: true, words })!;
  assert.match(told(loads, 'broker', '1').said ?? '', /50/);
  assert.equal(told({ ...loads, unreduced: flow }, 'broker', '1').said, undefined);
  assert.equal(told({ ...loads, unreduced: flow }, 'rack', 'a').said, 'Ces sommes ne comptent que les brokers montrés.');
  assert.equal(told({ ...loads, unreduced: flow, asked_rack: 'a' }, 'rack', 'a').said, undefined);
});
