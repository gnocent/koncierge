import { test } from 'node:test';
import assert from 'node:assert/strict';
import { choixVoix, morceaux, phrases, phrasesReponse, pourServeur, voixLocale } from '../src/lib/aide/phrases.ts';

test('phrases: title, what, look at, then; quotation marks are not said', () => {
  assert.deepEqual(phrases({ titre: 'La colonne', quoi: 'Un conseil.', regarder: '« Que faire ? » : par où commencer.', ensuite: 'Suivez son bouton.' }), [
    'La colonne',
    'Un conseil.',
    'Que faire ? : par où commencer.',
    'Suivez son bouton.',
  ]);
  assert.deepEqual(phrases({ titre: 'T', quoi: 'Q', regarder: 'Open “Physical view”.' }), ['T', 'Q', 'Open Physical view.']);
});

test('phrases: the sentence of the assistant replaces the three lines', () => {
  assert.deepEqual(phrases({ titre: 'T', quoi: 'Q', regarder: 'R', phrase: 'Ici, ce broker.' }), ['Ici, ce broker.']);
});

test('phrasesReponse: no Markdown, table, code or chart marker, five sentences at most', () => {
  const md = [
    '## Résumé',
    'Le **topic** `orders` est en retard. Voyez [le détail](/c/x) ici.',
    '',
    '| a | b |',
    '|---|---|',
    '| 1 | 2 |',
    '[[graphique:g1]]',
    '```sql',
    'select 1.',
    '```',
    '- Premier point.',
    '- Deuxième point !',
    'Troisième ? Quatrième. Cinquième. Sixième.',
  ].join('\n');
  assert.deepEqual(phrasesReponse(md), ['Résumé Le topic orders est en retard.', 'Voyez le détail ici.', 'Premier point.', 'Deuxième point !', 'Troisième ?']);
  assert.deepEqual(phrasesReponse('| a |\n[[chart:g]]\n'), []);
});

test('voixLocale: an installed voice of the language, never one online', () => {
  const v = [
    { name: 'a', localService: false, lang: 'fr-FR' },
    { name: 'b', localService: true, lang: 'en_US' },
    { name: 'c', localService: true, lang: 'fr-CA' },
  ];
  assert.equal(voixLocale(v, 'fr')?.name, 'c');
  assert.equal(voixLocale(v, 'en')?.name, 'b');
  assert.equal(voixLocale(v.slice(0, 1), 'fr'), undefined);
});

test('choixVoix: the voice of the server wins, then an installed one of the browser, else none', () => {
  assert.equal(choixVoix(true, true), 'serveur');
  assert.equal(choixVoix(true, false), 'serveur');
  assert.equal(choixVoix(false, true), 'navigateur');
  assert.equal(choixVoix(false, false), null);
});

test('pourServeur: a sentence of 600 characters or less goes as it is, a longer one is said whole in several', () => {
  assert.deepEqual(pourServeur('Bonjour.'), ['Bonjour.']);
  assert.deepEqual(pourServeur(' '), []);
  const longue = Array.from({ length: 400 }, (_, i) => `mot${i}`).join(' ');
  const morceaux = pourServeur(longue);
  assert.ok(morceaux.length > 1 && morceaux.every((m) => m.length <= 600 && /^mot\d+( mot\d+)*$/.test(m)));
  assert.equal(morceaux.join(' '), longue);
  // At a full stop when there is one, else at a comma; a word longer than the limit is cut where it stands.
  const phrase = `${'a'.repeat(300)}. ${'b'.repeat(200)}, ${'c'.repeat(300)}`;
  assert.deepEqual(pourServeur(phrase), [`${'a'.repeat(300)}.`, `${'b'.repeat(200)}, ${'c'.repeat(300)}`]);
  assert.deepEqual(pourServeur('d'.repeat(1300)).map((m) => m.length), [600, 600, 100]);
});

test('phrasesReponse: the points of a list that end with no mark are one sentence with a short pause after each', () => {
  assert.deepEqual(phrasesReponse('Voici :\n- broker 1 en retard\n- broker 2 à jour\n\nRien d’autre.'), ['Voici : broker 1 en retard ; broker 2 à jour.', 'Rien d’autre.']);
});

test('0.60 k7: a sound cut at its very beginning (AbortError) is not a failure; any other refusal is', async () => {
  const { estPanne } = await import('../src/lib/aide/phrases.ts');
  assert.equal(estPanne({ name: 'AbortError' }), false);
  assert.equal(estPanne(new DOMException('interrupted', 'AbortError')), false);
  assert.equal(estPanne(new DOMException('no gesture', 'NotAllowedError')), true);
  assert.equal(estPanne(new Error('x')), true);
  assert.equal(estPanne(undefined), true);
});

test('phrasesReponse: the dots of a name, of a number, of a mark in quotes do not cut a sentence', () => {
  assert.deepEqual(phrasesReponse('`audit.user-actions.v1` est écrit à 30.1 msg/s. Voir « Que faire ? » : tout y est.'), ['audit.user-actions.v1 est écrit à 30.1 msg/s.', 'Voir Que faire ? : tout y est.']);
});

test('aDire: units, durations, signs and names, as one says them', async () => {
  const { aDire } = await import('../src/lib/aide/phrases.ts');
  const fr = (s: string) => aDire(s, 'fr');
  assert.equal(fr('audit-archiver-consumer lit 1,5 msg/s pour 30,1 produits sur audit.user-actions.v1.'), 'audit-archiver-consumeur lit 1,5 message par seconde pour 30,1 produits sur audit user-actions v1.');
  assert.equal(fr('Son retard est de 5 j 21 h, 34 853 714 messages.'), 'Son retard est de 5 jours 21 heures, 34853714 messages.');
  assert.equal(fr('≈ 16 Kio/s et 2 Tio, 45 s, 1 h 5 min.'), 'environ 16 kilo-octets par seconde et 2 téra-octets, 45 secondes, 1 heure 5 minutes.');
  assert.equal(fr('Ouvertes entre 01:34 et 12:00, 417 k non lus, p0 et p12.'), 'Ouvertes entre 1 heure 34 et 12 heures, 417 mille non lus, partition 0 et partition 12.');
  assert.equal(fr('Les consumer groups, les brokers et leur leader.'), 'Les consumeur groups, les brokeurs et leur lideur.');
  assert.equal(fr('Un cadre rouge : il est en retard.'), 'Un cadre rouge : il est en retard.');
  assert.equal(fr('Les 5 se sont ouvertes, 3 sont prises.'), 'Les 5 se sont ouvertes, 3 sont prises.');
  assert.equal(fr('3 × ses voisins · kafka-prod-par1 → broker 3'), '3 fois ses voisins, kafka-prod-par1 brokeur 3');
  const en = (s: string) => aDire(s, 'en');
  assert.equal(en('It reads 1.5 msg/s of 2 KiB each, 5 d 21 h behind: 34,853,714 messages.'), 'It reads 1.5 messages per second of 2 kilobytes each, 5 days 21 hours behind: 34,853,714 messages.');
  assert.equal(en('Opened at 01:34, a dot inside: like the brokers.'), 'Opened at 01:34, a dot inside: like the brokers.');
});

const colle = (l: { texte: string }[]) => l.map((x) => x.texte).join(' ');

test('morceaux: a text that fits is not cut', () => {
  const l = [{ ligne: 0, texte: 'Un texte court.' }, { ligne: 1, texte: 'Un autre.' }];
  assert.deepEqual(morceaux(l, 'fr'), l);
});

test('morceaux: the first sound is cut at the last end of sentence within 70 characters', () => {
  const t = 'Ce topic reçoit peu de messages. Il est lu par trois groupes, dont un en retard sur plusieurs partitions du cluster.';
  const m = morceaux([{ ligne: 3, texte: t }], 'fr');
  assert.equal(m[0].texte, 'Ce topic reçoit peu de messages.');
  assert.ok(m.every((x) => x.ligne === 3));
  assert.equal(colle(m), t);
});

test('morceaux: else at the last comma, the mark stays at the end of its piece', () => {
  const t = 'Ce broker porte la plupart des leaders, ce qui explique son processeur chargé depuis une heure environ sur le banc.';
  const m = morceaux([{ ligne: 0, texte: t }], 'fr');
  assert.equal(m[0].texte, 'Ce broker porte la plupart des leaders,');
  assert.equal(colle(m), t);
});

test('morceaux: no mark before the limit, the first mark of the next half comes', () => {
  const t = 'Ce consumer group lit tous les topics de la production sans jamais prendre de retard notable, mais son débit baisse.';
  const m = morceaux([{ ligne: 0, texte: t }], 'fr');
  assert.equal(m[0].texte, 'Ce consumer group lit tous les topics de la production sans jamais prendre de retard notable,');
  assert.equal(colle(m), t);
});

test('morceaux: at a word of liaison when the rest is long and has no mark', () => {
  const t = 'Ce groupe lit tous les topics de la production sans retard et il le fait depuis hier soir sans la moindre interruption ni la moindre alerte sur le banc';
  const m = morceaux([{ ligne: 0, texte: t }], 'fr');
  assert.equal(m[0].texte, 'Ce groupe lit tous les topics de la production sans retard');
  assert.equal(colle(m), t);
});

test('morceaux: lengths follow the rank in the reading (70, 110, then 170)', () => {
  const phrase = 'Une phrase de quelques mots pour remplir, une autre phrase de quelques mots pour remplir, encore une pour la route de ce test.';
  const m = morceaux(Array.from({ length: 4 }, () => ({ ligne: 0, texte: phrase })), 'fr');
  assert.ok(m[0].texte.length <= 70);
  assert.ok(m.every((x, i) => x.texte.length <= (i === 0 ? 70 : i === 1 ? 110 : 170) * 1.5));
  assert.ok(m.every((x) => x.texte === x.texte.trim() && x.texte.length > 0));
  assert.equal(colle(m), Array(4).fill(phrase).join(' '));
});

test('morceaux: English, and a text with nothing to cut at stays whole', () => {
  const t = 'This broker carries most of the leaders and that explains its busy processor over the last hour on the bench today, without any alert at all';
  const m = morceaux([{ ligne: 0, texte: t }], 'en');
  assert.equal(m[0].texte, 'This broker carries most of the leaders');
  assert.equal(colle(m), t);
  const sans = 'Motsansespacenicoupureetquidepassesoixantedixcaracteresdelongueurpourlesoucisdutest';
  assert.deepEqual(morceaux([{ ligne: 0, texte: sans }], 'en'), [{ ligne: 0, texte: sans }]);
});

test('morceaux: a number in words is never cut, nor a French text at an English word', () => {
  const t = 'Le consumer group des paiements garde un retard de quatre-vingt et un messages quand on lit la partition trente et une du topic des commandes de la nuit dernière';
  assert.deepEqual(morceaux([{ ligne: 0, texte: t }], 'fr'), [{ ligne: 0, texte: t }]);
  const cent = 'Ce broker porte à lui seul environ quatre-vingt-treize pour cent des messages écrits par les producteurs du cluster de production pendant la nuit dernière';
  assert.deepEqual(morceaux([{ ligne: 0, texte: cent }], 'fr'), [{ ligne: 0, texte: cent }]);
});
