// What became of the sending of an alert: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ChannelSetting, FollowedAlert } from '../src/lib/api/alerts';
import { plain, words } from './alertsWords.ts';

const { sentSaid } = await import('../src/pages/alerts/sent.ts');

const AT = Date.UTC(2026, 11, 23, 3, 40);
const channel = (name: string, more: object = {}) => ({ channel: name, min_severity: 'info', ...more }) as ChannelSetting;
const delivery = (name: string, more: object = {}) => ({ channel: name, first: AT, last: AT, sent: 1, reminders: 0, ...more });
const alert = (deliveries: object[] = [], more: object = {}, taken?: object) => ({ severity: 'warn', episode: { deliveries, taken }, ...more }) as unknown as FollowedAlert;
const said = (a: FollowedAlert, channels = [channel('webhook'), channel('mail')]) => plain(sentSaid(a, channels, AT, words).text);

test('told, and told by some only', () => {
  assert.equal(said(alert([delivery('webhook'), delivery('mail')])), 'Webhook des alertes, Destinataires des alertes');
  assert.equal(said(alert([delivery('webhook'), delivery('mail', { first: 0, error: 'refused' })])), 'Webhook des alertes seul');
});

test('not sent: why, and when it is tried again, or given up', () => {
  assert.equal(said(alert([delivery('mail', { first: 0, error: 'refused', next_try: AT })])), 'pas partie : connexion refusée, nouvel essai à 03:40');
  assert.equal(said(alert([delivery('mail', { first: 0, error: 'timeout' })])), 'pas partie : délai dépassé, abandonnée');
});

test('nothing sent yet: the reason, the most telling first', () => {
  assert.equal(said(alert([], { silenced: true, expected: { operation: 1 } })), 'sous silence');
  assert.equal(said(alert([], { expected: { operation: 1 } })), 'attendue');
  assert.equal(said(alert([], { link: { ended: false, held: ['mail'] } })), 'retenue avec la cause');
  assert.equal(said(alert(), []), 'aucun canal');
  assert.equal(said(alert(), [channel('mail', { min_severity: 'severe' })]), 'sous le niveau des canaux');
  assert.equal(said(alert(), [channel('mail', { capped: { n: 4, until: AT } })]), 'gardée jusqu’à 03:40');
  assert.equal(said(alert()), 'pas encore');
});

test('the soonest reminder, none once the alert is taken or when no channel repeats', () => {
  const two = [delivery('webhook', { next_reminder: AT + 60 }), delivery('mail', { next_reminder: AT + 30 })];
  assert.deepEqual(sentSaid(alert(two), [], AT, words).next, { at: AT + 30, channel: 'Destinataires des alertes' });
  assert.equal(sentSaid(alert(two, {}, { by: 'n' }), [], AT, words).next, undefined);
  assert.equal(sentSaid(alert([delivery('mail')]), [], AT, words).next, undefined);
});

const { sendings } = await import('../src/pages/alerts/sent.ts');

test('the sendings: quiet only when nothing is held or failing, a team only when it fails', () => {
  const read = (l: ChannelSetting[]) => sendings(l, AT, words);
  assert.equal(read([channel('mail'), channel('team:ops:mail')]).channels.length, 1);
  assert.equal(plain(read([channel('mail')]).quiet), 'Aucun envoi en échec depuis 24 h.');
  const ill = read([channel('webhook'), channel('mail', { failing: { since: AT, reason: 'refused', not_reached: 2 } })]);
  assert.equal(ill.quiet, undefined);
  assert.deepEqual(ill.channels.map((c) => [c.tone, plain(c.text)]), [['ok', ''], ['fail', 'en échec depuis 03:40 : connexion refusée, 2 alertes pas parties']]);
  assert.equal(read([channel('mail', { capped: { n: 4, until: AT } })]).channels[0].tone, 'wait');
  assert.equal(plain(read([]).channels[0].text), 'Aucun canal : personne n’est prévenu');
});
