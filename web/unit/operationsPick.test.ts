// The line the column of In progress describes: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { pick } = await import('../src/pages/operations/live/pick.ts');

const op = (states: string[]) => ({
  every_ms: 5000, ended: 0,
  operation: { state: 'active', defs: states.map((_, i) => ({ id: `${i + 1}` })), units: states.map((state, i) => ({ unit: `${i + 1}`, state })) },
}) as never;

test('the unit that runs, else the next one; the address wins while its line is there', () => {
  assert.deepEqual(pick(op(['checked', 'catching_up', 'pending']), null), { kind: 'unit', name: '2' });
  assert.deepEqual(pick(op(['checked', 'checked', 'pending']), null), { kind: 'unit', name: '3' });
  assert.deepEqual(pick(op(['checked', 'down']), 'unit:1'), { kind: 'unit', name: '1' });
  assert.deepEqual(pick(op(['checked', 'down']), 'unit:9'), { kind: 'unit', name: '2' });
});

test('a broker away that nobody declared, and nothing', () => {
  const live = { every_ms: 5000, ended: 0, seen_open: [{ from: 1, restarts: [{ broker: 9, down: 1, state: 'down' }] }] } as never;
  assert.deepEqual(pick(live, null), { kind: 'broker', id: 9 });
  assert.equal(pick({ every_ms: 5000, ended: 0 } as never, 'job:4'), undefined);
});

test('a work is chosen by its job, and alone it is the line of the column', () => {
  const live = { every_ms: 5000, ended: 0, work: [{ kind: 'reassignment', external: true }, { kind: 'placement.leaders', job: 4 }, { kind: 'reassignment', job: 7 }] } as never;
  assert.deepEqual(pick(live, 'job:7'), { kind: 'job', id: 7 });
  assert.deepEqual(pick(live, null), { kind: 'job', id: 4 });
});
