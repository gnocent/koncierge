// What is not judged, muted or failed is said, never « nothing rings » nor « sent »: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AlertsNow, ChannelSetting, FollowedAlert } from '../src/lib/api/alerts';
import { plain, words } from './alertsWords.ts';

const { topline, unjudged } = await import('../src/pages/alerts/now/top.ts');
const { sentSaid } = await import('../src/pages/alerts/sent.ts');
const { whoSaid } = await import('../src/pages/alerts/now/who.ts');

const NOW = Date.UTC(2026, 11, 23, 3, 30);
const AT = Date.UTC(2026, 11, 23, 3, 12);
const summary = { open: 0, severe: 0, untaken: 0, unseen: 0, silenced: 0, waiting: 0, closing: 0, causes: [] } as AlertsNow;
const channel = { channel: 'mail', min_severity: 'info' } as ChannelSetting;
const alert = (more: object) => ({ severity: 'severe', since: AT, ...more }) as unknown as FollowedAlert;

test('an empty list from a mute source or a failed read says since when nothing is judged', () => {
  assert.equal(plain(unjudged({ mute: [{ age_ms: NOW - AT }], failed: false, readAt: NOW, now: NOW }, words)), 'Rien n’est jugé depuis 03:12');
  assert.equal(plain(unjudged({ mute: [], failed: true, readAt: AT, now: NOW }, words)), 'Rien n’est jugé depuis 03:12');
  assert.match(unjudged({ mute: [{ age_ms: -1 }], failed: false, readAt: NOW, now: NOW }, words)!, /aucune lecture/);
  assert.equal(unjudged({ mute: [], failed: false, readAt: NOW, now: NOW }, words), undefined);
  const r = topline({ items: [], summary: { ...summary, frozen: { at: AT, of: 'all' } }, silences: [], channels: [channel], now: NOW, words });
  assert.deepEqual([r.verdict.niveau, plain(r.verdict.nom), r.etat.niveau], ['bad', 'Rien n’est jugé depuis 03:12', 'mute']);
});

test('a silence of the whole cluster is said first, to its latest end', () => {
  const silences = [{ id: 1, object: 'orders', until: NOW + 3_600_000, reason: '' }, { id: 2, object: '', until: NOW + 7_200_000, reason: '' }] as never;
  const r = topline({ items: [], summary, silences, channels: [channel], now: NOW, words });
  assert.equal(plain(r.conseils[0].texte), 'Sourdine sur tout le cluster jusqu’à 05:30, et 1 autre silence.');
});

test('a reminder that failed after a first sending is said as a failure', () => {
  const a = alert({ episode: { deliveries: [{ channel: 'webhook', first: AT, error: 'refused', next_try: NOW }] } });
  const s = sentSaid(a, [channel], NOW, words);
  assert.deepEqual([s.tone, plain(s.text)], ['fail', 'Webhook des alertes, dernier envoi en échec sur Webhook des alertes : connexion refusée, nouvel essai à 03:30']);
});

test('silence and operation before the wait, and no hour without a channel', () => {
  const said = (a: object, channels = [channel]) => plain(whoSaid(alert(a), channels, 720_000, NOW, words));
  assert.equal(said({ silenced: true, silence: { until: NOW } }), 'silence, 03:30');
  assert.equal(said({ expected: { operation: 1 } }), 'attendue');
  assert.equal(said({}), 'en attente, part à 03:24');
  assert.equal(said({}, []), 'en attente, aucun canal');
});
