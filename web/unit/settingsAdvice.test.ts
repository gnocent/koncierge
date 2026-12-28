// The verdict and « Que faire ? » of the settings, the first case that is true winning: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { advice } from '../src/pages/settings/advice.ts';
import type { SettingsOverview } from '../src/lib/settings.ts';

const say = (key: string) => key;
const base = { saved: 5, applied: 5, from_yaml: false, pending: [], restart_required: false, version: null, sections: [] } as unknown as SettingsOverview;
const failed = [{ key: 'alerts', state: 'failed', error: 'boom' }] as SettingsOverview['sections'];

test('nothing to do', () => {
  const a = advice(base, say, '');
  assert.equal(a.niveau, 'ok');
  assert.equal(a.nom, 'settingsFrame.verdict.applied');
  assert.deepEqual(a.conseils, []);
});

test('a restart that waits: amber, the two commands, the way to what changes', () => {
  const a = advice({ ...base, applied: 4, restart_required: true, pending: ['clusters'] }, say, '');
  assert.equal(a.niveau, 'warn');
  assert.equal(a.texte, 'settingsFrame.verdict.waiting');
  assert.equal(a.conseils[0].href, '/settings?view=versions&version=5&against=4');
  assert.deepEqual(a.conseils[0].commandes, ['systemctl restart koncierge', 'docker restart koncierge']);
});

test('a failed application wins over a restart', () => {
  const a = advice({ ...base, applied: 4, restart_required: true, sections: failed }, say, '');
  assert.equal(a.niveau, 'bad');
  assert.equal(a.nom, 'settings.failed.title');
});

test('a refused version wins over everything, and leads to its line', () => {
  const fallback = { applied: 4, degraded: false, current_refused: true, rescue_only: false, refused: [{ version: 5, actor: 'ops', ts: 0, reason: 'x', section: 'alerts', line: 3 }] };
  const a = advice({ ...base, applied: 4, fallback, sections: failed }, say, '');
  assert.equal(a.nom, 'settingsFrame.verdict.refused');
  assert.equal(a.conseils[0].texte, 'settings.fallback.refused.todo');
  assert.equal(a.conseils[0].href, '/settings?section=alerts&line=3');
});

test('nothing to do, but the production clusters written without approval are named, three at most', () => {
  const a = advice(base, say, '', { unguarded: ['a', 'b', 'c', 'd', 'e'] }, (key, n) => `${key}:${n}`);
  assert.equal(a.niveau, 'ok');
  assert.equal(a.conseils[0].texte, 'settingsFrame.advice.nothing settingsFrame.advice.unguarded:5 a, b, c settingsFrame.advice.and settingsFrame.advice.more:2.');
  assert.deepEqual(a.conseils[0].gras, ['a', 'b', 'c']);
});

test('an open draft: held back it wins over a restart, clean it comes after', () => {
  const waiting = { ...base, applied: 4, restart_required: true };
  const d = { conflict: false, errors: 0, weaker: false, how: 'hot' as const };
  assert.equal(advice(waiting, say, '', { draft: { ...d, errors: 1 } }).nom, 'settingsFrame.draft.errors');
  assert.equal(advice(waiting, say, '', { draft: d }).nom, 'settingsFrame.verdict.restart');
  assert.equal(advice(base, say, '', { draft: d }).texte, 'settingsFrame.draft.nothing');
});
