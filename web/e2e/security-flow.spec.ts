import { test, expect } from '@playwright/test';
import type { SecurityFlow, SecurityFlowNode } from '../src/lib/api/security';
import { flowDraw, type Say, levelOf, MAX_WIDTH, MIN_WIDTH, widthOf } from '../src/lib/securityFlow';

const say: Say = (k, p) => `${k}:${JSON.stringify(p ?? {})}`;

// The drawing of the flow of the rights (SE-2): a pure function of what the server gathered.

const node = (id: string, over: Partial<SecurityFlowNode> = {}): SecurityFlowNode => ({ id, kind: 'principal', name: id, count: 1, denies: 0, broad: 0, ...over });
const flow = (over: Partial<SecurityFlow>): SecurityFlow => ({ state: 'ok', at: 0, total: 0, principals: [], operations: [], resources: [], links: [], ...over });

test('the ribbons are as thick as the square root of their ACLs, the worst level of what goes through colours them', () => {
  expect(widthOf(100, 100)).toBe(MAX_WIDTH);
  expect(widthOf(25, 100)).toBeCloseTo(MIN_WIDTH + (MAX_WIDTH - MIN_WIDTH) / 2);
  expect(levelOf({ denies: 1, broad: 3 })).toBe('deny');
  expect(levelOf({ denies: 0, broad: 3 })).toBe('broad');
  expect(levelOf({ denies: 0, broad: 0 })).toBe('allow');
  const d = flowDraw(
    flow({
      total: 5,
      principals: [node('p:a', { count: 4, denies: 1 }), node('p:others', { kind: 'others', names: 3, count: 1 })],
      operations: [node('o:Read', { kind: 'operation', count: 5, denies: 1 })],
      resources: [node('r:topic:named', { kind: 'named', resource_type: 'topic', names: 2, count: 5, denies: 1 })],
      links: [
        { from: 'p:a', to: 'o:Read', count: 4, denies: 1, broad: 0 },
        { from: 'p:others', to: 'o:Read', count: 1, denies: 0, broad: 0 },
      ],
    }),
    say,
  );
  expect(d.empty).toBe(false);
  expect(d.cols.map((c) => c.length)).toEqual([2, 1, 1]);
  expect(d.cols[0][0].marked).toBe(true);
  expect(d.cols[0][1].name).toBe('security.flow.others:{"n":3}');
  expect(d.cols[2][0].name).toBe('security.flow.named.topic:{"n":2}');
  expect(d.links[0].level).toBe('deny');
  expect(d.links[0].width).toBe(MAX_WIDTH);
  expect(d.links[1].width).toBeLessThan(d.links[0].width);
});

test('a cluster without ACLs is mute', () => {
  expect(flowDraw(flow({}), say).empty).toBe(true);
});
