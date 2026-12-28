// The verdict, the figures and the advice of the history of the alerts: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AlertsPast } from '../src/lib/api/alerts';
import { plain, words } from './alertsWords.ts';

const { topline } = await import('../src/pages/alerts/past/top.ts');

const NOW = Date.UTC(2026, 11, 23, 6, 0);
const cause = { episode: 1, kind: 'broker_lost', object: { kind: 'broker' as const, name: '7', n: 1 }, at: Date.UTC(2026, 11, 23, 2, 57), end: Date.UTC(2026, 11, 23, 3, 58), followers: 8 };
const summary = (more: Partial<AlertsPast> = {}): AlertsPast => ({ total: 11, open: 0, open_severe: 0, closed: 11, closed_unseen: 0, alone: 0, silenced: 0, ...more });
const top = (s: AlertsPast, more: object = {}) => topline({ summary: s, gaps: [], truncated: false, span: '24 h', now: NOW, words, ...more });
const said = (r: ReturnType<typeof topline>) => [r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)];

test('a cause: only what came from it is put on it', () => {
  assert.deepEqual(said(top(summary({ cause }))), ['ok', '11 alertes, dont 9 pour une cause', 'Broker 7 arrêté de 02:57 à 03:58']);
  assert.equal(said(top(summary({ total: 9, cause })))[1], '9 alertes, une seule cause');
  assert.equal(said(top(summary({ cause: { ...cause, end: undefined } })))[2], 'Broker 7 arrêté depuis 02:57');
});

test('figures, and the alert that comes back heads what to do', () => {
  const r = top(summary({ open: 3, open_severe: 2, alone: 4, recurring: { alert: 'growing_lag:eta', kind: 'growing_lag', object: { kind: 'group', name: 'eta', n: 1 }, n: 5, alone: 3 } }));
  assert.deepEqual(r.items.map((i) => [i.id, plain(i.valeur), plain(i.libelle)]), [
    ['open', '3 encore ouvertes', 'dont 2 à traiter'],
    ['alone', '4 résorbées seules', 'personne ne les a prises'],
    ['again', '5 fois', 'eta'],
  ]);
  assert.deepEqual([r.conseils[0].id, r.conseils[0].link], ['again', 'rules']);
});

test('nothing rang, a cut list, and a collection that stopped', () => {
  assert.equal(said(top(summary({ total: 0 })))[1], 'Rien n’a sonné en 24 h.');
  assert.equal(said(top(summary({ total: 500 }), { truncated: true }))[1], 'au moins 500 alertes en 24 h');
  const r = top(summary(), { gaps: [{ from: NOW - 3_600_000, to: NOW, ongoing: true }] });
  assert.deepEqual([said(r)[1], r.conseils[0].link], ['Rien n’est mesuré depuis 05:00', 'health']);
});

test('at a past date what is open is said at that date, and nothing is to be done', () => {
  const r = topline({ summary: { total: 2, open: 1, open_severe: 1, closed: 1, closed_unseen: 0, alone: 0, silenced: 0 } as never, gaps: [], truncated: false, span: '24 h', now: 1_000_000, words, past: true });
  assert.match(r.verdict.texte, /cette date/);
  assert.deepEqual(r.conseils.map((c) => c.id), ['past']);
});

test('one alert still open is said in the singular, and is what there is to do', () => {
  const r = top(summary({ total: 1, open: 1, closed: 0 }), { gaps: [{ from: NOW - 7_200_000, to: NOW - 3_600_000, ongoing: false }] });
  assert.match(said(r)[2], /^1 encore ouverte ·/);
  assert.equal(plain(r.items[0].libelle), 'aucune à traiter');
  assert.deepEqual([r.conseils[0].id, plain(r.conseils[0].texte)], ['open', 'Reprendre l’alerte encore ouverte, dans En cours.']);
});
