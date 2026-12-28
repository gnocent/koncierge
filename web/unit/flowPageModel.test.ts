import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Flow, FlowLink, FlowNode } from '../src/lib/api/flow.ts';
import { flowLines, groupPaint, idOf, REST_GROUPS, REST_TOPICS, UNREAD_TOPICS } from '../src/pages/flow/model.ts';

const node = (kind: FlowNode['kind'], id: string, more: Partial<FlowNode> = {}) => ({ id, kind, name: id.slice(id.indexOf(':') + 1), count: 1, rate: 1, pairs: 1, trouble: 0, readers: 1, ...more }) as FlowNode;
const topic = (n: string, more: Partial<FlowNode> = {}) => node('topic', `t:${n}`, more);
const group = (n: string, more: Partial<FlowNode> = {}) => node('group', `g:${n}`, { state: 'ok', ...more });
const read = (source: string, target: string, more: Partial<FlowLink> = {}) => ({ source, target, kind: 'read', rate: 1, lag: 0, state: 'ok', pairs: 1, trouble: 0, ...more }) as FlowLink;
const flow = (more: Partial<Flow>) => ({ level: 'topics', producers: [], scope: null, topics: [], groups: [], links: [], ...more }) as unknown as Flow;
const room = { topics: 12, groups: 12 };

test('consumer groups: to treat, then to watch, stopped and healthy; the rest is one line that says who is late', () => {
  const groups = [group('ok', { rate: 9 }), group('warn', { state: 'warn', trouble: 1 }), group('stopped', { state: undefined, stopped: true }), group('bad', { state: 'bad', trouble: 2, pairs: 3, bad: 1 }), group('late2', { state: 'warn', trouble: 1 })];
  const all = flowLines(flow({ groups }), null, room);
  assert.deepEqual(all.groups.map((g) => g.name), ['bad', 'late2', 'warn', 'stopped', 'ok']);
  assert.deepEqual(all.groups.map((g) => g.tone), ['bad', 'warn', 'warn', 'stopped', 'ok']);
  const few = flowLines(flow({ groups }), null, { topics: 12, groups: 3 });
  assert.deepEqual(few.groups.map((g) => g.id), ['g:bad', 'g:late2', REST_GROUPS]);
  const rest = few.groups[2];
  assert.deepEqual([rest.count, rest.lateGroups, rest.stoppedGroups, rest.tone, rest.rate], [3, 1, 1, 'warn', 11]);
});

test('healthy consumer groups go by their rate, as the topics do, whatever the seconds they are behind; the late ones by their age', () => {
  const s = (age: number) => ({ behind: { lo: age * 1000, age: age * 1000 } }) as Partial<FlowNode>;
  const groups = [group('thin', { rate: 9, ...s(3) }), group('thick', { rate: 900, ...s(1) }), group('young', { state: 'bad', trouble: 1, rate: 50, ...s(400) }), group('old', { state: 'bad', trouble: 1, rate: 5, ...s(9000) })];
  assert.deepEqual(flowLines(flow({ groups }), null, room).groups.map((g) => g.name), ['old', 'young', 'thick', 'thin']);
});

test('the chosen consumer group or topic is never folded', () => {
  assert.equal(idOf({ kind: 'group_family', name: 'a' }), 'gf:a');
  const groups = [group('a', { rate: 3 }), group('b', { rate: 2 }), group('c')];
  assert.deepEqual(flowLines(flow({ groups }), { kind: 'group', name: 'c' }, { topics: 9, groups: 2 }).groups.map((g) => g.id), ['g:c', REST_GROUPS]);
  const topics = [topic('a', { rate: 9 }), topic('b', { rate: 8 }), topic('c', { rate: 7 }), topic('d')];
  assert.deepEqual(flowLines(flow({ topics }), { kind: 'topic', name: 'd' }, { topics: 3, groups: 9 }).topics.map((t) => t.id), ['t:d', REST_TOPICS]);
});

test('too many topics: the late keep their line, the others are two lines, read and not read', () => {
  const topics = [topic('calm', { rate: 5 }), topic('late', { trouble: 1 }), topic('lone', { readers: 0, no_reader: 1, no_reader_rate: 4, rate: 4 }), node('others', 'others:topics', { count: 10, rate: 20, no_reader: 3, no_reader_rate: 6 })];
  const producers = [node('producers', 'p:t:late', { count: 4 }), node('producers', 'p:t:calm', { count: 2 }), node('producers', 'p:others:topics', { count: 5, uncounted: true })];
  const links = [read('t:calm', 'g:a', { rate: 2 }), read('others:topics', 'g:a', { rate: 3, pairs: 7 }), read('t:late', 'g:a', { trouble: 1, bad: 1, delay: 500 })];
  const out = flowLines(flow({ topics, producers, links, groups: [group('a')] }), null, { topics: 3, groups: 9 });
  assert.deepEqual(out.topics.map((t) => [t.id, t.count, t.rate, t.makers]), [['t:late', 1, 1, 4], [REST_TOPICS, 8, 19, null], [UNREAD_TOPICS, 4, 10, null]]);
  assert.deepEqual(out.links.map((l) => [l.source, l.rate, l.pairs, l.age]), [[REST_TOPICS, 5, 8, null], ['t:late', 1, 1, 500]]);
});

test('a crowd by topic keeps the late topics only; by family the families', () => {
  const topics = [topic('a', { rate: 9 }), topic('late', { trouble: 1 })];
  const links = [read('t:a', 'gf:x'), read('t:late', 'gf:x', { trouble: 1 })];
  const groups = [node('group_family', 'gf:x', { count: 80, trouble: 2, pairs: 90, state: 'warn' })];
  const out = flowLines(flow({ topics, links, groups, groups_by: 'family' }), null, room);
  assert.deepEqual(out.topics.map((t) => t.id), ['t:late', REST_TOPICS]);
  assert.deepEqual(out.groups.map((g) => [g.id, g.count, g.lateGroups]), [['gf:x', 80, 2]]);
  assert.deepEqual(flowLines(flow({ topics, links, groups, groups_by: 'family' }), null, room, true).topics.map((t) => t.id), ['t:late', 't:a']);
  const families = [node('family', 'f:a'), node('family', 'f:b', { no_reader: 1, count: 3 })];
  const folded = flowLines(flow({ level: 'families', topics: families, groups_by: 'family' }), null, { topics: 1, groups: 9 });
  assert.deepEqual(folded.topics.map((t) => [t.id, t.count, t.noReader]), [[REST_TOPICS, 4, 1]]);
});

test('a ribbon of several readings is shared by its counts; an abandoned one takes the age of its group', () => {
  const groups = [group('a', { state: 'bad', trouble: 3, pairs: 5 }), group('s', { state: undefined, stopped: true, behind: { lo: 7_000, age: 9_000 } })];
  const links = [read('t:x', 'g:a', { pairs: 5, trouble: 3, bad: 1, catchup: { state: 'never' } as never }), read('t:x', 'g:s')];
  const out = flowLines(flow({ topics: [topic('x')], groups, links }), null, room);
  assert.deepEqual(out.links[0].parts, { bad: 1, warn: 2, ok: 2 });
  assert.equal(out.links[0].never, true);
  assert.deepEqual([out.links[1].stopped, out.links[1].age], [true, 9]);
});

test('a family zoomed counts its producers once; a partial sum and an unknown count stay said', () => {
  const scope = [node('family', 'f:o')];
  const producers = [node('producers', 'p:f:o', { count: 6 })];
  const out = flowLines(flow({ level: 'family', scope, producers, topics: [topic('x', { rate_partial: true } as Partial<FlowNode>)] }), null, room);
  assert.equal(out.block, 6);
  assert.deepEqual([out.topics[0].partial, out.topics[0].makers], [true, null]);
  assert.equal(flowLines(flow({}), null, room).block, undefined);
});

test('a silent collection: nothing is up to date, and no bar is green', () => {
  assert.deepEqual([groupPaint('ok', false, false), groupPaint('ok', false, true)], [{ bar: 'var(--series-2)', fresh: true }, { bar: 'var(--disk)', fresh: false }]);
  assert.equal(groupPaint('stopped', false, false).bar, 'url(#gd-stuck)');
  assert.equal(groupPaint('ok', true, false).bar, 'var(--disk)');
});
