import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Flow, FlowLink, FlowNode } from '../src/lib/api/flow.ts';
import { onlyNatures, onlyUnread, parseNatures } from '../src/lib/flowFilter.ts';

const node = (id: string, readers = 0) => ({ id, name: id, readers }) as FlowNode;
const link = (source: string, target: string, kind: FlowLink['kind']) => ({ source, target, kind }) as FlowLink;

test('onlyUnread keeps the topics nobody reads and their producers only', () => {
  {
    const flow = {
      producers: [node('p:a'), node('p:b')],
      scope: null,
      topics: [node('t:dlq'), node('t:orders', 2)],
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
