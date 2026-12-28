// The columns and the facts of the table of the connectors: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ConnectorItem } from '../src/lib/api/ecosystem.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { COLUMNS, facts } = await import('../src/pages/connect/table.ts');

const item = (more: Partial<ConnectorItem> = {}): ConnectorItem => ({
  connect: 'main', name: 'a', type: 'sink', class: 'S', state: 'RUNNING', health: 'RUNNING', task_states: {}, topics: ['t'], topics_total: 3, failures_7d: 0,
  tasks: [1, 2, 3].map((id) => ({ id, state: id === 3 ? 'FAILED' : 'RUNNING', worker: `w${id}:8083` })), ...more,
});

test('every sort of the server has a head, once', () => {
  assert.deepEqual(COLUMNS.flatMap((c) => (c.sort ? [c.sort] : [])).sort(), ['failed_tasks', 'failures', 'health', 'lag', 'name']);
});

test('a narrow screen folds the workers; the class and the rejects wait to be ticked', () => {
  assert.deepEqual(COLUMNS.filter((c) => c.fold).map((c) => [c.id, c.fold]), [['type', true], ['tasks', true], ['workers', true], ['topics', true], ['failures', true], ['class', 'always'], ['rejects', 'always']]);
});

test('the facts of a row: what is not known is null, never 0', () => {
  const f = facts(item());
  assert.deepEqual([f.running, f.tasks, f.workers, f.moreWorkers, f.moreTopics, f.lag, f.lagTone, f.rejects], [2, 3, ['w1', 'w2'], 1, 2, null, null, null]);
  const g = facts(item({ lag: 0, behind_ms: 400_000, dlq: { topic: 'd', in_24h: 0, hourly: [], stale: true, shared_with: [] } }));
  assert.deepEqual([g.lag, g.lagTone, g.rejects], [0, 'bad', null]);
});

test('a paused or stopped sink is not late', () => {
  for (const [state, health] of [['PAUSED', 'PAUSED'], ['STOPPED', 'OTHER']]) {
    assert.equal(facts(item({ state, health: health as ConnectorItem['health'], lag: 5, behind_ms: 7_200_000 })).lagTone, null);
  }
});
