import { test } from 'node:test';
import assert from 'node:assert/strict';
import { dites, enLettres } from '../src/lib/aide/oreille.ts';

test('enLettres: French numbers in words', () => {
  for (const [n, m] of [[0, 'zéro'], [21, 'vingt et un'], [61, 'soixante et un'], [71, 'soixante et onze'], [80, 'quatre-vingts'], [81, 'quatre-vingt-un'], [91, 'quatre-vingt-onze'], [93, 'quatre-vingt-treize'], [100, 'cent'], [101, 'cent un'], [200, 'deux cents'], [217, 'deux cent dix-sept'], [1000, 'mille'], [1080, 'mille quatre-vingts'], [80000, 'quatre-vingt mille'], [200000, 'deux cent mille'], [417000, 'quatre cent dix-sept mille'], [34853714, 'trente-quatre millions huit cent cinquante-trois mille sept cent quatorze'], [2e9, 'deux milliards']] as [number, string][]) {
    assert.equal(enLettres(n), m);
  }
});

test('dites (fr): what is said of a sentence', () => {
  const attendus: [string, string[]][] = [
    ['Que faire ? : par où commencer.', ['Que faire?', 'Par où commencer.']],
    ['Il porte 93 % du trafic, 1,05 message, 0,5 s, 1 h 21 min.', ['Il porte quatre-vingt-treize pour cent du trafic, un virgule zéro cinq message, zéro virgule cinq seconde, une heure vingt et une minutes.']],
    ['Le résumé', ['Le résumé.']],
    ['Violet : lu dans Kafka. Gris : lu ailleurs.', ['Violet. Lu dans Kafka.', 'Gris. Lu ailleurs.']],
    ['La bande à droite : verte, à jour ; rouge, très en retard.', ['La bande à droite. Verte, à jour. Rouge, très en retard.']],
    ['Est-ce voulu ? Une copie d’erreurs, oui ; des commandes, non.', ['Est-ce voulu?', "Une copie d'erreurs, oui. Des commandes, non."]],
    ['« audit.user-actions.v1 » est vide : rien à lire ; attendez 5 min.', ['« audit user-actions, version un, » est vide. Rien à lire. Attendez cinq minutes.']],
    ['web-clickstream-raw-v1 est vide.', ['Web clickstream raw, version un, est vide.']],
    ['Ouvrez orders.v2.', ['Ouvrez orders, version deux.']],
    ['Ouvrez orders-v2 : il est vide.', ['Ouvrez orders, version deux. Il est vide.']],
    ['Y a-t-il un retard ? Vis-à-vis de quoi ?', ['Y a-t-il un retard?', 'Vis-à-vis de quoi?']],
    ['1 famille, 1 autre machine, 21 erreurs, 1 topic et 1 seule copie.', ['Une famille, une autre machine, vingt et une erreurs, un topic et une seule copie.']],
    ['Les partitions 3-5 et 7–9 du topic.', ['Les partitions trois à cinq et sept à neuf du topic.']],
    ['Les partitions 0,3-5 suivent les brokers 1,2.', ['Les partitions zéro, trois à cinq suivent les brokeurs un, deux.']],
    ['Le topic orders-3-5 porte 1,2 % sur 3 machines.', ['Le topic orders trois cinq porte un virgule deux pour cent sur trois machines.']],
    ['Ouvertes entre 01:34 et 12:00, p0 et p12.', ['Ouvertes entre une heure trente-quatre et douze heures, partition zéro et partition douze.']],
  ];
  for (const [e, r] of attendus) assert.deepEqual(dites(e, 'fr'), r);
});

test('dites (en): sentences cut, colon and semicolon a full stop, a title a full stop, numbers stay digits', () => {
  assert.deepEqual(dites('Violet: read in Kafka. Grey: read elsewhere.', 'en'), ['Violet. Read in Kafka.', 'Grey. Read elsewhere.']);
  assert.deepEqual(dites('The summary', 'en'), ['The summary.']);
  assert.deepEqual(dites('It holds 93% of 1.5 msg/s; wait 5 min.', 'en'), ['It holds 93% of 1.5 messages per second. Wait 5 minutes.']);
});

test('dites: nothing to say gives no text, and a long sentence is said in several, to its end', () => {
  assert.deepEqual(dites('', 'fr'), []);
  assert.deepEqual(dites(' … ', 'en'), []);
  const long = dites(`${'mot '.repeat(200)}fin`, 'fr');
  assert.ok(long.every((x) => x.length <= 600 && x.length > 0));
  assert.match(long.at(-1)!, /fin\.$/); // to its last word
});
