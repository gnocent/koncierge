// The head, the choice and the advice of the Topics screen: `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { TopicFact, TopicsSummary, Words } from '../src/pages/topics/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { advice, axisCounts, choose, topline } = await import('../src/pages/topics/top.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.replace(/^tboard\./, ''), ...Object.values(vars)].join('|').replace(/\s/g, ' ');
const words: Words = { t: said, tn: (key, n, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };

const row = (name: string, more: Partial<TopicFact> = {}): TopicFact => ({ name, partitions: 3, offline: 0, under_replicated: 0, under_min_isr: 0, bytes: 100, rate: 10, state: 'ok', ...more });
const sum = (more: Partial<TopicsSummary> = {}): TopicsSummary => ({ total: 12, states: { ok: 12 }, late: 0, bytes: 2048, rate: 100, bytes_rate: 1024, read: 50, partitions: 36, faulty_partitions: 0, at_risk: 0, groups: 3, ...more });
const head = (s: TopicsSummary, rows: TopicFact[] = [], stale?: number) => topline({ rows, summary: s, stale, narrow: false, words });
const verdict = (...a: Parameters<typeof head>) => { const v = head(...a).verdict; return [v.niveau, v.nom, v.texte]; };
const late = (name: string, group: string, age_s: number) => row(name, { state: 'late', live_readers: 1, reader: { group, age_s, lag: 9 } });

test('all sound: five figures without the unread one', () => {
  assert.deepEqual(verdict(sum()), ['ok', 'top.sound.other|12|12', 'top.soundWhy']);
  const items = head(sum()).items;
  assert.deepEqual(items.map((i) => i.id), ['size', 'produced', 'read', 'partitions']);
  assert.equal(items[3].libelle, 'top.allReplicated');
  assert.equal(items[3].valeur, 'top.partitions.other|36');
});

test('no topic is not said sound', () => {
  assert.deepEqual(verdict(sum({ total: 0, states: {} })), ['mute', 'top.none', '']);
});

test('a topic without reader is not said sound, and has its figure that filters', () => {
  const s = sum({ states: { ok: 10, no_reader: 2 } });
  assert.deepEqual(verdict(s).slice(0, 2), ['ok', 'top.noFault.other|12|12']);
  const unread = head(s).items.find((i) => i.id === 'unread')!;
  assert.deepEqual([unread.valeur, unread.state], ['2', 'no_reader']);
});

test('offline wins over late, and says its partitions', () => {
  const s = sum({ states: { offline: 1, late: 2, ok: 9 }, late: 2, faulty_partitions: 3 });
  assert.deepEqual(verdict(s, [row('a', { state: 'offline', offline: 3 })]), ['bad', 'top.offline.one|1|12', 'top.noLeader.other|3, top.alsoLate.other|2']);
  // The rows of another state filter: the count of partitions is not said rather than 0.
  assert.equal(head(s, []).verdict.texte, 'top.alsoLate.other|2');
  // A short row leaves a count of 0 out: the sum stays a number.
  assert.equal(head(s, [row('a', { state: 'offline', offline: 3 }), row('b', { offline: undefined })]).verdict.texte, 'top.noLeader.other|3, top.alsoLate.other|2');
  const parts = head(s).items.at(-1)!;
  assert.deepEqual([parts.niveau, parts.state], ['bad', 'under_min_isr,under_replicated']);
});

test('late: by the common cause, by the abandoned, or alone', () => {
  const s = (more: Partial<TopicsSummary>) => sum({ states: { late: 5, ok: 7 }, late: 5, ...more });
  assert.equal(head(s({ cause: { group: 'g', topics: 5 } })).verdict.texte, 'top.allBy|5|g');
  assert.equal(head(s({ cause: { group: 'g', topics: 3 } })).verdict.texte, 'top.manyBy|3|g');
  assert.equal(head(s({ cause: { group: 'g', topics: 2 }, states: { late: 4, abandoned: 1 } })).verdict.texte, 'top.abandoned.one|1');
  assert.equal(head(s({})).verdict.texte, 'top.allOnline');
});

test('amber states, blind, and a cluster out of reach', () => {
  assert.deepEqual(verdict(sum({ states: { under_replicated: 1, ok: 11 } })).slice(0, 2), ['warn', 'top.underReplicated.one|1|12']);
  assert.deepEqual(verdict(sum({ states: { watch: 2, ok: 10 } })).slice(0, 2), ['warn', 'top.watch.other|2|12']);
  assert.equal(verdict(sum({ states: { unmeasured: 12 } }))[0], 'mute');
  assert.deepEqual(verdict(sum(), [], 3600), ['warn', 'top.unreachable', 'top.since|01:00']);
});

test('what is not measured is a dash, never 0', () => {
  const items = head(sum({ bytes: undefined, rate: undefined, bytes_rate: undefined, read: undefined, groups: 0 })).items;
  for (const i of items.slice(0, 3)) assert.deepEqual([i.valeur, i.indisponible], ['–', true]);
});

test('the counts of the axes', () => {
  assert.deepEqual(axisCounts(sum({ late: 3, at_risk: 2, split: { under: 1, over: 4 } })), { lag: 3, retention: 2, split: 5 });
  assert.deepEqual(axisCounts(sum()), { lag: 0, retention: 0, split: 0 });
});

test('the choice: the address, else the cause, else the worst, else the biggest', () => {
  const rows = [row('big', { bytes: 900 }), late('a', 'g1', 600), late('b', 'g2', 300)];
  assert.equal(choose(rows, sum(), { kind: 'topic', name: 'big' })!.name, 'big');
  assert.equal(choose(rows, sum(), { kind: 'topic', name: 'gone' })!.name, 'a');
  assert.equal(choose(rows, sum({ cause: { group: 'g2', topics: 3 } }), null)!.name, 'b');
  assert.equal(choose([...rows, row('off', { state: 'offline', offline: 1 })], sum(), null)!.name, 'off');
  assert.equal(choose([row('x'), rows[0]], sum(), null)!.name, 'big');
  assert.equal(choose([], sum(), null), undefined);
});

test('the advice', () => {
  const tell = (rows: TopicFact[], s = sum(), more: { stale?: number; past?: boolean } = {}) => advice({ rows, summary: s, chosen: choose(rows, s, null), past: false, words, ...more });
  assert.equal(tell([row('a')], sum(), { past: true }), null);
  assert.equal(tell([row('a')], sum(), { stale: 5 })!.health, true);
  assert.equal(tell([row('o', { state: 'offline', offline: 2 })])!.texte, 'advice.offline.other|2|o|3');
  assert.equal(tell([row('a')])!.texte, 'advice.nothing');
  assert.equal(tell([row('a')], sum({ states: { no_reader: 2 } }))!.texte, 'advice.noReader.other|2');
  assert.equal(tell([row('u', { state: 'under_replicated' })])!.topic, 'u');
  assert.equal(tell([late('a', 'g', 600)], sum({ late: 4, cause: { group: 'g', topics: 3 } }))!.texte, 'advice.cause.other|3|g|4');
  assert.equal(tell([{ ...late('a', 'g', 600), read: 4, erased: true }])!.texte, 'advice.reads|g|40 %|a advice.erased');
  assert.match(tell([{ ...late('a', 'g', 600), live_readers: 2, erased_in_ms: 3_600_000, at_risk: true }])!.texte, /^advice\.behind\|g\|10 min\|a advice\.erasedIn\|1 h/);
  assert.doesNotMatch(tell([{ ...late('a', 'g', 600), live_readers: 2, erased_in_ms: 3_600_000 }])!.texte, /erasedIn/);
  assert.equal(tell([row('q', { state: 'abandoned', reader: { group: 'g', lag: 1, stopped: true } })])!.texte, 'advice.abandoned|q');
});

test('the size says the families and the biggest topic, the unread figure names its topics', () => {
  const rows = [row('a.x', { family: 'a', bytes: 10 }), row('a.y', { family: 'a', bytes: 4096, state: 'no_reader' }), row('b', { state: 'no_reader' })];
  const items = head(sum({ states: { ok: 1, no_reader: 2 } }), rows).items;
  assert.equal(items.find((i) => i.id === 'size')!.bulle, 'top.families.other|2 top.biggest|a.y|4 Kio');
  assert.equal(items.find((i) => i.id === 'unread')!.bulle, 'a.y, b');
  const many = Array.from({ length: 8 }, (_, i) => row(`t${i}`, { state: 'no_reader' }));
  assert.equal(head(sum({ states: { no_reader: 8 } }), many).items.find((i) => i.id === 'unread')!.bulle, 't0, t1, t2, t3, t4 top.andMore.other|3');
});

test('no green with a topic not measured, and « nothing » only when no state asks', () => {
  const some = verdict(sum({ total: 60, states: { ok: 1, unmeasured: 59 } }));
  assert.deepEqual(some.slice(0, 2), ['mute', 'top.blind.other|59|60']);
  const s = sum({ total: 286, states: { ok: 0, late: 286 }, late: 286 });
  assert.equal(advice({ rows: [row('a')], summary: s, chosen: undefined, past: false, words })!.texte, 'advice.filtered.other|286');
});

test('a rate or a read with a topic missing is « at least »', () => {
  const items = head(sum({ rate_partial: true, read_partial: true }), [row('a')]).items;
  const value = (id: string) => items.find((i) => i.id === id)!.valeur;
  assert.match(value('produced'), /^atLeast/);
  assert.match(value('read'), /^atLeast/);
});

test('the entries of the catalogue without a topic are said of their cluster, today only', async () => {
  const { orphansSaid } = await import('../src/pages/topics/top.ts');
  const read = { cluster: 'a', n: 12 };
  assert.deepEqual([orphansSaid(read, 'a', undefined), orphansSaid(read, 'b', undefined), orphansSaid(read, 'a', 5)], [12, 0, 0]);
});

test('a page of another filter concludes nothing: the screen reads, or says the failure', async () => {
  const { cardSays } = await import('../src/pages/topics/top.ts');
  const says = (page: boolean, settled: boolean, rows: number, failed = false) => cardSays({ page, settled, rows, failed });
  assert.equal(says(true, false, 0), 'reading');
  assert.equal(says(true, false, 0, true), 'failed');
  assert.equal(says(false, false, 0), 'reading');
  assert.equal(says(false, false, 0, true), 'failed');
  assert.equal(says(true, false, 3), 'rows');
  assert.equal(says(true, true, 0), 'none');
});

test('a size with a replica not read is « ≥ », as the column is', () => {
  const value = (s: TopicsSummary) => head(s, [row('a')]).items.find((i) => i.id === 'size')!.valeur;
  assert.match(String(value(sum({ bytes_partial: true }))), /^≥ /);
  assert.doesNotMatch(String(value(sum())), /^≥/);
});
