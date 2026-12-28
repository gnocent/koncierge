// The verdict, the figures and the advice of the alerts going on: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AlertsNow, FollowedAlert } from '../src/lib/api/alerts';
import { plain, words } from './alertsWords.ts';

const { topline } = await import('../src/pages/alerts/now/top.ts');

const NOW = Date.UTC(2026, 11, 23, 3, 30);
const AT = Date.UTC(2026, 11, 23, 2, 57);
const cause = { episode: 1, kind: 'broker_lost', object: { kind: 'broker' as const, name: '7', n: 1 }, at: AT, followers: 2, taken: true };
const alert = (id: string, more: object = {}): FollowedAlert => ({ cluster: 'c', id, kind: 'growing_lag', severity: 'severe', total: 1, since: AT, object: { kind: 'group', name: id, n: 1 }, episode: { id: 9 } as never, ...more });
const summary = (more: Partial<AlertsNow> = {}): AlertsNow => ({ open: 3, severe: 2, untaken: 2, unseen: 3, silenced: 0, waiting: 0, closing: 0, causes: [], ...more });
const mail = { channel: 'mail', kind: 'mail' as const, destination: '', min_severity: 'info' as const, reminder_ms: 0, type: 'generic' as const, max_per_hour: 0, header_names: null };
const top = (o: Partial<Parameters<typeof topline>[0]> = {}) => topline({ items: [alert('eta')], summary: summary(), silences: [], channels: [mail], now: NOW, words, ...o });
const said = (r: ReturnType<typeof topline>) => [r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)];
const advice = (r: ReturnType<typeof topline>) => r.conseils.map((c) => plain(c.texte));
const tiles = (r: ReturnType<typeof topline>) => r.items.map((i) => [i.id, plain(i.valeur), plain(i.libelle)]);

test('nothing rings: said so, and « no failed sending » only when the sendings were read and none failed', () => {
  const r = top({ items: [], summary: summary({ open: 0, severe: 0, untaken: 0 }) });
  assert.deepEqual(said(r), ['ok', 'Rien ne sonne', 'tout est sous ses seuils.']);
  assert.deepEqual([r.items, advice(r), r.etat.texte], [[], ['Aucun envoi en échec depuis 24 h.'], 'rien ne sonne']);
  assert.deepEqual(advice(top({ items: [], channels: null })), ['Rien.']);
  assert.deepEqual(advice(top({ items: [], channels: [{ ...mail, capped: { n: 1, until: NOW } }] })), ['Rien.']);
});

test('only alerts waiting or closing: not empty, nothing to take', () => {
  const r = top({ summary: summary({ open: 0, severe: 0, untaken: 0, waiting: 1, closing: 1 }) });
  assert.deepEqual(said(r), ['note', 'Rien à prendre', '1 en attente, 1 se referme']);
  assert.deepEqual(r.items, []);
});

test('a cause: the broker, then what happened; who is on it, then where to start', () => {
  const items = [alert('a-root', { kind: 'broker_lost', episode: { id: 1, taken: { by: 'nadia', at: AT } } }), alert('eta-predictor')];
  const r = top({ items, summary: summary({ causes: [cause], first: 'eta-predictor' }) });
  assert.deepEqual(said(r), ['bad', 'Broker 7 arrêté depuis 02:57', '2 autres alertes sonnent depuis']);
  assert.deepEqual(tiles(r), [
    ['severe', '2 à traiter', 'sur 3 alertes ouvertes'],
    ['untaken', '2 sans personne', 'dont eta-predictor'],
  ]);
  assert.deepEqual(advice(r), ['Relancer le broker 7 : nadia s’en occupe.', 'Puis l’alerte sur eta-predictor : personne ne l’a prise.']);
  assert.equal(r.etat.texte, '3 alertes, 2 sans personne');
});

test('a cause that is over: the verdict is about what still rings, and nothing is to restart', () => {
  const r = top({ summary: summary({ causes: [{ ...cause, end: NOW }, cause], first: 'eta' }) });
  assert.deepEqual(said(r), ['bad', '3 alertes', 'depuis l’arrêt : Broker 7 arrêté']);
  assert.equal(r.verdict.bulle, 'et 1 autre cause');
  assert.deepEqual(advice(r), ['Commencer par l’alerte sur eta : personne ne l’a prise.']);
});

test('what nobody has taken is an alert: by its object, or by what it says without one', () => {
  const start = (more: object) => advice(top({ items: [alert('eta', more)], summary: summary({ open: 1, untaken: 1, first: 'eta' }) }))[0];
  assert.equal(start({ object: { kind: 'topic', n: 5 } }), 'Commencer par l’alerte sur 5 topics : personne ne l’a prise.');
  assert.equal(start({ kind: 'replicas_out_of_isr', object: { kind: 'broker', name: '6', n: 1 } }), 'Commencer par l’alerte sur le broker 6 : personne ne l’a prise.');
  // About the whole cluster, it lists brokers by their number: they are its objects.
  assert.equal(start({ kind: 'request_threads_saturated', object: { kind: 'cluster', n: 1 }, items: ['4'] }), 'Commencer par l’alerte sur le broker 4 : personne ne l’a prise.');
  assert.equal(start({ kind: 'disk_full', object: { kind: 'cluster', n: 2 }, items: ['1', '3'], total: 2 }), 'Commencer par l’alerte sur 2 brokers : personne ne l’a prise.');
  assert.equal(start({ kind: 'host_agent_silent', object: { kind: 'cluster', n: 1 }, items: ['kafka-c'] }), 'Commencer par l’alerte sur kafka-c : personne ne l’a prise.');
  assert.match(start({ kind: 'quorum_unstable', object: undefined }), /^Commencer par l’alerte « .+ » : personne ne l’a prise\.$/);
});

test('no cause, and several objects are counted by their kind', () => {
  const r = top({ items: [alert('x', { object: { kind: 'group', n: 5 }, total: 5 })], summary: summary({ first: 'x' }) });
  assert.deepEqual(said(r), ['bad', '3 alertes', 'dont 2 à traiter']);
  assert.equal(tiles(r)[1][2], 'dont 5 consumer groups');
});

test('frozen: the last reading, never a made-up hour, and the collection first', () => {
  const r = top({ summary: summary({ frozen: { at: AT, of: 'all' } }) });
  assert.deepEqual(said(r), ['bad', 'Figées à 02:57', 'plus rien n’est mesuré']);
  assert.deepEqual([advice(r)[0], r.conseils[0].link], ['Rétablir la collecte d’abord : ces alertes sont figées.', 'health']);
  assert.deepEqual(said(top({ summary: summary({ frozen: { of: 'all' } }) })), ['bad', 'Figées', 'aucune lecture réussie depuis le démarrage']);
});

test('a silence in force leads the advice, with its reason', () => {
  const s = { id: 1, cluster: 'c', until: Date.UTC(2026, 11, 23, 8), author: 'n', reason: 'astreinte', created: AT };
  assert.equal(advice(top({ silences: [s] }))[0], 'Sourdine sur tout le cluster jusqu’à 08:00 (astreinte) : rien ne part.');
  assert.equal(advice(top({ silences: [{ ...s, object: 'eta', reason: '' }] }))[0], 'Silence sur eta jusqu’à 08:00.');
  assert.equal(advice(top({ silences: [s, { ...s, id: 2 }] }))[0], 'Sourdine sur tout le cluster jusqu’à 08:00 (astreinte), et 1 autre silence.');
});

test('a channel that fails, one that failed for closed alerts, and none at all', () => {
  const failing = { ...mail, failing: { since: AT, reason: 'refused', not_reached: 8 } };
  assert.deepEqual(tiles(top({ channels: [failing] })).at(-1)!.slice(2), ['8 alertes pas parties']);
  assert.deepEqual(tiles(top({ channels: [{ ...mail, failing_closed: { n: 2, since: AT, reason: 'refused' } }] })).at(-1)!.slice(2), ['2 alertes closes pas parties']);
  assert.deepEqual(tiles(top({ channels: [] })).at(-1), ['channel', 'Aucun canal', 'personne n’est prévenu']);
});
