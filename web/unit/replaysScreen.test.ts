// The address, the head and the rows of the Replays screen: `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ReplayItem, ReplayJob } from '../src/lib/api/actions.ts';
import type { Words } from '../src/pages/topics/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { readAddress, translate } = await import('../src/pages/replays/address.ts');
const { byHand, keptOf, level, share, stopOf, topline } = await import('../src/pages/replays/top.ts');
const { axis, isPast, ways } = await import('../src/pages/replays/past.ts');
const { bar, rows, thickness } = await import('../src/pages/replays/flow.ts');
const { aim, heldBy, maySend, ofCluster, offered, pastShut } = await import('../src/pages/replays/gestures.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.replace(/^rps\./, ''), ...Object.values(vars)].join('|').replace(/\s/g, ' ');
const words: Words = { t: said, tn: (key, n, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
const now = Date.UTC(2026, 0, 10, 12);
const job = (more: Partial<ReplayJob> = {}): ReplayJob => ({
  id: 1, cluster: 'c', actor: 'ana', source: 'a', target: 'b', spec: { keep_partitions: true }, state: 'running', created: now - 60_000, updated: now,
  partitions: 2, partitions_done: 0, messages: 100, bytes: 1000, done_messages: 40, done_bytes: 400, lost: 0, left_messages: 60, ...more,
});
const head = (j: ReplayJob | null, more: object = {}) => topline({ job: j, now, words, ...more });
const item = (j: ReplayJob, id: string) => head(j).items.find((i) => i.id === id);

test('the address: its axis, its filters, its old view', () => {
  const q = (s: string) => new URLSearchParams(s);
  assert.deepEqual(readAddress(q('')), { axis: 'now', view: 'draw', job: undefined, start: undefined, offset: 0, state: [], actor: [], target: [], source: [] });
  assert.deepEqual(readAddress(q('by=past&as=table&job=7&start=t&offset=50&state=done,paused&actor=ana&target=x')),
    { axis: 'past', view: 'table', job: 7, start: 't', offset: 50, state: ['done', 'paused'], actor: ['ana'], target: ['x'], source: [] });
  assert.equal(readAddress(q('job=abc')).job, undefined);
  assert.deepEqual(translate(q('as=advance')), { as: null });
  assert.equal(translate(q('as=table')), null);
});

test('the part done counts what is left, and is not whole before the end', () => {
  assert.equal(share(job({ done_messages: 80, messages: 100, left_messages: 0 })), 100);
  assert.equal(share(job({ done_messages: 999, messages: 1000, left_messages: 1 })), 99);
  assert.equal(share(job({ left_messages: undefined })), 40);
});

test('an active replay: what is left and its cap, as the validated screen', () => {
  const j = job();
  assert.deepEqual(head(j).items.map((i) => i.id), ['left', 'cap', 'partitions']);
  assert.equal(item(j, 'left')?.valeur, '60');
  assert.equal(head(j).verdict.nom, 'top.running|40');
  assert.match(head(job({ rate_now: 5, ends_at: now + 12_000 })).verdict.nom, /^top\.ends\|40\|/);
  assert.equal(item(job({ left_messages: 4_600_000 }), 'left')?.valeur, '4,6 M');
  assert.deepEqual(head(job({ state: 'done' })).items.map((i) => i.id), ['done', 'partitions', 'lost', 'cap']);
});

test('a paused replay: why, and no rate', () => {
  assert.deepEqual(stopOf({ state: 'paused', reason: 'error:a: b' }), { why: 'error', said: 'a: b' });
  assert.equal(stopOf({ state: 'running', reason: 'error:x' }), null);
  assert.equal(stopOf({ state: 'paused', reason: 'error:database or disk is full' })?.why, 'disk');
  const j = job({ state: 'paused', reason: 'limit:40', rate_now: 5 });
  assert.equal(head(j).verdict.nom, 'top.limit.other|40');
  assert.deepEqual(head(j).items.map((i) => i.id), ['left', 'partitions']);
  assert.match(head(job({ state: 'paused', reason: 'limit:5000520' })).verdict.nom, /^top\.limit\.other\|5 M$/);
  assert.equal(head(job({ state: 'paused', reason: 'error:no' })).verdict.niveau, 'bad');
});

test('no replay, a silent source, lost offsets', () => {
  assert.deepEqual(head(null).items, []);
  assert.equal(head(null).verdict.nom, 'top.none');
  assert.equal(head(job(), { stale: now }).verdict.nom, 'top.mute');
  assert.equal(item(job({ lost: 3 }), 'lost')?.niveau, 'bad');
});

const part = (partition: number, done: number, lost?: number): ReplayItem => ({ partition, from: 0, until: 10, next: done, messages: 10, bytes: 100, done_messages: done, done_bytes: 0, lost });

test('the rows: one by partition, three past 14', () => {
  const few = rows({ items: [part(0, 10), part(1, 4, 2), part(2, 0)] });
  assert.deepEqual(few.map((r) => [r.partition, r.state, r.lost]), [[0, 'done', 0], [1, 'now', 2], [2, 'wait', 0]]);
  assert.deepEqual(bar(few[1], few), { width: 1, lost: 2 / 12, done: 4 / 12 });
  const many = rows({ items: [part(0, 10), part(1, 4)], progress: { before: { partitions: 1, messages: 10, done: 10 }, current: { partitions: 1, messages: 10, done: 4 }, after: { partitions: 0, messages: 0, done: 0 } } });
  assert.deepEqual(many.map((r) => [r.kind, r.partition, r.lost]), [['before', undefined, undefined], ['current', 1, undefined]]);
  assert.equal(thickness(3, 100), 22);
  assert.equal(thickness(10, 36), 9);
});

const operator = { act: true, cancel: true };
const free = { ...operator, past: false, busy: false };
const drawn = { key: aim('a', 1), state: 'running' };

test('pause, resume and cancel are offered by the state, and the cancellation alone passes on a cluster closed to actions', () => {
  assert.deepEqual(offered('running', operator), ['pause', 'cancel']);
  assert.deepEqual(offered('paused', operator), ['resume', 'cancel']);
  assert.deepEqual(offered('done', operator), []);
  assert.deepEqual(offered('cancelled', operator), []);
  assert.deepEqual(offered('running', { act: false, cancel: true }), ['cancel']);
  assert.deepEqual(offered('running', { act: false, cancel: false }), []);
});

test('a past date shuts the gestures, on a cluster closed to actions too', () => {
  assert.equal(pastShut(1, 'past'), true);
  assert.equal(pastShut(1, 'readonly'), true);
  assert.equal(pastShut(undefined, 'readonly'), false);
  assert.equal(maySend('cancel', drawn.key, drawn, { ...free, past: true }), false);
  assert.equal(maySend('pause', drawn.key, drawn, { ...free, past: true }), false);
});

test('a command leaves only for the replay drawn, offered, with nothing on its way', () => {
  assert.equal(maySend('cancel', aim('a', 1), drawn, free), true);
  assert.equal(maySend('cancel', aim('a', 1), { key: aim('a', 2), state: 'running' }, free), false);
  assert.equal(maySend('cancel', aim('a', 1), { key: aim('b', 1), state: 'running' }, free), false);
  assert.equal(maySend('cancel', aim('a', 1), null, free), false);
  assert.equal(maySend('cancel', aim('a', 1), drawn, { ...free, busy: true }), false);
  assert.equal(maySend('resume', aim('a', 1), drawn, free), false);
});

test('one replay at a time: a running or a paused one holds the opening of another', () => {
  assert.equal(heldBy([{ state: 'done' }, { state: 'paused' }]), 'paused');
  assert.equal(heldBy([{ state: 'paused' }, { state: 'running' }]), 'running');
  assert.equal(heldBy([{ state: 'done' }, { state: 'cancelled' }]), null);
  const j = job({ partitions: 12, partitions_done: 8 });
  assert.equal(item(j, 'partitions')?.valeur, 'fig.of|8|12');
});

test('the past replays: a line by way, the most replayed first, each on its date', () => {
  const past = [job({ id: 1, source: 'x', done_messages: 5 }), job({ id: 2, messages: 500, done_messages: 7 }), job({ id: 3, messages: 900 }), job({ id: 4, target_cluster: 'o' })];
  const l = ways(past);
  assert.deepEqual(l.map((w) => w.jobs.map((j) => j.id)), [[3, 2], [1], [4]]);
  assert.equal(l[0].done, 47);
  assert.deepEqual(past.map(isPast), [false, false, false, false]);
  assert.equal(isPast({ state: 'cancelled' }), true);
  const day = 86_400_000;
  const a = axis(now - 9 * day, now, 0, 1000);
  assert.equal(a.x(now), 1000);
  assert.equal(a.x(now - 10 * day), 0);
  assert.deepEqual(a.ticks.map((t) => (now - t) / day), [1, 2, 3, 4, 5, 6, 7, 8, 9]);
});

test('a finished partition that lost offsets is finished, and the next one is the one read', () => {
  const l = rows({ items: [part(0, 10), part(1, 4)].map((i) => (i.partition === 0 ? { ...i, done_messages: 7, lost: 3 } : i)) });
  assert.deepEqual(l.map((r) => r.state), ['done', 'now']);
});

test('the replays of another cluster are not held', () => {
  const read = { cluster: 'a', jobs: [job()] };
  assert.equal(ofCluster(read, 'a'), read.jobs);
  assert.equal(ofCluster(read, 'b'), null);
  assert.equal(ofCluster(null, 'a'), null);
});

test('a pause is grey, amber with losses, and a past date is never green', () => {
  const of = (jobs: ReplayJob[], more: object = {}) => level({ jobs, stopped: undefined, mute: false, past: false, ...more });
  assert.equal(of([job({ state: 'done' })]), 'ok');
  assert.equal(of([job({ state: 'paused', reason: 'operator' })]), 'mute');
  assert.equal(head(job({ state: 'paused', reason: 'operator' })).verdict.niveau, 'mute');
  assert.equal(of([job({ state: 'paused', reason: 'operator', lost: 2 })]), 'warn');
  assert.equal(of([job({ state: 'paused', reason: 'limit:4' })], { stopped: 'limit' }), 'warn');
  assert.equal(of([job({ state: 'done' })], { past: true }), 'mute');
});

test('a replay started another day is not said « started at on … »', () => {
  const said = (ms: number) => head(job({ state: 'running', created: ms })).verdict.texte;
  assert.match(said(now - 3_600_000), /^top\.startedBy\|/);
  assert.match(said(now - 2 * 86_400_000), /^top\.startedOn\|/);
});

test('a replay paused by hand is waited for, one stopped by an error or its bound is said otherwise', () => {
  const hand = job({ state: 'paused', reason: 'operator' });
  assert.equal(byHand([job({ state: 'done' }), hand]), hand);
  assert.equal(byHand([job({ state: 'paused', reason: 'restart' })])?.state, 'paused');
  assert.equal(byHand([job({ state: 'paused', reason: 'error:x' }), job({ state: 'paused', reason: 'limit:4' }), job()]), undefined);
});

test('a pause longer than the retention of what is left: amber; a date not known is said, never taken for safe', () => {
  const paused = (more: Partial<ReplayJob> = {}) => job({ state: 'paused', reason: 'operator', ...more });
  assert.equal(keptOf(job({ kept_until: now - 1 }), now), null);
  assert.equal(keptOf(paused({ kept_until: now - 1 }), now), 'over');
  assert.equal(keptOf(paused({ kept_until: now + 1 }), now), 'held');
  assert.equal(keptOf(paused({ kept_until: -1 }), now), 'unlimited');
  assert.equal(keptOf(paused(), now), 'unknown');
  const late = head(paused({ kept_until: now - 1 })).verdict;
  assert.equal(late.niveau, 'warn');
  assert.match(late.texte!, /^top\.pausedOver\|/);
  assert.equal(level({ jobs: [paused()], stopped: 'paused', mute: false, past: false, over: true }), 'warn');
});

test('a replay ended with losses is never 100 %', async () => {
  const { share, topline } = await import('../src/pages/replays/top.ts');
  const job = { state: 'done', done_messages: 35_000, messages: 40_000, left_messages: 0, lost: 5_000, partitions: 1, partitions_done: 1, created: 0, updated: 0, actor: 'a', spec: {} };
  assert.equal(share(job as never), 87);
  const words = { t: (k: string) => k, tn: (k: string) => k } as never;
  const r = topline({ job: job as never, now: 1, words });
  assert.equal(r.verdict.nom, 'rps.top.doneLost');
  assert.doesNotMatch(r.items[0].valeur, /%/);
});
