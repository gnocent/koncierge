import { test } from 'node:test';
import assert from 'node:assert/strict';
import { etapesGuide, ligneDe } from '../src/lib/aide/guide.ts';
import type { Explication } from '../src/lib/aide/registre.ts';

const tx = (t: string) => ({ titre: t, quoi: `${t} quoi`, regarder: `${t} regarder` });
const flux: Explication = {
  id: 'flux',
  ecran: 'flux',
  quand: {},
  essai: '/',
  zones: [
    { ancre: 'resume', fr: tx('Résumé'), en: tx('Summary') },
    { ancre: 'brokers', premier: true, fr: { ...tx('Brokers'), ensuite: 'Ouvrez' }, en: tx('Brokers') },
    { ancre: 'colonne', fr: tx('Colonne'), en: tx('Column') },
  ],
};

test('the steps follow the order of the guide, with its object and its sentence', () => {
  const l = etapesGuide({ explanation: 'flux', steps: [{ zone: 'colonne' }, { zone: 'brokers', object: '1', say: ' Le broker 1 porte tout. ' }] }, [flux], 'fr');
  assert.deepEqual(l.map((e) => e.ancre), ['colonne', 'brokers']);
  assert.equal(l[0].phrase, undefined);
  assert.equal(l[1].objet, '1');
  assert.equal(l[1].phrase, 'Le broker 1 porte tout.');
  assert.equal(l[1].premier, true);
  assert.equal(l[1].ensuite, 'Ouvrez');
});

test('the language chooses the texts', () => {
  assert.equal(etapesGuide({ explanation: 'flux', steps: [{ zone: 'resume' }] }, [flux], 'en')[0].titre, 'Summary');
});

test('an unknown zone is left out; an unknown explanation gives nothing', () => {
  assert.deepEqual(etapesGuide({ explanation: 'flux', steps: [{ zone: 'nope' }, { zone: 'resume' }] }, [flux], 'fr').map((e) => e.ancre), ['resume']);
  assert.deepEqual(etapesGuide({ explanation: 'x', steps: [{ zone: 'resume' }] }, [flux], 'fr'), []);
  assert.deepEqual(etapesGuide(undefined, [flux], 'fr'), []);
});

test('the line of a step: its sentence, else its title and what it is', () => {
  assert.equal(ligneDe({ titre: 'A', quoi: 'b', phrase: 'Dit.' }), 'Dit.');
  assert.equal(ligneDe({ titre: 'A', quoi: 'b' }), 'A : b');
});

test('two addresses are one screen when the path and the parameters that make the screen agree', async () => {
  const { memeEcran } = await import('../src/lib/aide/guide.ts');
  assert.equal(memeEcran('/c/demo/topics?tab=list', '/c/demo/topics?tab=list&sort=name'), true);
  assert.equal(memeEcran('/c/demo/topics?tab=topics', '/c/demo/topics?tab=groups'), false);
  assert.equal(memeEcran('/c/demo/flow?view=path', '/c/demo/flow'), false);
  assert.equal(memeEcran('/c/a/flow', '/c/b/flow'), false);
  assert.equal(memeEcran('/c/demo/x?pane=1', '/c/demo/x?pane=1'), true);
});

test('0.60 k7: a guide opens its link whenever the whole address differs (a filter, a topic, a date, a parameter that is not a tab)', async () => {
  const { memeAdresse } = await import('../src/lib/aide/guide.ts');
  assert.equal(memeAdresse('/c/demo/flow?view=path', '/c/demo/flow?view=path'), true);
  assert.equal(memeAdresse('/c/demo/flow?view=path&lu=topic:a', '/c/demo/flow?lu=topic:a&view=path'), true);
  assert.equal(memeAdresse('/c/demo/flow?view=path&lu=topic:a', '/c/demo/flow?view=path'), false);
  assert.equal(memeAdresse('/c/demo/topics?tab=list&q=orders', '/c/demo/topics?tab=list'), false);
  assert.equal(memeAdresse('/c/demo/flow?view=path&at=2026-12-01T10:00', '/c/demo/flow?view=path'), false);
  assert.equal(memeAdresse('/c/demo/flow?view=path&as=x', '/c/demo/flow?view=path'), false);
  assert.equal(memeAdresse('/c/a/flow', '/c/b/flow'), false);
});
