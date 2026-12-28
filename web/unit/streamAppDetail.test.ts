// The right column of a Streams application: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StreamApp } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { byDefault, detail, parse, todo } = await import('../src/pages/stream/detail.ts');
const { shares } = await import('../src/pages/stream/health.ts');
const words = { t: (key: string, v: Record<string, unknown> = {}) => [key, ...Object.values(v)].join(' '), tn: (key: string, n: number) => `${key} ${n}` } as never;

const app = (o: Partial<StreamApp> = {}) => ({
  at: 2e9, now_ms: 2e9, live: true, name: 'app', findings: [], checks: [], stores: [], lag_known: true, sources: [], subtopologies: [{ index: 0 }],
  repartitions: [{ topic: 'app-x-repartition', from: 0, to: 1, certain: true, partitions: 3, lag: 0, behind_ms: 0 }], ...o,
} as unknown as StreamApp);

test('an address chooses an object; nothing else does', () => {
  assert.deepEqual(parse('rep:a:b'), { kind: 'rep', key: 'a:b' });
  assert.equal(parse('topic:a'), null);
  assert.equal(parse(null), null);
  assert.deepEqual(byDefault(app(), 'activity'), { kind: 'step', key: '0' });
});

test('what to do: a paragraph a problem, the names in bold, the group that reads is linked', () => {
  const said = todo(app({ findings: [{ code: 'repart_stuck', level: 'warn', topic: 'app-x-repartition' }, { code: 'foreign_reader', level: 'warn', group: 'other' }] } as never), words);
  assert.equal(said.length, 2);
  assert.deepEqual(said.map((p) => p.group), [undefined, 'other']);
  assert.deepEqual(said[1].parts.filter((s) => s.strong).map((s) => s.text), ['app', 'other']);
  assert.equal(todo(app(), words).length, 1);
});

test('a repartition can be watched; an instance says the rates set aside', () => {
  assert.ok(detail(app(), { kind: 'rep', key: 'app-x-repartition' }, words)!.ways.includes('alert'));
  const gone = app({ presence: { instances: [{ id: 'i', host: 'h' }] }, estimates: [{ id: '', excluded: { short: 2, small: 1 } }] } as never);
  assert.ok(detail(gone, { kind: 'instance', key: 'i' }, words)!.rows.some((r) => r.label === 'sapp.detail.excluded' && r.value === '3'));
});

test('a tile whose words need more takes it from the others, and the row is always filled', () => {
  assert.deepEqual(shares([0, 0], 100), [50, 50]);
  assert.deepEqual(shares([60, 10, 10], 120), [60, 30, 30]);
  assert.deepEqual(shares([90, 30], 60), [45, 15]);
});

test('an instance says each restoration with why it was not retained, and the span of the rates', () => {
  const a = app({
    instances: { known: true, items: [{ id: 'i', host: 'h', threads: [] }], before: {} },
    restores: [{ receiver: 'i@h', from: 1e9, verdict: 'kept' }, { receiver: 'i@h', from: 1.5e9, verdict: 'short' }],
    estimates: [{ id: 'i', host: 'h', rate: 10, others: [30, 20], excluded: {} }],
  } as never);
  const rows = detail(a, { kind: 'instance', key: 'i' }, words)!.rows;
  assert.deepEqual(rows.map((r) => r.value).filter((v) => /verdict|retained/.test(v)), ['streams.rest.verdict.short', 'sapp.detail.retained']);
  assert.match(rows.find((r) => r.label === 'sapp.detail.rate')!.value, /^sapp\.detail\.rates /);
});

test('a repartition never purged leads to the rights on its topic', () => {
  const said = todo(app({ findings: [{ code: 'repart_stuck', level: 'warn', topic: 'app-x-repartition' }] } as never), words);
  assert.equal(said[0].rights, 'app-x-repartition');
  assert.equal(todo(app(), words)[0].rights, undefined);
});

const { waiting } = await import('../src/pages/stream/topology.ts');
const { steps } = await import('../src/pages/stream/steps.ts');

test('a repartition without position is not said up to date', () => {
  const a = app({ repartitions: [{ topic: 'app-x-repartition', from: 0, to: 1, certain: false, partitions: 3, lag: 0, lag_known: false, behind_ms: null }] } as never);
  const rows = detail(a, { kind: 'rep', key: 'app-x-repartition' }, words)!.rows;
  assert.equal(rows.find((r) => r.label === 'sapp.col.lag')!.value, 'sapp.life.unmeasured');
  assert.equal(rows.find((r) => r.label === 'sapp.col.oldest')!.value, '–');
});

test('an undated backlog beside a topic on time leaves the age of the step unknown', () => {
  const src = (lag: number, behind_ms: number | null, topic = 'a') => ({ topic, lag, lag_known: true, behind_ms });
  const two = (first: number | null) => app({ sources: [src(0, first), src(40_000, null, 'b')] } as never);
  assert.equal(waiting(two(0), 0).behind_ms, null);
  assert.equal(waiting(two(90_000), 0).behind_ms, 90_000);
  // Folded among the others, such a step is not said up to date.
  const many = app({
    behind_judged: true, anomalies: [], stores: [], sources: [src(0, 0)], subtopologies: Array.from({ length: 13 }, (_, index) => ({ index, partitions: 1 })),
    repartitions: Array.from({ length: 12 }, (_, i) => ({ topic: `r${i}`, from: i, to: i + 1, lag: i < 8 ? 5 : i === 11 ? 40 : 0, lag_known: true, behind_ms: i < 8 ? 900_000 : i === 11 ? null : 0 })),
  } as never);
  assert.equal(steps(many, { width: 1100, height: 600, q: '', word: 'étape' }).rest!.upToDate, false);
});

test('an instance left at the end of its own last span, not at the last drop of the count', () => {
  const a = app({
    instances: { known: true, items: [], before: { drop_to: 1.9e9 } },
    presence: { instances: [{ id: 'i', host: 'h', spans: [{ from: 1e9, to: 1.2e9 }, { from: 1.3e9, to: 1.4e9 }] }] },
  } as never);
  assert.equal(detail(a, { kind: 'instance', key: 'i' }, words)!.at, 1.4e9);
});

test('a rising lag is advised on its step, from the finding of the server', () => {
  const said = todo(app({ findings: [{ code: 'rising', level: 'warn', step: 2, value: 5000 }] } as never), words);
  assert.equal(said.length, 1);
  assert.equal(said[0].parts.map((p) => p.text).join(''), 'slist.todo.rising app 2');
});

test('the only copy of a state says its broker; several say their count, the list in the bubble', () => {
  const store = (brokers: number[]) => detail(app({ stores: [{ name: 'b', changelog: 'c', subtopology: 0 }], checks: [{ check: 'one_copy', topic: 'c', brokers }] } as never), { kind: 'store', key: 'b' }, words)!.rows.find((r) => r.label === 'sapp.detail.spread')!;
  assert.equal(store([3]).value, 'sapp.detail.brokerIs 3');
  assert.deepEqual([store([1, 2]).value, store([1, 2]).title], ['sapp.detail.brokers 2', 'sapp.detail.brokerList 1, 2']);
});
