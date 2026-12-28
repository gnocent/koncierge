// The geometry of the drawing by worker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ConnectHealthCluster, ConnectorItem } from '../src/lib/api/ecosystem.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { workersFrame, workersHeight, silentLines } = await import('../src/pages/connect/workers.ts');

const item = (name: string, workers: (string | undefined)[], failed = false): ConnectorItem => ({
  connect: 'main', name, type: 'sink', class: 'S', state: 'RUNNING', health: failed ? 'FAILED' : 'RUNNING', task_states: {}, topics: [], topics_total: 0, failures_7d: 0,
  tasks: workers.map((worker, id) => ({ id, worker, state: !worker ? 'UNASSIGNED' : failed && id === 0 ? 'FAILED' : 'RUNNING' })),
});
const health = (tasks: number[], unassigned = 0): ConnectHealthCluster[] => [{
  name: 'main', reachable: true, unassigned_tasks: unassigned, delay_ms: 0, blocked: false, addresses: [], group: null,
  workers: tasks.map((n, i) => ({ id: `w${i + 1}:8083`, tasks: n ? { RUNNING: n } : {}, connectors: n })),
}];
const read = (h: ConnectHealthCluster[], items: ConnectorItem[]) => workersFrame({ health: h, items, w: 1131, h: 568, narrow: false });

test('a worker without a task has its row and lacks as many as the busiest holds', () => {
  const f = read(health([2, 0]), [item('a', ['w1:8083', 'w1:8083'])]);
  assert.deepEqual(f.rows.map((r) => [r.id, r.total, r.less, r.blocks.length, r.other]), [['w1:8083', 2, 0, 2, null], ['w2:8083', 0, 2, 0, null]]);
  // One task each would be equal: half of the two.
  assert.equal(f.fair[0].x < f.rows[0].blocks[1].x + 1 && f.fair[0].x > f.rows[0].blocks[0].x, true);
});

test('a task without a worker makes a row of its own, last', () => {
  const f = read(health([1], 1), [item('a', ['w1:8083', undefined])]);
  assert.deepEqual(f.rows.map((r) => [r.id, r.total, r.blocks.length]), [['w1:8083', 1, 1], [null, 1, 1]]);
});

test('what the list does not show is one block and moves no share', () => {
  const all = read(health([3, 1]), [item('a', ['w1:8083', 'w2:8083']), item('b', ['w1:8083', 'w1:8083'], true)]);
  const filtered = read(health([3, 1]), [item('a', ['w1:8083', 'w2:8083'])]);
  assert.deepEqual(filtered.rows.map((r) => [r.total, r.blocks.length, r.other?.n]), [[3, 1, 2], [1, 1, undefined]]);
  assert.deepEqual(filtered.fair, all.fair);
  // The failed ones come first.
  assert.equal(all.rows[0].blocks[0].item.name, 'b');
});

test('a Connect cluster that does not answer, or was never read, is said with its reason; a first reading under way is not', () => {
  const cluster = (name: string, reachable: boolean, more: object = {}) => ({ name, reachable, connectors: 0, failed: 0, at: 0, ...more });
  assert.deepEqual(
    silentLines([cluster('ok', true), cluster('lost', false, { reason: 'unreachable', at: 5 }), cluster('never', false), cluster('new', false, { reading: true })]),
    [{ name: 'lost', reason: 'unreachable' }, { name: 'never', reason: 'error' }],
  );
});

test('twenty workers: the box keeps the height of the rows and of the legend', () => {
  const h = health(Array(20).fill(1));
  const rows = read(h, []).rows;
  assert.ok(workersHeight(h) >= rows.at(-1)!.y + rows.at(-1)!.h + 40 && workersHeight(h) > 568);
});
