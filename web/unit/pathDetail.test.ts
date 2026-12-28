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
const { pathRows, absentOnPath } = await import('../src/pages/flow/pathDetail.ts');

const words = {
  t: (k: string, v: Record<string, string | number> = {}) => `${k}${Object.keys(v).length ? JSON.stringify(v) : ''}`,
  tn: (k: string, n: number) => `${k}#${n}`,
} as never;
const node = (n: Partial<FlowNode>) => ({ count: 1, rate: 0, pairs: 0, trouble: 0, readers: 0, ...n }) as FlowNode;
const flow = (f: Partial<Flow>) => ({ topics: [], producers: [], brokers: [], groups: [], members: [], links: [], paths: [], topics_total: 0, groups_total: 0, ...f }) as unknown as Flow;
const rows = (f: Flow) => Object.fromEntries(pathRows(f, false, words).map((r) => [r.label, r.value]));
/** What is written in a topic through a place, and one chain of what is read, as the server gives them with `paths`. */
const written = (topic: string, place: string, rate: number) => ({ kind: 'leader', source: topic, target: place, rate }) as never;
const read = (topic: string, place: string, group: string, rate: number, member?: string) => ({ topic, place, group, rate, lag: 0, ...(member ? { member } : {}) }) as never;
const load = (id: number, rack: string) => ({ id, rack, rate: 0, read: 0 }) as never;
const topicA = node({ id: 't:a', kind: 'topic', name: 'a' });

test('a topic: written by its producers, read by its consumer groups, the worst delay first and six at most', () => {
  const groups = Array.from({ length: 8 }, (_, i) => node({ id: `g:g${i}`, kind: 'group', name: `g${i}`, delay: i * 60, state: i ? 'bad' : 'ok' }));
  const f = flow({
    topics: [topicA],
    topics_total: 1,
    producers: [node({ id: 'p:t:a', kind: 'producers', name: 'a', count: 3 }), node({ id: 'p:t:b', kind: 'producers', name: 'b', count: 2 })],
    producers_total: 4,
    brokers: [node({ id: 'r:x', kind: 'rack', name: 'x', count: 3 }), node({ id: 'r:y', kind: 'rack', name: 'y', count: 2 })],
    links: [written('t:a', 'r:x', 30), written('t:a', 'r:y', 25)],
    paths: groups.map((g) => read('t:a', 'r:x', g.id, 10)),
    groups,
    groups_total: 8,
  });
  const r = pathRows(f, false, words);
  const by = Object.fromEntries(r.map((x) => [x.label, x.value]));
  assert.equal(by['flowp.path.written'], 'flowp.top.rate{"v":"55"}');
  assert.equal(by['flowp.path.lb.producers'], 'flowp.path.producers#4');
  assert.equal(by['flowp.path.lb.topics'], 'flowp.path.topics#1');
  assert.equal(by['flowp.path.lb.brokers'], 'flowp.path.brokers#5, flowp.path.racks#2');
  assert.equal(by['flowp.path.read'], 'flowp.top.rate{"v":"80"}');
  const lines = r.filter((x) => /^g\d/.test(x.label));
  assert.equal(lines.length, 6);
  assert.equal(lines[0].label, 'g7');
  assert.equal(r.at(-1)!.value, 'flowp.path.more#2');
  // Nothing chosen: the consumer group that keeps up is not listed, nor counted among the others.
  const all = pathRows(f, false, words, true);
  assert.equal(all.some((x) => x.label === 'g0'), false);
  assert.equal(all.at(-1)!.value, 'flowp.path.more#1');
});

test('through one broker: only what the chain goes through is counted, and no producer line when none was counted', () => {
  const by = rows(flow({ topics: [topicA], topics_total: 1, producers: [node({ id: 'p:t:a', kind: 'producers', name: 'a', uncounted: true })], broker_load: [load(3, 'x'), load(4, 'x')], links: [written('t:a', 'b:3', 3)], groups: [node({ id: 'g:g', kind: 'group', name: 'g', state: 'ok' })], paths: [read('t:a', 'b:3', 'g:g', 3)], groups_total: 1 }));
  assert.equal('flowp.path.lb.producers' in by, false);
  assert.equal(by['flowp.path.lb.brokers'], 'flowp.path.brokers#1');
  assert.equal(by.g, 'flowp.path.upToDate');
});

test('consumers: their machines are counted, a single source connector is named', () => {
  const by = rows(
    flow({
      topics: [topicA],
      topics_total: 1,
      producers: [node({ id: 'p:t:a', kind: 'producers', name: 'a', count: 1, writers: { count: 1, items: [{ connect: 'main', name: 'jdbc-src' }] } })],
      groups: [node({ id: 'g:g', kind: 'group', name: 'g' })],
      members: [node({ id: 'm:g/c1', kind: 'member', name: 'c1', host: 'h1', group: 'g' }), node({ id: 'm:g/c2', kind: 'member', name: 'c2', host: 'h1', group: 'g' }), node({ id: 'm:g/idle', kind: 'member', name: 'idle', host: 'h2', group: 'g' })],
      links: [written('t:a', 'r:x', 3)],
      paths: [read('t:a', 'r:x', 'g:g', 2, 'm:g/c1'), read('t:a', 'r:x', 'g:g', 1, 'm:g/c2')],
    }),
  );
  assert.equal(by['flowp.path.lb.producers'], 'flowp.path.connector{"name":"jdbc-src"}');
  assert.equal(by['flowp.path.lb.consumers'], 'flowp.path.consumers#2, flowp.path.machines#1');
});

test('a topic nobody reads: said so, no consumer line and no group', () => {
  const r = pathRows(flow({ topics: [topicA], topics_total: 1, links: [written('t:a', 'r:x', 3)], brokers: [node({ id: 'r:x', kind: 'rack', name: 'x', count: 1 })] }), false, words);
  assert.deepEqual(r.map((x) => x.label), ['flowp.path.written', 'flowp.path.lb.topics', 'flowp.path.lb.brokers', 'flowp.path.read']);
  assert.equal(r[3].value, 'flowp.path.byNobody');
});

test('a rate not measured whole is a floor', () => {
  const by = rows(flow({ topics: [node({ id: 't:a', kind: 'topic', name: 'a', rate_partial: true })], topics_total: 1, links: [written('t:a', 'r:x', 3)] }));
  assert.equal(by['flowp.path.written'], '≥ flowp.top.rate{"v":"3"}');
});

test('a stopped consumer group is said stopped, first, in red; a silent collection says no figure', () => {
  const f = flow({ groups: [node({ id: 'g:a', kind: 'group', name: 'a', delay: 900, state: 'warn' }), node({ id: 'g:b', kind: 'group', name: 'b', stopped: true })], groups_total: 2 });
  const r = pathRows(f, false, words).filter((x) => x.label === 'a' || x.label === 'b');
  assert.deepEqual(r.map((x) => [x.label, x.value, x.tone]), [['b', 'flowp.path.stopped', 'bad'], ['a', r[1].value, 'warn']]);
  assert.match(String(r[1].value), /15/);
  assert.equal(pathRows(f, true, words).find((x) => x.label === 'b')!.value, '–');
});

test('an object put away in its family is not gone: what is drawn is there, else the second reading decides once it has come', () => {
  const shown = flow({ topics: [node({ id: 'f:F', kind: 'family', name: 'F' })], groups: [node({ id: 'gf:G', kind: 'group_family', name: 'G' })] });
  const topic = { kind: 'topic', name: 't' } as const;
  const none = flow({});
  const some = flow({ topics: [node({ id: 't:t', kind: 'topic', name: 't' })] });
  assert.equal(absentOnPath(shown, null, { kind: 'family', name: 'F' }, true), false);
  assert.equal(absentOnPath(shown, null, topic, true), false);
  assert.equal(absentOnPath(shown, some, topic, true), false);
  assert.equal(absentOnPath(shown, none, topic, true), true);
  assert.equal(absentOnPath(shown, null, topic, false), true);
  assert.equal(absentOnPath(shown, null, { kind: 'group', name: 'g' }, true), false);
  assert.equal(absentOnPath(shown, none, { kind: 'group', name: 'g' }, true), true);
});

test('a consumer too many to be named is lit by the block of its consumer group', () => {
  const shown = flow({ groups: [node({ id: 'g:g', kind: 'group', name: 'g', members: 500 })], members: [] });
  assert.equal(absentOnPath(shown, null, { kind: 'member', name: 'g/c-1' }, false), false);
  assert.equal(absentOnPath(shown, null, { kind: 'member', name: 'h/c-1' }, false), true);
  const named = flow({ groups: [node({ id: 'g:g', kind: 'group', name: 'g' })], members: [node({ id: 'm:g/c-1', kind: 'member', name: 'c-1', count: 1 })] });
  assert.equal(absentOnPath(named, null, { kind: 'member', name: 'g/c-2' }, false), true);
  assert.equal(absentOnPath(named, null, { kind: 'member', name: 'g/c-1' }, false), false);
});

test('what is read counts the measured chains, at least as soon as one is estimated, an estimate when all are', () => {
  const g = (id: string) => node({ id: `g:${id}`, kind: 'group', name: id, state: 'ok' });
  const base = { topics: [topicA], topics_total: 1, broker_load: [load(1, 'x')], links: [written('t:a', 'b:1', 5)], groups: [g('m'), g('s')], groups_total: 2 };
  const share = { ...read('t:a', 'b:1', 'g:s', 10), approx: true };
  const mixed = rows(flow({ ...base, paths: [read('t:a', 'b:1', 'g:m', 1000), share] }))['flowp.path.read'];
  assert.ok(mixed.startsWith('≥'), mixed);
  assert.ok(!/1.?010/.test(mixed), mixed);
  assert.notEqual(mixed, rows(flow({ ...base, paths: [read('t:a', 'b:1', 'g:m', 1000)] }))['flowp.path.read']);
  const only = rows(flow({ ...base, paths: [share] }))['flowp.path.read'];
  assert.ok(only.startsWith('≈'), only);
});

test('the bubble of a rate says its bytes: a floor with a floor of messages, an estimate for a share group', () => {
  const chain = (group: string, rate: number, o: object = {}) => ({ topic: 't:a', place: 'r:x', group, rate, lag: 0, ...o }) as never;
  const of = (o: Partial<Flow>) =>
    Object.fromEntries(pathRows(flow({ topics: [topicA], topics_total: 1, links: [{ kind: 'leader', source: 't:a', target: 'r:x', rate: 30, bytes_rate: 3000 } as never], ...o }), false, words).map((r) => [r.label, r.title]));
  const measured = node({ id: 'g:g', kind: 'group', name: 'g', rate: 30 }), unmeasured = node({ id: 'g:h', kind: 'group', name: 'h', rate_partial: true } as never);
  const both = { groups: [measured], paths: [chain('g:g', 30, { bytes_rate: 3000 })] };
  assert.match(of(both)['flowp.path.written']!, /"30"}, ≈/);
  assert.match(of(both)['flowp.path.read']!, /^flowp.*, ≈/);
  // Another consumer group, not measured yet: what is read is a floor, in messages and in bytes.
  assert.match(of({ groups: [measured, unmeasured], paths: [chain('g:g', 30, { bytes_rate: 3000 }), chain('g:h', 0)] })['flowp.path.read']!, /^≥.*, ≥/);
  // A topic not measured yet: the same of what is written.
  assert.match(of({ ...both, topics: [topicA, node({ id: 't:b', kind: 'topic', name: 'b', rate_partial: true } as never)] })['flowp.path.written']!, /^≥.*, ≥/);
  // A share group has no commit: what it reads is estimated, and whole.
  assert.match(of({ groups: [node({ id: 'g:s', kind: 'group', name: 's', share: true, rate_partial: true } as never)], paths: [chain('g:s', 30, { bytes_rate: 3000, approx: true })] })['flowp.path.read']!, /^≈.*, ≈/);
});
