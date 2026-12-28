// Unit tests of the head of the mails: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { topline } from '../src/pages/mails/top.ts';
import { alert, channel, mail, outgoing, words } from './mailsData.ts';

const head = (o: Parameters<typeof outgoing>[0], from = 100) => topline(outgoing(o), '7d', from, words);
const total = (sent = 0, waiting = 0, failed = 0, unsure = 0) => ({ sent, waiting, failed, unsure });

test('all left; what was not counted is not nothing sent', () => {
  const h = head({ total: total(3), channels: [channel('mail', { sent: 3 })], alerts: [alert(1, { sent: 2 })], mails: [mail(1)] });
  assert.equal(h.verdict!.nom, 'Tout est parti');
  assert.deepEqual(h.items.map((i) => [i.valeur, i.libelle]), [['3', 'partis en 7 jours, vers 1 destinataire'], ['2', 'alertes envoyées']]);
  assert.equal(h.items[0].detail, undefined);
  assert.equal(head({ total: total(3), counted_since: 200 }).items[0].detail, 'rappels comptés depuis j200');
  assert.equal(head({ counted_since: 200 }).verdict!.nom, 'Rien de compté');
  assert.deepEqual(head({}), { verdict: undefined, items: [] });
});

test('not arrived first, five figures at most', () => {
  const h = head({
    total: total(5, 2, 2, 1),
    channels: [channel('mail', { sent: 5, waiting: 2, state: 'failing', held: 4 })],
    mails: [mail(1, { state: 'failed' }), mail(2, { state: 'unknown' })],
  });
  assert.equal(h.verdict!.nom, '4 pas arrivés');
  assert.equal(h.verdict!.texte, 'chez 1 destinataire');
  assert.deepEqual(h.items.map((i) => i.id), ['waiting', 'refused', 'given-up', 'unsure', 'held']);
});

test('a relay down, an unsure mail, the cap', () => {
  assert.equal(head({ total: total(0, 2), relay: { reason: 'timeout', since: 7, channels: [] } }).verdict!.texte, 'depuis j7, aucun courriel ne part');
  assert.equal(head({ total: total(0, 0, 0, 1) }).verdict!.niveau, 'warn');
  assert.equal(head({ channels: [channel('mail', { held: 3 })] }).verdict!.nom, 'Gardés par le plafond');
});

test('reserved says so and nothing of what it hides', () => {
  const h = head({ reserved: true });
  assert.equal(h.verdict!.nom, 'Journal réservé');
  assert.deepEqual(h.items, []);
});
