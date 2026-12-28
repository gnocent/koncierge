// What the History tab of a topic may not claim: a partition without leader, a short history, a silent collection, an unread placement.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ChronicleItem } from '../src/lib/api/chronicle.ts';
import type { PartitionState, PartitionStates, TopicDetail } from '../src/lib/api/topics.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { pastFacts, reuses } = await import('../src/pages/topic/past/facts.ts');
const { topline } = await import('../src/pages/topic/past/top.ts');
const { advice } = await import('../src/pages/topic/past/advice.ts');
const { pastAt, leadersBand, nextPill } = await import('../src/pages/topic/past/frame.ts');
const { fr } = await import('../src/lib/i18n/topicPast.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const NOW = 2_000_000;
const FROM = NOW - 86_400;
const state = (s: number, leader: number, isr = [1], replicas = [1]): PartitionState => ({ from: s * 1000, leader, replicas, isr });
const topic = (leader = 1) => ({ summary: { name: 'orders', state: 'ok', readers: 1 }, partitions: [{ id: 0, leader, replicas: [1], isr: [1], last_write: (NOW - 5) * 1000 }] }) as unknown as TopicDetail;
const gap = (lo: number, hi: number, type = 'collection_gap'): ChronicleItem => ({ source: 'event', relation: 'gap', type, ts: hi * 1000, ts_lo: lo * 1000, object: { kind: 'cluster', name: '' } }) as ChronicleItem;

function read({ items = [] as ChronicleItem[], history = [] as PartitionStates[] | null, historyFrom = undefined as number | undefined, collection = undefined as { state: 'late'; last_seen: number } | undefined, leader = 1 } = {}) {
  return pastFacts({
    topic: topic(leader), flow: null, size: [], chronicle: { object: { kind: 'topic', name: 'orders' }, items, gestures: true, collection },
    history: history && { items: history, truncated: false }, from: FROM, to: NOW, historyFrom,
  });
}
const top = (facts: ReturnType<typeof read>, more = {}) => topline({ facts, words, ...more });

test('a leader lost with one replica is a leader gone, never « nothing happened »', () => {
  const f = read({ history: [{ partition: 0, states: [state(FROM - 50, 1), state(FROM + 3600, -1)] }], leader: -1 });
  const c = f.changes[0];
  assert.ok(c.kind === 'leaders' && c.moved.length === 1 && c.until === null && c.broker === 1);
  assert.equal(top(f, { offline: 1 }).verdict.niveau, 'bad');
  assert.equal(advice({ pick: { kind: 'partition', id: 0 }, facts: f, topic: topic(-1), words }), t('tpast.advice.offline'));
});

test('an absence that began before the period is open from its start', () => {
  const f = read({ history: [{ partition: 0, states: [state(FROM - 9000, -1)] }], leader: -1 });
  const c = f.changes[0];
  assert.ok(c?.kind === 'leaders' && c.at === FROM && c.since === FROM - 9000 && c.until === null);
  assert.equal(top(f, { offline: 1 }).verdict.niveau, 'bad');
});

test('a history shorter than the period: no green, no whole duration', () => {
  const f = read({ historyFrom: (NOW - 7200) * 1000 });
  const v = top(f).verdict;
  assert.equal(v.niveau, 'mute');
  assert.match(v.texte, /suivi depuis/);
  assert.equal(top(read({ historyFrom: (FROM - 10) * 1000 })).verdict.niveau, 'ok');
});

test('a collection that is late is an open hole: nothing current is claimed', () => {
  const f = read({ collection: { state: 'late', last_seen: (NOW - 3600) * 1000 } });
  assert.deepEqual(f.holes, [{ from: NOW - 3600, to: NOW, open: true }]);
  assert.equal(f.rate, null);
  assert.equal(f.stopped, null);
  assert.equal(top(f).verdict.niveau, 'warn');
});

test('a reading that failed says when the last one was', () => {
  const v = top(read(), { old: NOW - 600 }).verdict;
  assert.equal(v.niveau, 'warn');
  assert.match(v.nom, /^Lecture de/);
});

test('an unread placement is not « 0 »', () => {
  const f = read({ history: null });
  assert.equal(pastAt(f, NOW - 100).left, null);
  assert.equal(pastAt(f, NOW - 100).out, null);
  assert.equal(leadersBand(f, { x: (ms) => ms, a: 0, b: 1, y: 0, h: 100 }).kind, 'unread');
});

test('« back to its leader » only when it is', () => {
  const on = (now: number) => {
    const f = read({ history: [{ partition: 0, states: [state(FROM, 1, [1, 2], [1, 2]), state(FROM + 60, 2, [2], [1, 2]), state(FROM + 120, 2, [1, 2], [1, 2])] }] });
    return advice({ pick: { kind: 'partition', id: 0 }, facts: f, topic: topic(now), words });
  };
  assert.equal(on(2), t('tpast.advice.partition'));
  assert.equal(on(1), t('tpast.advice.partitionBack'));
});

test('holes that touch are one; a hole of Connect is not one of the topic', () => {
  const f = read({ items: [gap(FROM + 100, FROM + 130), gap(FROM + 130, FROM + 160), gap(FROM + 5000, FROM + 9000, 'connect.gap')] });
  assert.deepEqual(f.holes, [{ from: FROM + 100, to: FROM + 160 }]);
});

test('each click on a group of changes opens the next one', () => {
  assert.equal(nextPill(['a', 'b', 'c'], undefined), 'a');
  assert.equal(nextPill(['a', 'b', 'c'], 'a'), 'b');
  assert.equal(nextPill(['a', 'b', 'c'], 'c'), 'a');
  assert.equal(nextPill(['a'], 'a'), null);
});

test('a leader lost with another one is not a return: the two partitions are without their copy', () => {
  const f = read({ history: [{ partition: 0, states: [state(FROM - 50, 1, [1, 2], [1, 2]), state(FROM + 60, 1, [1], [1, 2]), state(FROM + 120, -1, [1], [1, 2])] }] });
  const c = f.changes[0];
  assert.ok(c.kind === 'leaders' && c.moved.length === 1 && c.moved[0].to === -1 && c.until === null);
});

test('an absence of leader ends as soon as one leads, and that one is named', () => {
  const f = read({ history: [{ partition: 0, states: [state(FROM - 50, 1, [1, 2], [1, 2]), state(FROM + 60, -1, [1, 2], [1, 2]), state(FROM + 90, 2, [1, 2], [1, 2])] }] });
  const c = f.changes[0];
  assert.ok(c.kind === 'leaders' && c.moved[0].from === 1 && c.moved[0].to === 2 && c.until === FROM + 90);
});

test('a value kept from an earlier reading is old, even when that reading was not whole', () => {
  const failed = { status: 'rejected' };
  const ok = { status: 'fulfilled' };
  assert.equal(reuses([failed, ok, ok, ok], [{ flow: true }, 0, null, null]), true);
  assert.equal(reuses([ok, ok, ok, failed], [{ flow: true }, 0, null, null]), false);
  assert.equal(reuses([ok, ok, ok, ok], [{}, 3, {}, {}]), false);
});
