// A hole in the collection, or a chronicle not read, is never « nothing rang »: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AlertsPast } from '../src/lib/api/alerts';
import { plain, words } from './alertsWords.ts';

const { topline } = await import('../src/pages/alerts/past/top.ts');
const { conditions } = await import('../src/pages/alerts/now/conds.ts');

const NOW = Date.UTC(2026, 11, 23, 6, 0);
const H = 3_600_000;
const summary = { total: 0, open: 0, open_severe: 0, closed: 0, closed_unseen: 0, alone: 0, silenced: 0 } as AlertsPast;
const top = (more: object) => topline({ summary, gaps: [], truncated: false, span: '24 h', now: NOW, words, ...more });

test('nothing found over a hole or without the chronicle', () => {
  const r = top({ gaps: [{ from: NOW - 5 * H, to: NOW - H, ongoing: false }] });
  assert.deepEqual([r.verdict.niveau, plain(r.verdict.nom), r.conseils[0].link], ['note', 'Rien n’est mesuré de 01:00 à 05:00', undefined]);
  assert.equal(top({ unread: true }).verdict.niveau, 'note');
  assert.equal(plain(top({ gaps: [{ from: NOW - H, to: NOW, ongoing: true }] }).verdict.nom), 'Rien n’est mesuré depuis 05:00');
  assert.equal(topline({ summary: { ...summary, total: 2, closed: 2 }, gaps: [], unread: true, truncated: false, span: '24 h', now: NOW, words }).verdict.niveau, 'note');
});

test('a relative condition is held by the change, not by the raw value', () => {
  const rule = { metric: 'produce_p99_ms', op: '>' as const, value: 80, unit: 'ms', vs: '1h', and: [{ metric: 'x', op: '>' as const, value: 10, unit: 'ms' }] };
  const [main, added] = conditions(rule, { reading: 450, change: 20, added: [50] });
  assert.deepEqual([main.relative, main.held, added.relative, added.held], [true, false, false, true]);
  assert.equal(conditions({ ...rule, op: '<', value: -50 }, { reading: 3, change: -70 })[0].held, true);
  assert.equal(conditions(rule, { reading: 450 })[0].held, undefined);
});

const hole = { from: NOW - 5 * H, to: NOW - H, ongoing: false };

test('the access is to be checked only for a hole still going on', () => {
  assert.equal(top({ gaps: [hole] }).conseils[0].id, 'unsure');
  assert.equal(top({ unread: true }).conseils[0].id, 'unsure');
  assert.equal(top({ gaps: [{ ...hole, ongoing: true }], past: true }).conseils[0].id, 'past');
  assert.equal(top({ gaps: [{ ...hole, ongoing: true }] }).conseils[0].link, 'health');
});

test('a hole is said beside the alerts found, with a cause or without', () => {
  const found = { ...summary, total: 3, closed: 3 };
  const cause = { episode: 1, kind: 'broker_mute', followers: 2, at: NOW - 6 * H, object: { kind: 'broker', name: '2', n: 1 } };
  for (const s of [found, { ...found, cause }]) {
    const held = topline({ summary: s as AlertsPast, gaps: [hole], truncated: false, span: '24 h', now: NOW, words });
    assert.match(plain(held.verdict.texte), /Rien n’est mesuré de 01:00 à 05:00/);
    assert.equal(held.conseils[0].id, 'unsure');
    const unread = topline({ summary: s as AlertsPast, gaps: [], unread: true, truncated: false, span: '24 h', now: NOW, words });
    assert.match(plain(unread.verdict.texte), /pas lus/);
  }
});

test('a collection that never succeeded is not a hole of one minute', () => {
  const r = top({ never: true, gaps: [{ from: NOW - 60_000, to: NOW, ongoing: false }] });
  assert.deepEqual([r.verdict.niveau, plain(r.verdict.nom), r.conseils[0].link], ['bad', 'Rien n’est jugé : aucune lecture réussie depuis le démarrage', 'health']);
});

test('metadata alone never read says nothing was judged, and the alerts found keep their verdict', async () => {
  const { neverRead } = await import('../src/pages/alerts/past/top.ts');
  assert.equal(neverRead([{ source: 'offsets', age_ms: -1 }]), false);
  assert.equal(neverRead([{ source: 'metadata', age_ms: -1 }]), true);
  const found = { ...summary, total: 3, open: 1, open_severe: 1 } as AlertsPast;
  const cause = { episode: 1, kind: 'broker_mute', followers: 2, at: NOW - 6 * H, object: { kind: 'broker', name: '3', n: 1 } };
  const r = topline({ summary: { ...found, cause } as AlertsPast, gaps: [{ from: NOW - 60_000, to: NOW, ongoing: true }], truncated: false, span: '24 h', now: NOW, words, never: true });
  assert.equal(r.verdict.niveau, 'bad');
  assert.doesNotMatch(plain(r.verdict.nom), /Rien n’est/);
  assert.match(plain(r.verdict.texte), /aucune lecture réussie/);
  const calm = topline({ summary: { ...summary, total: 2, closed: 2 } as AlertsPast, gaps: [], truncated: false, span: '24 h', now: NOW, words, never: true });
  assert.equal(calm.verdict.niveau, 'note');
});
