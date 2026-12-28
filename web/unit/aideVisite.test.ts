import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { etapesVisite, type Pas } from '../src/lib/aide/visiteEtapes.ts';

const pas = JSON.parse(readFileSync(new URL('../src/lib/aide/visite/pas.json', import.meta.url), 'utf8')) as Pas[];

test('the tour has seven steps under six numbers', () => {
  assert.equal(pas.length, 7);
  const rangs = pas.map((p, i) => p.rang ?? (i < 5 ? i + 1 : i));
  assert.equal(new Set(rangs).size, 6);
  assert.equal(Math.max(...rangs), 6);
});

for (const lang of ['fr', 'en'] as const) {
  test(`${lang}: 25 words at most a step, no digit, every text there`, () => {
    for (const e of etapesVisite(pas, lang)) {
      assert.ok(e.titre, `${e.ancre}: no title`);
      assert.ok(e.quoi || e.regarder || e.ensuite, `${e.ancre}: nothing to say`);
      const text = [e.quoi, e.regarder, e.ensuite ?? ''].join(' ');
      assert.ok(text.split(/\s+/).filter(Boolean).length <= 25, `${e.ancre}: too long`);
      assert.doesNotMatch(text + e.titre, /[0-9]/, `${e.ancre}: a digit`);
    }
  });
}

test('the steps that are done by a click are those that say so', () => {
  const e = etapesVisite(pas, 'fr');
  assert.deepEqual(e.map((x) => !!x.clic), [false, false, true, false, true, false, false]);
});

test('a family is clicked with its own sentence, a topic with the first one', () => {
  for (const lang of ['fr', 'en'] as const) {
    const topic = etapesVisite(pas, lang);
    const family = etapesVisite(pas, lang, 'family');
    const clicks = pas.map((p, i) => (p.clic ? i : -1)).filter((i) => i >= 0);
    assert.equal(clicks.length, 2);
    for (const i of clicks) {
      assert.ok(pas[i][lang].ensuiteFamille, `${lang} ${i}: no sentence for a family`);
      assert.notEqual(family[i].ensuite, topic[i].ensuite);
      assert.doesNotMatch(family[i].ensuite ?? '', /[0-9]|topic/i);
      assert.ok((family[i].ensuite ?? '').split(/\s+/).length <= 25);
    }
    pas.forEach((_, i) => !clicks.includes(i) && assert.deepEqual(family[i], topic[i]));
  }
});

test('the states only go forward', () => {
  const order = { libre: 0, choisi: 1, filtre: 2 };
  pas.forEach((p, i) => i && assert.ok(order[p.etat] >= order[pas[i - 1].etat]));
});

test('0.60 k7: the end of the tour takes off only what the tour added', async () => {
  const { clesAjoutees } = await import('../src/lib/aide/visiteEtapes.ts');
  assert.deepEqual(clesAjoutees([], ['lu', 'topic']), ['lu', 'topic']);
  assert.deepEqual(clesAjoutees(['lu'], ['lu', 'topic']), ['topic']);
  assert.deepEqual(clesAjoutees(['lu'], ['lu']), []);
  assert.deepEqual(clesAjoutees([], ['view', 'tab']), []);
});
