// The comparison of the Flow screen, one state after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { FlowCompare } from '../src/lib/api/flow.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { compared, failureOf, goneLines, marksOf } = await import('../src/pages/flow/compare.ts');

const VS = Date.UTC(2026, 0, 1);
const of = (more: Partial<FlowCompare> = {}) => ({ vs: VS, at: VS + 3_600_000, ...more }) as FlowCompare;
const state = (o: Partial<Parameters<typeof compared>[0]> = {}) => compared({ compare: of(), vs: VS, failed: null, at: undefined, flowAt: VS + 3_600_000, live: true, ...o });

test('the failures of the comparison, and those of the flow', () => {
  assert.deepEqual(['no_data', 'bad_request', 'internal', 'no_reading', 'not_found'].map(failureOf), ['nodata', 'order', 'unread', null, null]);
});

test('each state', () => {
  assert.equal(state({ compare: undefined }), null);
  assert.equal(state({ failed: 'order' })!.state, 'failed');
  assert.equal(state({ failed: 'unread' })!.state, 'failed');
  assert.equal(state({ failed: 'nodata' })!.state, 'none');
  assert.equal(state({ compare: of({ none: 'collect_silent' }) })!.state, 'silent');
  assert.equal(state({ compare: of({ none: 'no_history', history_from: VS }) })!.state, 'none');
  assert.equal(state({ compare: of({ none: 'no_history' }) })!.state, 'none');
  const cut = state({ compare: of({ truncated: true, new: 250 }) })!;
  assert.ok(cut.state === 'summary' && cut.totals && cut.rules);
  const whole = state()!;
  assert.ok(whole.state === 'summary' && !whole.totals && !whole.hidden);
  assert.equal(state({ live: false })!.hidden, true);
});

test('marks of the lines, a shared ribbon, what is gone', () => {
  const change = (id: string, more: object) => ({ id, name: id, before: 1, after: 2, ...more });
  const compare = of({
    nodes: [change('t:a', { kind: 'topic', change: 'new' }), change('g:z', { kind: 'group', change: 'gone' })],
    links: [
      change('1', { kind: 'pair', change: 'rate', pct: 40, source: 't:a', target: 'g:x' }),
      change('2', { kind: 'pair', change: 'new', source: 't:hidden1', target: 'g:x' }),
      change('3', { kind: 'pair', change: 'new', source: 't:hidden2', target: 'g:x' }),
    ],
  } as never);
  const lines = { topics: [{ id: 't:a' }, { id: 'rest:topics' }], groups: [{ id: 'g:x' }], links: [{ source: 't:a', target: 'g:x' }, { source: 'rest:topics', target: 'g:x' }] } as never;
  const m = marksOf(compare, lines);
  assert.deepEqual([...m.lines.keys()], ['t:a']);
  assert.equal(m.ribbons.get('t:a|g:x')!.kind, 'up');
  assert.equal(m.ribbons.get('rest:topics|g:x')!.kind, 'many');
  assert.deepEqual(goneLines(compare).map((g) => g.name), ['g:z']);
});
