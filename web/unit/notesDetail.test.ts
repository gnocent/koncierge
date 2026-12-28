// The right column of Notes: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GridObject } from '../src/pages/notes/grid.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { objectFigures, noteFigures } = await import('../src/pages/notes/detail.ts');

const t = (key: string) => key;
const topic: GridObject = { kind: 'topic', name: 'a', level: 'alert', told: 'none' };
const note = { id: 1, title: 'T', body: '', keywords: [], author: 'ann', created: 0, updated: 0 };

test('an alert of no known start is not dated, and no note is said', () => {
  const rows = objectFigures(topic, { now: 0, t });
  assert.deepEqual(rows.map((r) => r.value), ['fi.det.noTeam', '–', 'fi.det.no', 'fi.det.none']);
  assert.deepEqual([rows[0].tone, rows[3].tone], ['warn', 'bad']);
});

test('the note opened says who wrote it', () => {
  const rows = objectFigures({ ...topic, level: 'calm', team: 'pay', notes: [1] }, { note, now: 0, t });
  assert.equal(rows.find((r) => r.testid === 'note-by')?.value, 'ann');
  assert.equal(rows[0].value, 'pay');
});

test('a deleted object has its date, no team and no level', () => {
  const rows = objectFigures({ kind: 'gone', name: 'a', level: 'calm', told: 'stale', notes: [1] }, { now: 0, t });
  assert.deepEqual(rows.map((r) => r.label), ['fi.det.goneAt', 'fi.det.notes']);
});

test('a note with no keyword says it', () => {
  assert.equal(noteFigures(note, 'pay', t).at(-1)?.value, 'notes.noKeyword');
});
