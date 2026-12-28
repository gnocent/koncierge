// Unit tests of the columns a person keeps in a table, in this browser: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';

// The runes are compiled away by Svelte; here the state is the plain value.
(globalThis as Record<string, unknown>).$state = <T>(v: T) => v;
const store = new Map<string, string>();
let broken = false;
(globalThis as Record<string, unknown>).localStorage = {
  getItem: (k: string) => {
    if (broken) throw new Error('no storage');
    return store.get(k) ?? null;
  },
  setItem: (k: string, v: string) => {
    if (broken) throw new Error('no storage');
    store.set(k, v);
  },
  removeItem: (k: string) => {
    if (broken) throw new Error('no storage');
    store.delete(k);
  },
};
const { chooseColumn, columnChoice, resetColumns } = await import('../src/lib/tableColumns.svelte.ts');

test('by default no column is chosen: the width decides', () => {
  assert.deepEqual(columnChoice('fresh'), {});
});

test('a choice is kept by table, and forgotten on reset', () => {
  chooseColumn('topics', 'size', false);
  chooseColumn('topics', 'team', true);
  assert.deepEqual(columnChoice('topics'), { size: false, team: true });
  assert.deepEqual(JSON.parse(store.get('koncierge.table.topics')!), { size: false, team: true });
  assert.deepEqual(columnChoice('groups'), {});
  resetColumns('topics');
  assert.deepEqual(columnChoice('topics'), {});
  assert.equal(store.has('koncierge.table.topics'), false);
});

test('a column the kept choice does not know takes its default', () => {
  store.set('koncierge.table.old', '{"size":false,"lag":"no"}');
  assert.equal(columnChoice('old').size, false);
  assert.equal(columnChoice('old').lag, undefined);
  assert.equal(columnChoice('old').newer, undefined);
});

test('an unreadable storage gives the defaults, and the choice lasts for the page', () => {
  store.set('koncierge.table.bad', '{not json');
  assert.deepEqual(columnChoice('bad'), {});
  store.set('koncierge.table.null', 'null');
  assert.deepEqual(columnChoice('null'), {});
  broken = true;
  assert.deepEqual(columnChoice('closed'), {});
  chooseColumn('closed', 'size', false);
  assert.deepEqual(columnChoice('closed'), { size: false });
  broken = false;
});
