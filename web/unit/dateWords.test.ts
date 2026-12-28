// A date inside a sentence takes its words, whichever function wrote it (lib/dateWords.ts).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { dateWords } from '../src/lib/dateWords.ts';

/** The sentence filled as `t` fills it, for each way a day and its hour are written. */
const filled = (text: string, vars: Record<string, string>, lang: 'fr' | 'en' = 'fr') => dateWords(Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, v), text), vars, lang);

test('« à », « de » and « jusqu’à » before a day', () => {
  for (const time of ['25/12 03:00', 'le 25/12 à 03:00']) {
    assert.equal(filled('Lu à {time} : la dernière lecture a échoué', { time }), 'Lu le 25/12 à 03:00 : la dernière lecture a échoué');
    assert.equal(filled('À {time}, ce qui change', { time }), 'Le 25/12 à 03:00, ce qui change');
    assert.equal(filled('Lecture de {time}. La suivante a échoué', { time }), 'Lecture du 25/12 à 03:00. La suivante a échoué');
    assert.equal(filled('au moins jusqu’à {time}.', { time }), 'au moins jusqu’au 25/12 à 03:00.');
    assert.equal(filled('en pause depuis {time}, sans reprise', { time }), 'en pause depuis le 25/12 à 03:00, sans reprise');
    assert.equal(filled('fini vers {time}', { time }), 'fini vers le 25/12 à 03:00');
    assert.equal(filled('à 07:12, comparé à {time}.', { time }), 'à 07:12, comparé au 25/12 à 03:00.');
  }
  assert.equal(filled('Lu à {time}', { time: '25/12/2026 03:00:12' }), 'Lu le 25/12/2026 à 03:00:12');
  assert.equal(filled('plus mesuré depuis {at}', { at: '14/12' }), 'plus mesuré depuis le 14/12');
});

test('two dates, on another day or on two', () => {
  const [a, b] = ['25/12 22:00', '26/12 01:00'];
  assert.equal(filled('De {from} à {to}. Plus haut point', { from: a, to: b }), 'Du 25/12 à 22:00 au 26/12 à 01:00. Plus haut point');
  assert.equal(filled('de {from} à {to}', { from: '22:00', to: b }), 'de 22:00 au 26/12 à 01:00');
  assert.equal(filled('arrêté de {from} à {to}', { from: a, to: '01:00' }), 'arrêté de 22:00 le 25/12 à 01:00');
  // Without « de », as beside a name.
  assert.equal(filled('{n} messages lus · {from} à {to}', { n: '12', from: '26/12/2026 08:20', to: '26/12/2026 08:41' }), '12 messages lus · le 26/12/2026 de 08:20 à 08:41');
  assert.equal(filled('{from} à {to}', { from: a, to: b }), 'du 25/12 à 22:00 au 26/12 à 01:00');
  // The same day is said once.
  assert.equal(filled('De {from} à {to}.', { from: '25/12 06:54', to: '25/12 07:25' }), 'Le 25/12 de 06:54 à 07:25.');
  assert.equal(filled('fin, entre {from} et {to}', { from: '27/12 05:36', to: '27/12 14:16' }), 'fin, le 27/12 entre 05:36 et 14:16');
  assert.equal(filled('fin, entre {from} et {to}', { from: a, to: b }), 'fin, entre le 25/12 à 22:00 et le 26/12 à 01:00');
  assert.equal(filled('fin, entre {from} et {to}', { from: '22:00', to: b }), 'fin, entre 22:00 et le 26/12 à 01:00');
  assert.equal(filled('finirait au plus tôt à {soon} au lieu de {now}.', { soon: a, now: b }), 'finirait au plus tôt le 25/12 à 22:00 au lieu du 26/12 à 01:00.');
});

test('in English, « at » is said once', () => {
  assert.equal(filled('Read at {time}', { time: '25/12 03:00' }, 'en'), 'Read on 25/12 at 03:00');
  assert.equal(filled('At {time}, what changes', { time: '25/12 at 03:00' }, 'en'), 'On 25/12 at 03:00, what changes');
  assert.equal(filled('paused since {time}', { time: '25/12 at 03:00' }, 'en'), 'paused since 25/12 at 03:00');
});

test('what is not a date stays as it is', () => {
  for (const [text, vars] of [
    ['Lu à {time}', { time: '03:00' }],
    ['de {from} à {to}', { from: '22:00', to: '23:10' }],
    ['Demandée le {date}', { date: '25/12/2026 03:00' }],
    ['fini {when}', { when: 'le 25/12 à 03:00' }],
    ['{n} partitions à {text}', { n: '3', text: 'jour' }],
    // The text of a person is not rewritten: no date was given to the sentence.
    ['« {text} »', { text: 'reprise à 25/12 03:00' }],
  ] as [string, Record<string, string>][]) assert.equal(filled(text, vars), Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, v), text));
});
