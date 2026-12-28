import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Flow, FlowLink, FlowNode } from '../src/lib/api/flow.ts';
import { onlyNatures, onlyUnread, parseNatures, unreadTopics } from '../src/lib/flowFilter.ts';
import { flowFigures } from '../src/lib/flowSummary.ts';

const node = (id: string, readers = 0, no_reader?: number) => ({ id, name: id, readers, no_reader }) as FlowNode;
const link = (source: string, target: string, kind: FlowLink['kind']) => ({ source, target, kind }) as FlowLink;

test('onlyUnread keeps the topics nobody reads and their producers only', () => {
  {
    const flow = {
      producers: [node('p:a'), node('p:b')],
      scope: null,
      topics: [node('t:dlq', 0, 1), node('t:orders', 2)],
      brokers: null,
      members: null,
      groups: [node('g:x')],
      links: [link('p:a', 't:dlq', 'produced'), link('p:b', 't:orders', 'produced'), link('t:orders', 'g:x', 'read')],
    } as unknown as Flow;
    const out = onlyUnread(flow);
    assert.deepEqual(out.topics?.map((n) => n.id), ['t:dlq']);
    assert.deepEqual(out.producers?.map((n) => n.id), ['p:a']);
    assert.deepEqual(out.groups, []);
    assert.equal(out.links?.length, 1);
  }
});

test('onlyNatures keeps the groups of the natures asked and the links that reach them', () => {
  const g = (id: string, nature?: 'connect' | 'streams') => ({ ...node(id), kind: 'group', nature }) as FlowNode;
  const flow = {
    groups: [g('g:app'), g('g:sink', 'connect'), g('g:st', 'streams')],
    members: null,
    links: [link('t:a', 'g:app', 'read'), link('t:a', 'g:sink', 'read'), link('t:a', 'g:st', 'read')],
  } as unknown as Flow;
  assert.equal(onlyNatures(flow, []), flow);
  assert.deepEqual(onlyNatures(flow, ['app']).groups?.map((n) => n.id), ['g:app']);
  const two = onlyNatures(flow, ['connect', 'streams']);
  assert.deepEqual(two.groups?.map((n) => n.id), ['g:sink', 'g:st']);
  assert.equal(two.links?.length, 2);
  assert.deepEqual(parseNatures('streams,x,app'), ['app', 'streams']);
});

test('a family with a single unread topic counts 1 and stays under the filter', () => {
  const flow = {
    // A family with three readers, one of its topics unread; a topic nobody reads that is empty or internal (no `no_reader`).
    topics: [node('f:orders', 3, 1), node('t:empty'), node('t:dlq', 0, 1), node('o:others', 0, 2)],
    producers: null,
    groups: null,
    links: null,
    copies: { rack: 0, rack_any: 0 },
  } as unknown as Flow;
  assert.equal(unreadTopics(flow.topics), 4);
  assert.deepEqual(onlyUnread(flow).topics?.map((n) => n.id), ['f:orders', 't:dlq', 'o:others']);
  assert.equal(flowFigures(flow).topics.unread, 4);
});

test('onlyNatures takes the paths and the pairs of the groups put away with them', () => {
  const g = (id: string, nature?: 'connect') => ({ ...node(id), kind: 'group', nature }) as FlowNode;
  const flow = {
    groups: [g('g:app'), g('g:sink', 'connect')],
    members: null,
    links: [],
    paths: [{ topic: 't:a', place: 'r:x', group: 'g:app', rate: 1, lag: 0 }, { topic: 't:a', place: 'r:x', group: 'g:sink', rate: 2, lag: 0 }],
    pairs: [{ topic: 't:a', group: 'g:app', lag: 0 }, { topic: 't:a', group: 'g:sink', lag: 0 }],
  } as unknown as Flow;
  const out = onlyNatures(flow, ['app']);
  assert.deepEqual(out.paths?.map((p) => p.group), ['g:app']);
  assert.deepEqual(out.pairs?.map((p) => p.group), ['g:app']);
});
