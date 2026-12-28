// What the drawing and the words of the readers of a topic must not claim: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { EffectiveRetention, TopicReaderPlace, TopicReaders } from '../src/lib/api/topics.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { gridKeys, readerFacts } = await import('../src/pages/topic/readers/facts.ts');
const { bodyPaths, gapEnds, lostBox } = await import('../src/pages/topic/readers/frame.ts');
const { allRead, crowdReadSay, flagSay, leftSay, rowSay, trendSay } = await import('../src/pages/topic/readers/say.ts');
const { topline } = await import('../src/pages/topic/readers/top.ts');
const { exportRows, readerDetail } = await import('../src/pages/topic/readers/detail.ts');
const { readerRows } = await import('../src/pages/topic/readers/table.ts');
const { fr } = await import('../src/lib/i18n/topicReaders.ts');
const catalogue = fr as Record<string, string>;
const t = ((key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`)) as never as (key: string, vars?: object) => string;
const tn = (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n });
const words = { t, tn } as never;

const H = 3_600_000, D = 24 * H, NOW = 1_798_114_267_000;
const group = (over: Partial<TopicReaderPlace> = {}): TopicReaderPlace => ({ group: 'g', state: 'Stable', members: 3, rate: 10, lag: 0, ...over });
const answer = (items: TopicReaderPlace[], over: Partial<TopicReaders> = {}): TopicReaders => ({ at: NOW, live: true, partitions: [0, 1], items, ...over });
const retention = (verdict: EffectiveRetention['verdict'], over: Partial<EffectiveRetention> = {}): EffectiveRetention => ({ verdict, set_ms: 7 * D, set_bytes: -1, counts: {}, partitions: [], ...over });
const facts = (items: TopicReaderPlace[], state?: string) => readerFacts(answer(items), retention('time'), state);
const one = (over: Partial<TopicReaderPlace>) => facts([group(over)]).readers[0];
const late = (ms: number, over: Partial<TopicReaderPlace> = {}) => group({ lag: 100, behind: { lo: ms, hi: ms, age: ms }, ...over });

test('1: without a known reader, never « nobody reads »', () => {
  for (const state of ['unmeasured', 'under_replicated', 'offline', 'watch']) assert.equal(facts([], state).unknown, true, state);
  for (const state of ['no_reader', 'ok']) assert.equal(facts([], state).unknown, false, state);
  assert.equal(facts([group()], 'unmeasured').unknown, false);
  const top = topline({ facts: facts([], 'unmeasured'), words });
  assert.deepEqual([top.verdict.niveau, top.verdict.nom], ['mute', t('tread.unknownReaders')]);
});

test('2: a partition without a date is not painted as read up to now', () => {
  const rows = [3600, null].map((age, i) => ({ id: i, age, lag: 9000, lost: 0, open: false, pastEnd: false, start: null }));
  const scale = { x: (age: number) => 1000 - age / 10, ticks: [], span: 7200 };
  const body = bodyPaths(rows, scale, 1000, 0, 100);
  assert.match(body.unknown, /^M280 50\.0H1000V100/);
  assert.doesNotMatch(body.left, /H1000\.0/);
  assert.match(body.left, /V50\.0H1000Z$/);
});

test('3: a partition with neither age nor lag forbids « up to date »', () => {
  const r = one({ lag: 0, positions: { age_s: [0, null], lag: [0, null] } });
  assert.deepEqual([r.kind, r.word], ['unmeasured', 'unmeasured']);
});

test('4: a loss served by partition only is said and hatched', () => {
  const g = one({ lag: 500, behind: { lo: H, hi: H, age: H }, positions: { age_s: [3600, 0], lag: [500, 0], lost: [40, null] } });
  assert.equal(g.lost, 40);
  const x = (age: number) => 1000 - age / 10;
  // Position older than the oldest kept: up to it. Without a limit to reach: a stub.
  assert.deepEqual(lostBox({ ...g.rows![0], age: 7200, start: 3600 }, x, 1000, 9000), { x: 280, w: 360 });
  assert.deepEqual(lostBox({ ...g.rows![0], start: null }, x, 1000, 3600), { x: 640, w: 12 });
  assert.equal(lostBox(g.rows![1], x, 1000, 9000), null);
  assert.notEqual(bodyPaths(g.rows!, { x, ticks: [], span: 3600 }, 1000, 0, 100).lost, '');
  assert.equal(readerDetail(g, { at: NOW / 1000, endless: false, words }).rows.find((r) => r.label === t('tread.side.erased'))?.value, '40');
});

test('5: the gap goes from the oldest behind, stopped included, to the most recent up to date', () => {
  const f = facts([late(5 * 60_000, { group: 'a' }), late(12 * D, { group: 'b', members: 0 }), group({ group: 'c' }), late(30_000, { group: 'd' })]);
  assert.deepEqual(gapEnds(f.readers), { from: 12 * 86_400, to: 0 });
});

test('6: a least age is never said as exact', () => {
  const g = one({ lag: 9, behind: { lo: H, hi: H, open: true }, positions: { age_s: [3420, 0], lag: [9, 0], open: [0] } });
  assert.match(flagSay(g, NOW / 1000, words), new RegExp(t('tread.flag.before', { time: '' }).trim()));
  assert.ok(rowSay(g.rows![0], false, words).includes(t('tread.table.moreThan', { d: '57 min' })));
});

test('7: « catches up » with an estimate only, « all of it » with every rate known', () => {
  const reads = (state: string, share: number) => crowdReadSay(one(late(H, { catchup: { state } as never })), share, words);
  assert.match(reads('keeping_pace', 1), /100/);
  assert.notEqual(reads('keeping_pace', 1), t('tread.crowd.catches'));
  assert.equal(reads('eta', 1.25), t('tread.crowd.catches'));
  assert.equal(allRead([one({})]), true);
  assert.equal(allRead([one({}), one({ type: 'share' })]), false);
  assert.equal(allRead([one({ rate_unknown: true })]), false);
});

test('8: stuck with its members: it does not keep up, nothing is read', () => {
  const stuck = late(H, { rate: 0, catchup: { state: 'stopped' } as never });
  const f = facts([stuck]);
  assert.deepEqual(trendSay(f.readers[0], NOW / 1000, words), { text: t('tread.trend.stopped'), bad: true });
  assert.ok(topline({ facts: f, words }).items.some((i) => i.id === 'never' && i.valeur === tn('tread.never', 1)));
  assert.equal(readerDetail(f.readers[0], { at: NOW / 1000, endless: false, words }).rows.find((r) => r.label === t('tread.side.catch'))?.value, t('tread.side.never'));
});

test('9: « without reading » counts from the last advance, not the oldest unread', () => {
  const tile = (over: Partial<TopicReaderPlace>) => topline({ facts: facts([late(10 * 60_000, { members: 0, ...over })]), words }).items[0];
  assert.deepEqual([tile({ last_advance: NOW - 5 * D }).libelle, tile({ last_advance: NOW - 5 * D }).valeur.startsWith('5')], [t('tread.idle'), true]);
  assert.equal(tile({}).libelle, t('tread.oldest'));
});

test('10: the margin keeps its reserves, a share group has none', () => {
  const left = { retention_left: { ms: 5 * D } };
  assert.equal(leftSay(one(left), false, words, true), t('tread.left.most', { d: leftSay(one(left), false, words) }));
  assert.equal(leftSay(one({ ...left, type: 'share' }), false, words), '–');
  const f = readerFacts(answer([group({ retention_left: { ms: D, open: true, bytes_too: true } }), group({ group: 's', type: 'share', ...left })]), retention('size', { median_ms: 2 * D }));
  const out = exportRows(readerRows({ facts: f }), f, words);
  assert.deepEqual(out.map((r) => [r.seconds_before_loss, r.seconds_before_loss_is_at_most, r.size_may_erase_earlier]), [[86_400, true, true], [null, null, null]]);
});

test('12: the curves are asked again when the readers change, not their order', () => {
  const [a, b] = [one({ group: 'a' }), one({ group: 'b' })];
  assert.equal(gridKeys([b, a], 'top', 200), gridKeys([a, b], 'top', 200));
  assert.equal(gridKeys([b, a], 'top', 200), 'a|top\nb|top');
});
