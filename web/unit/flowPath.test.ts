import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import type { Flow, FlowBrokerLoad, FlowNode, FlowPath } from '../src/lib/api/flow.ts';
import { coloursOf, numbers, pathFrame, pathModel, TAG_H, type Box, type PathFrame } from '../src/pages/flow/path.ts';

const node = (id: string, kind: FlowNode['kind'], name: string, o: Partial<FlowNode> = {}): FlowNode => ({ id, kind, name, count: 1, rate: 10, pairs: 1, trouble: 0, readers: 1, ...o });
const load = (i: number, rack: string, o: Partial<FlowBrokerLoad> = {}): FlowBrokerLoad => ({ id: i, rack, rate: 30, read: 20, replication: 10, partitions: 4, replicas: 8, coordinates: 0, down: false, uneven: false, ...o });
const link = (source: string, target: string, kind: 'leader' | 'produced', rate: number) => ({ source, target, kind, rate, lag: 0, state: '' as const, pairs: 0, trouble: 0 });

/** Two topics, three brokers in two racks, a group of two consumers, a stopped group, and a topic nobody reads. */
function small(): Flow {
  const paths: FlowPath[] = [
    { topic: 't:a', place: 'r:x', member: 'm:g1/1', group: 'g:g1', rate: 6, lag: 0 },
    { topic: 't:a', place: 'r:y', member: 'm:g1/2', group: 'g:g1', rate: 4, lag: 5 },
    { topic: 't:b', place: 'r:y', member: 'm:g1/2', group: 'g:g1', rate: 5, lag: 0 },
  ];
  return {
    producers: [node('p:t:a', 'producers', 'a', { count: 3 }), node('p:t:b', 'producers', 'b', { count: 1, writers: { count: 1, items: [{ connect: 'c', name: 'src-b' }] } }), node('p:t:c', 'producers', 'c', { uncounted: true })],
    topics: [node('t:a', 'topic', 'a', { rate: 10 }), node('t:b', 'topic', 'b', { rate: 5 }), node('t:c', 'topic', 'c', { rate: 3, no_reader: 1, no_reader_rate: 3 })],
    brokers: [node('r:x', 'rack', 'x'), node('r:y', 'rack', 'y')],
    members: [node('m:g1/1', 'member', 'g1-1', { group: 'g1' }), node('m:g1/2', 'member', 'g1-2', { group: 'g1' })],
    groups: [node('g:g1', 'group', 'g1', { members: 2 }), node('g:old', 'group', 'old', { stopped: true, lag: 900, members: 0 })],
    links: [link('p:t:a', 't:a', 'produced', 10), link('p:t:b', 't:b', 'produced', 5), link('p:t:c', 't:c', 'produced', 3), link('t:a', 'r:x', 'leader', 6), link('t:a', 'r:y', 'leader', 4), link('t:b', 'r:y', 'leader', 5), link('t:c', 'r:x', 'leader', 3)],
    paths,
    broker_load: [load(1, 'x'), load(2, 'x'), load(3, 'y')],
  } as unknown as Flow;
}
const real = (): Flow => JSON.parse(readFileSync(new URL('./fixtures/flowPaths.json', import.meta.url), 'utf8')) as Flow;

const inside = (b: Box, w: number, h: number) => b.y >= 0 && b.y + b.h <= h + 0.01 && b.h > 0 && w > 0;
function boxes(f: PathFrame): Box[] {
  return [...f.topics, ...f.racks, ...f.brokers, ...f.groups, ...f.members.filter((m) => !m.folded), ...(f.lost ? [f.lost] : [])];
}
/** Boxes of one column do not touch (brokers sit inside their rack, folded consumers share their group's box). */
function apart(list: Box[]) {
  const s = [...list].sort((a, b) => a.y - b.y);
  for (let i = 1; i < s.length; i++) assert.ok(s[i].y >= s[i - 1].y + s[i - 1].h - 0.01, `${s[i - 1].id} touches ${s[i].id}`);
}
function checkFrame(f: PathFrame, w: number, h: number) {
  for (const b of boxes(f)) assert.ok(inside(b, w, h), `${b.id} out of the frame (${b.y}, ${b.h})`);
  apart(f.topics);
  apart(f.groups.map((g) => g as Box).concat(f.lost ? [f.lost] : []));
  apart(f.members.filter((m) => !m.folded));
  apart(f.whole ? f.brokers : f.racks);
  for (const r of f.ribbons) {
    assert.ok(r.a >= 0 && r.a + r.ah <= h + 0.01 && r.z >= 0 && r.z + r.zh <= h + 0.01, `${r.key} out of the frame`);
    assert.ok(Number.isFinite(r.a + r.z));
  }
}
const rate = (a: { rate: number }[]) => a.reduce((s, x) => s + x.rate, 0);
const near = (a: number, b: number) => assert.ok(Math.abs(a - b) < 1e-6 * Math.max(1, Math.abs(b)), `${a} vs ${b}`);

test('a short answer: ribbons add up to the rates of the boxes they leave and reach', () => {
  const m = pathModel(small());
  const f = pathFrame(m, 1131, 536);
  checkFrame(f, 1131, 536);
  for (const t of f.topics) near(rate(f.ribbons.filter((r) => r.stage === 'in' && r.from === t.id)), t.topic.written);
  for (const t of f.topics.filter((t) => !t.topic.unread)) near(rate(f.ribbons.filter((r) => r.stage === 'out' && r.topic === t.id)), t.topic.read);
  for (const g of f.groups) near(rate(f.ribbons.filter((r) => r.stage === 'out' && r.to === g.id)), g.group.read);
  near(rate(f.ribbons.filter((r) => r.stage === 'in')), 6 + 4 + 5 + 3);
  assert.equal(f.detail, false);
  assert.ok(f.ribbons.filter((r) => r.stage === 'in').every((r) => r.to.startsWith('r:')));
});

test('a topic nobody reads goes to the frame in dashes, at its own thickness; a stopped group stays at the bottom without consumers', () => {
  const f = pathFrame(pathModel(small()), 1131, 536);
  assert.equal(f.lost?.n, 1);
  near(f.lost!.rate, 3);
  const lost = f.ribbons.filter((r) => r.lost);
  assert.equal(lost.length, 1);
  assert.ok(lost[0].zh <= f.lost!.h);
  assert.equal(f.groups.at(-1)!.group.name, 'old');
  assert.equal(f.members.filter((m) => m.member.group === 'g:old').length, 0);
  assert.ok(f.groups.at(-1)!.y < f.lost!.y);
});

test('producers: counted, uncounted, and named when a connector writes', () => {
  const m = pathModel(small());
  const p = (id: string) => m.topics.find((t) => t.id === id)!.producers;
  assert.equal(p('t:a').count, 3);
  assert.equal(p('t:c').count, null);
  assert.deepEqual(p('t:b').writers, ['src-b']);
  assert.equal(pathFrame(m, 1131, 536).named, true);
});

test('chosen: what is out of the chain is shut out, what is on it is not', () => {
  const f = pathFrame(pathModel(small()), 1131, 536, { chosen: { kind: 'topic', name: 'b' } });
  assert.equal(f.topics.find((t) => t.id === 't:b')!.off, false);
  assert.equal(f.topics.find((t) => t.id === 't:a')!.off, true);
  assert.equal(f.groups.find((g) => g.id === 'g:g1')!.off, false);
  assert.equal(f.groups.find((g) => g.id === 'g:old')!.off, true);
  assert.ok(f.ribbons.filter((r) => r.topic === 't:b').every((r) => !r.off));
  assert.ok(f.ribbons.filter((r) => r.topic === 't:a').every((r) => r.off));
  assert.equal(f.front, null);
});

test('fine: the exact ribbons of the chain, at brokers and consumers', () => {
  const fine = small();
  fine.paths = fine.paths!.filter((p) => p.topic === 't:b').map((p) => ({ ...p, place: 'b:3' }));
  const f = pathFrame(pathModel(small()), 1131, 536, { zoomed: true, chosen: { kind: 'topic', name: 'b' }, fine });
  assert.ok(f.front && f.front.length > 0);
  near(rate(f.front!.filter((r) => r.stage === 'out')), 5);
  assert.ok(f.front!.filter((r) => r.stage === 'out').every((r) => r.from === 'b:3' && r.to === 'm:g1/2'));
});

test('real answer of the demo: sums, frame at 1131 x 536 and 1000 x 500, no two boxes touching', () => {
  const m = pathModel(real());
  assert.ok(m.topics.length >= 10 && m.groups.length >= 10);
  for (const [w, h] of [
    [1131, 536],
    [1000, 500],
  ]) {
    const f = pathFrame(m, w, h);
    checkFrame(f, w, h);
    for (const t of f.topics) near(rate(f.ribbons.filter((r) => r.stage === 'in' && r.from === t.id)), t.topic.written);
    for (const g of f.groups) near(rate(f.ribbons.filter((r) => r.stage === 'out' && r.to === g.id)), g.group.read);
    assert.ok(f.k > 0);
    const big = Math.max(...f.topics.map((t) => t.topic.written));
    assert.ok(f.k * big >= 120 - 1e-6 || f.k * big > 60, 'the busiest topic is drawn large');
    const z = pathFrame(m, w, h, { zoomed: true });
    checkFrame(z, w, h);
  }
});

test('more than twelve consumers: one block and their number', () => {
  const d = small();
  const many = [...Array(15).keys()].map((i) => node(`m:g1/${i + 10}`, 'member', `c${i}`, { group: 'g1' }));
  d.members = many;
  d.groups![0].members = 15;
  d.paths = many.map((m, i) => ({ topic: 't:a', place: 'r:x', member: m.id, group: 'g:g1', rate: 1 + i / 10, lag: 0 }));
  const f = pathFrame(pathModel(d), 1131, 536, { zoomed: true });
  checkFrame(f, 1131, 536);
  const g = f.groups.find((g) => g.id === 'g:g1')!;
  assert.equal(g.folded, true);
  assert.equal(g.group.memberCount, 15);
  assert.ok(f.members.every((m) => m.folded));
  near(rate(f.ribbons.filter((r) => r.stage === 'out' && r.to === 'g:g1')), d.paths.reduce((s, p) => s + p.rate, 0));
});

test('92 brokers: racks stand whole, every box in the frame', () => {
  const d = small();
  d.broker_load = [...Array(92).keys()].map((i) => load(i + 1, ['x', 'y'][i % 2]));
  const f = pathFrame(pathModel(d), 1131, 536, { zoomed: true });
  assert.equal(f.whole, true);
  assert.equal(f.detail, false);
  assert.equal(f.brokers.length, 2);
  checkFrame(f, 1131, 536);
});

test('a single broker, no topic, no reader, a muted cluster: nothing breaks', () => {
  const one = small();
  one.broker_load = [load(1, 'x')];
  checkFrame(pathFrame(pathModel(one), 1131, 536), 1131, 536);
  const empty = { producers: [], topics: [], brokers: [], members: [], groups: [], links: [], paths: [], broker_load: [] } as unknown as Flow;
  const f = pathFrame(pathModel(empty), 1131, 536);
  assert.equal(f.ribbons.length + f.topics.length + f.groups.length, 0);
  const noRead = small();
  noRead.paths = [];
  noRead.members = [];
  for (const n of noRead.topics!) Object.assign(n, { no_reader: 1, no_reader_rate: n.rate });
  const g = pathFrame(pathModel(noRead), 1131, 536);
  checkFrame(g, 1131, 536);
  assert.equal(g.lost?.n, 3);
  const mute = pathModel({ ...small(), links: [], paths: [], broker_load: undefined } as unknown as Flow);
  checkFrame(pathFrame(mute, 800, 500), 1000, 500);
});

/** A drawing by families (a topic is folded in `f:F`, a consumer group in `gf:G`) and the answer of one chain, which names topics and consumer groups alone. */
function byFamily(): { whole: Flow; fine: Flow } {
  const whole = {
    producers: [], brokers: [node('r:x', 'rack', 'x')], members: [], links: [link('f:F', 'r:x', 'leader', 8)], broker_load: [load(1, 'x')],
    topics: [node('f:F', 'family', 'F', { rate: 8, count: 3 }), node('others:topics', 'others', 'rest', { rate: 1, count: 20 })],
    groups: [node('gf:G', 'group_family', 'G', { members: 2 }), node('others:groups', 'others', 'rest', { count: 9 })],
    paths: [{ topic: 'f:F', place: 'r:x', group: 'gf:G', rate: 8, lag: 0 }],
  } as unknown as Flow;
  const fine = {
    producers: [], brokers: [node('r:x', 'rack', 'x')], members: [], broker_load: [load(1, 'x')],
    links: [link('t:one', 'r:x', 'leader', 5), link('t:two', 'r:x', 'leader', 3)],
    topics: [node('t:one', 'topic', 'one', { family: 'F' }), node('t:two', 'topic', 'two')],
    groups: [node('g:a', 'group', 'a', { family: 'G' }), node('g:b', 'group', 'b')],
    paths: [{ topic: 't:one', place: 'r:x', group: 'g:a', rate: 5, lag: 0 }, { topic: 't:two', place: 'r:x', group: 'g:b', rate: 3, lag: 0 }],
  } as unknown as Flow;
  return { whole, fine };
}

test('the exact answer is drawn into the nodes of the drawing: the same, else its family, else the rest', () => {
  const { whole, fine } = byFamily();
  const f = pathFrame(pathModel(whole), 1131, 536, { chosen: { kind: 'family', name: 'F' }, fine });
  const out = f.front!.filter((r) => r.stage === 'out');
  assert.deepEqual(out.map((r) => r.to).sort(), ['gf:G', 'others:groups']);
  assert.deepEqual(f.front!.filter((r) => r.stage === 'in').map((r) => r.from).sort(), ['f:F', 'others:topics']);
  near(rate(f.front!.filter((r) => r.stage === 'in')), 8);
});

test('a group without state is not measured, never up to date', () => {
  const { whole } = byFamily();
  assert.equal(pathModel(whole).groups[0].state, 'unknown');
});

test('a family read in part sends the share of its topics without a reader to the frame, counted in topics', () => {
  const { whole } = byFamily();
  Object.assign(whole.topics![0], { no_reader: 2, no_reader_rate: 2 });
  const m = pathModel(whole);
  assert.equal(m.topics[0].unread, false);
  const f = pathFrame(m, 1131, 536);
  assert.equal(f.lost?.n, 2);
  near(f.lost!.rate, 2);
  near(rate(f.ribbons.filter((r) => r.lost)), 2);
});

test('a family alone has one node of producers, shared by its topics', () => {
  const { whole } = byFamily();
  whole.topics = [node('t:a', 'topic', 'a'), node('t:b', 'topic', 'b')];
  whole.scope = [node('f:F', 'family', 'F', { count: 2 })];
  whole.producers = [node('p:f:F', 'producers', 'F', { count: 5 })];
  // As the server sends them: one link, from the producers to the node of the family, not one a topic.
  whole.links = [link('p:f:F', 'f:F', 'produced', 8)];
  const m = pathModel(whole);
  assert.deepEqual(m.topics.map((q) => q.producers.shared), ['p:f:F', 'p:f:F']);
  assert.deepEqual(m.topics.map((q) => q.producers.count), [5, 5]);
});

test('when the tightest packing does not fit, the drawing grows', () => {
  const s = small();
  s.topics = Array.from({ length: 30 }, (_, i) => node(`t:${i}`, 'topic', `t${i}`, { rate: 5 }));
  s.links = s.topics.map((n) => link(n.id, 'r:x', 'leader', 5));
  s.paths = [];
  const f = pathFrame(pathModel(s), 1131, 480);
  assert.ok(f.h > 480, `${f.h}`);
  checkFrame(f, 1131, f.h);
});

test('a node of the second reading that folds the topics of one family goes to that family first, then to the node others of the drawing', () => {
  const one = { topics: [node('others:topics', 'others', 'rest', { family: 'F', count: 2 })], groups: [node('others:groups', 'others', 'rest', { family: 'G', count: 2 })], paths: [{ topic: 'others:topics', place: 'r:x', group: 'others:groups', rate: 2, lag: 0 }], producers: [], members: [], links: [], broker_load: [load(1, 'x')] } as unknown as Flow;
  const into = { topics: new Set(['f:F', 'others:topics']), groups: new Set(['gf:G', 'others:groups']), otherTopics: 'others:topics', otherGroups: 'others:groups' };
  const m = pathModel(one, undefined, into);
  assert.deepEqual(m.chains.map((c) => [c.t, c.g]), [['f:F', 'gf:G']]);
  one.topics![0].family = undefined;
  one.groups![0].family = undefined;
  assert.deepEqual(pathModel(one, undefined, into).chains.map((c) => [c.t, c.g]), [['others:topics', 'others:groups']]);
});

test('the share nobody reads is that of the whole rate of the node, whatever brokers are asked', () => {
  const { whole } = byFamily();
  Object.assign(whole.topics![0], { no_reader: 1, no_reader_rate: 2, rate: 8 });
  whole.links = [link('f:F', 'r:x', 'leader', 4)];
  const m = pathModel(whole);
  near(m.topics[0].lostShare, 0.25);
  near(pathFrame(m, 1131, 536).lost!.rate, 1);
});

test('a consumer of a consumer group that is not measured is not up to date', () => {
  const s = small();
  assert.equal(pathModel(s).members.get('m:g1/1')!.state, 'unknown');
  s.groups![0].state = 'ok';
  assert.equal(pathModel(s).members.get('m:g1/1')!.state, 'ok');
  s.members![0].state = 'bad';
  assert.equal(pathModel(s).members.get('m:g1/1')!.state, 'bad');
});

test('the unread of a consumer group is the sum of its chains once it has some, not its own total', () => {
  const s = small();
  s.groups![0].lag = 1000;
  assert.equal(pathModel(s).groups[0].lag, 5);
  // Without a chain, the total of the node stays.
  assert.equal(pathModel(s).groups[1].lag, 900);
});

test('a stopped family of consumer groups is stopped, with no consumer block', () => {
  const s = small();
  Object.assign(s.groups![1], { kind: 'group_family', stopped: true, members: 0 });
  const g = pathModel(s).groups[1];
  assert.equal(g.stopped, true);
  assert.equal(pathFrame(pathModel(s), 1131, 536).groups.find((b) => b.id === g.id)!.folded, false);
});

test('from one reading to the next a topic keeps its colour, whatever its rank becomes', () => {
  const first = coloursOf(small());
  const next = small();
  for (const l of next.links ?? []) if (l.kind === 'leader') l.rate = l.source === 't:c' ? 90 : 1;
  assert.notDeepEqual([...coloursOf(next)], [...first]);
  const kept = coloursOf(next, first);
  for (const [id, colour] of first) assert.equal(kept.get(id), colour, id);
});

test('a consumer group is as late as the latest of its topics, a family tells the share of its own', () => {
  const some = { pairs: 2000, trouble: 286, bad: 286, state: 'warn' as const, delay: 8160 };
  const flow = small();
  flow.groups = [node('g:g1', 'group', 'g1', { members: 2, ...some }), node('gf:old', 'group_family', 'old', some), node('g:few', 'group', 'few', { pairs: 2000, trouble: 3, state: 'ok', delay: 90 })];
  flow.members = [node('m:g1/1', 'member', 'g1-1', { group: 'g1', state: 'ok' }), node('m:g1/2', 'member', 'g1-2', { group: 'g1', pairs: 40, trouble: 5, bad: 5, state: 'warn' })];
  const m = pathModel(flow);
  assert.deepEqual(m.groups.map((g) => [g.name, g.state]), [['g1', 'bad'], ['old', 'warn'], ['few', 'warn']]);
  assert.deepEqual([...m.members.values()].map((p) => [p.name, p.state]), [['g1-1', 'ok'], ['g1-2', 'bad']]);
});

/** The small answer at brokers, its partitions numbered. */
function numbered(parts: number[][] = [[0, 2], [1], [0, 2], [1], [5]]): Flow {
  const f = small();
  const at = (l: { source: string; target: string }) => l.source.startsWith('t:') && l.target.startsWith('r:');
  f.links = f.links.filter((l) => !at(l)).concat([
    { ...link('t:a', 'b:1', 'leader', 6), partitions: parts[0] },
    { ...link('t:a', 'b:3', 'leader', 4), partitions: parts[1] },
    { ...link('t:b', 'b:3', 'leader', 5), partitions: parts[4] },
  ]);
  f.paths = [
    { topic: 't:a', place: 'b:1', member: 'm:g1/1', group: 'g:g1', rate: 6, lag: 0, partitions: parts[2] },
    { topic: 't:a', place: 'b:3', member: 'm:g1/2', group: 'g:g1', rate: 4, lag: 5, partitions: parts[3] },
    { topic: 't:b', place: 'b:3', member: 'm:g1/2', group: 'g:g1', rate: 5, lag: 0, partitions: parts[4] },
  ];
  return f;
}

test('the numbers of the partitions: once each, in order', () => {
  assert.equal(numbers([14, 3, 3, 21]), '3 14 21');
  assert.equal(numbers([]), '');
});

test('alone, a topic or a consumer group has its partitions written before the brokers and the consumers, a label a topic', () => {
  const f = pathFrame(pathModel(numbered()), 1131, 536, { zoomed: true });
  assert.deepEqual(f.tags.map((g) => [g.key, g.said]), [
    ['in|b:1|t:a', '0 2'], ['in|b:3|t:b', '5'], ['in|b:3|t:a', '1'],
    ['out|m:g1/1|t:a', '0 2'], ['out|m:g1/2|t:b', '5'], ['out|m:g1/2|t:a', '1'],
  ]);
  const colours = new Map(f.topics.map((b) => [b.id, b.topic.color]));
  for (const g of f.tags) {
    const [stage, id, topic] = g.key.split('|');
    const box = [...f.brokers, ...f.members].find((b) => b.id === id)!;
    assert.equal(g.color, colours.get(topic));
    assert.ok(g.y >= box.y - 2 && g.y + TAG_H <= box.y + box.h + 2, `${g.key} out of its box`);
    assert.ok(stage === 'in' ? g.x > f.x.t1 && g.x + g.w < f.x.b0 : g.x > f.x.b1 && g.x + g.w < f.x.m0, `${g.key} out of the ribbons`);
  }
  // Two labels before one box do not touch.
  const [b, a] = f.tags.filter((g) => g.key.startsWith('in|b:3'));
  assert.ok(a.x + a.w <= b.x);
});

test('two topics of one consumer: their numbers one under the other when they do not hold side by side', () => {
  const f = pathFrame(pathModel(numbered([[0, 2], [1], [0, 2], [10, 11, 12, 13], [20, 21, 22, 23]])), 1131, 536, { zoomed: true });
  const [a, b] = f.tags.filter((g) => g.key.startsWith('out|m:g1/2'));
  assert.deepEqual([a.said, b.said], ['10 11 12 13', '20 21 22 23']);
  assert.equal(a.x + a.w, b.x + b.w);
  assert.ok(a.y + TAG_H <= b.y);
});

test('too many numbers for the room: the first ones, then how many more, all of them kept for the bubble', () => {
  const many = Array.from({ length: 30 }, (_, i) => i + 100);
  const f = pathFrame(pathModel(numbered([many, [1], [0, 2], [1], [5]])), 1131, 536, { zoomed: true });
  const g = f.tags.find((x) => x.key === 'in|b:1|t:a')!;
  assert.match(g.said, /^100( \d+)* \+\d+$/);
  assert.equal(g.said.split(' ').length - 1 + Number(g.said.split('+')[1]), 30);
  assert.deepEqual(g.parts, many);
  assert.ok(g.x > f.x.t1);
  // The other boxes keep theirs whole.
  assert.equal(f.tags.find((x) => x.key === 'in|b:3|t:b')!.said, '5');
});

test('a stopped consumer group, which has no consumer to number, leaves the numbers of the others', () => {
  const f = numbered();
  f.groups!.push(node('g:off', 'group', 'off', { stopped: true, members: 0 }));
  f.paths!.push({ topic: 't:a', place: 'b:1', group: 'g:off', rate: 3, lag: 9, partitions: [0, 2] });
  const keys = pathFrame(pathModel(f), 1131, 536, { zoomed: true }).tags.map((g) => g.key);
  assert.deepEqual(keys.filter((k) => k.startsWith('out|')), ['out|m:g1/1|t:a', 'out|m:g1/2|t:b', 'out|m:g1/2|t:a']);
});

test('the whole cluster names no partition', () => {
  assert.deepEqual(pathFrame(pathModel(numbered()), 1131, 536).tags, []);
});

test('gathered in a family, partitions of several topics are not numbered', () => {
  const into = { topics: new Set(['f:x']), groups: new Set(['g:g1']) };
  const f = numbered();
  for (const n of f.topics!) n.family = 'x';
  const m = pathModel(f, undefined, into);
  assert.ok(m.chains.length && m.chains.every((c) => !c.parts.length) && m.writes.every((w) => !w.parts.length));
});
