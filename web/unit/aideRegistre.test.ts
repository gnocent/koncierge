import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { ecrans } from '../src/lib/tree/index.ts';
import { etapesDe, explicationDe, type Explication, type Textes } from '../src/lib/aide/registre.ts';

const dir = new URL('../src/lib/aide/', import.meta.url);
const files = readdirSync(dir).filter((f) => f.endsWith('.json'));
const liste = files.map((f) => ({ f, e: JSON.parse(readFileSync(new URL(f, dir), 'utf8')) as Explication }));
const words = (x: Textes) => [x.quoi, x.regarder, x.ensuite ?? ''].join(' ').split(/\s+/).filter(Boolean).length;

test('there is at least one explanation', () => assert.ok(liste.length > 0));

for (const { f, e } of liste) {
  test(`${f}: the shape`, () => {
    assert.equal(e.id + '.json', f);
    assert.ok(ecrans.some((x) => x.id === e.ecran), `unknown screen ${e.ecran}`);
    assert.ok(e.essai, 'essai is empty');
    const anchors = e.zones.map((z) => z.ancre);
    assert.equal(new Set(anchors).size, anchors.length, 'duplicate anchor');
    for (const z of e.zones) {
      if (z.objet) assert.ok(['topic', 'broker', 'rack', 'cluster', 'consumer group', 'family'].includes(z.objet), z.objet);
    }
  });
  test(`${f}: the texts`, () => {
    for (const z of e.zones) {
      for (const lang of ['fr', 'en'] as const) {
        const x = z[lang];
        assert.ok(x?.titre && x.quoi && x.regarder, `${z.ancre} ${lang} incomplete`);
        assert.ok(words(x) <= 25, `${z.ancre} ${lang}: ${words(x)} words`);
        for (const s of [x.titre, x.quoi, x.regarder, x.ensuite ?? '']) {
          assert.doesNotMatch(s, /[0-9]/, `${z.ancre} ${lang}: digit in "${s}"`);
          if (lang === 'fr') assert.doesNotMatch(s, /“|”/, `${z.ancre}: English quotes in French`);
          else assert.doesNotMatch(s, /«|»/, `${z.ancre}: French quotes in English`);
        }
      }
    }
  });
}

test('explicationDe: the most precise wins, none when no condition is met', () => {
  const mk = (id: string, quand: Explication['quand']): Explication => ({ id, ecran: 'flux', quand, essai: '/', zones: [] });
  const l = [mk('a', {}), mk('b', { view: 'path' })];
  const q = (s: string) => new URLSearchParams(s);
  assert.equal(explicationDe(l, 'flux', q('view=path'))?.id, 'b');
  assert.equal(explicationDe(l, 'flux', q('view=x'))?.id, 'a');
  assert.equal(explicationDe([mk('b', { view: 'path' })], 'flux', q('')), undefined);
  assert.equal(explicationDe(l, 'autre', q('')), undefined);
});

test('etapesDe: steps in the language, in the order of the zones', () => {
  const flux = liste.find((x) => x.e.id === 'flux')!.e;
  const fr = etapesDe(flux, 'fr');
  assert.equal(fr.length, flux.zones.length);
  assert.equal(fr[0].titre, 'Le résumé');
  assert.equal(etapesDe(flux, 'en')[0].titre, 'The summary');
  assert.equal(fr[3].objet, 'consumer group');
  assert.equal(fr[3].ensuite, 'Cliquez le plus en retard.');
});

test('0.60 k7: the first zone is waited for 6 s unless the screen has drawn something else than its frame; the tour waits for its drawing too', async () => {
  const { delaiAttente } = await import('../src/lib/aide/registre.ts');
  const base = { premiere: true, ancre: 'resume', visite: false };
  assert.equal(delaiAttente({ ...base, dessinees: [] }), 6000);
  // The column, the menus and the date are there while the screen loads: they prove nothing.
  assert.equal(delaiAttente({ ...base, dessinees: ['colonne', 'menus', 'date'] }), 6000);
  assert.equal(delaiAttente({ ...base, dessinees: ['colonne', 'brokers'] }), 1500);
  assert.equal(delaiAttente({ ...base, premiere: false, dessinees: [] }), 1500);
  assert.equal(delaiAttente({ premiere: false, ancre: 'dessin', visite: true, dessinees: ['menus'] }), 6000);
  assert.equal(delaiAttente({ premiere: false, ancre: 'ecrit', visite: true, dessinees: ['menus'] }), 6000);
  assert.equal(delaiAttente({ premiere: false, ancre: 'colonne', visite: true, dessinees: ['menus'] }), 1500);
  assert.equal(delaiAttente({ premiere: false, ancre: 'ecrit', visite: false, dessinees: ['menus'] }), 1500);
});

test('only the frame is drawn: the drawing is not there yet', async () => {
  const { dessine } = await import('../src/lib/aide/registre.ts');
  assert.equal(dessine(['menus', 'date', 'colonne']), false);
  assert.equal(dessine([]), false);
  assert.equal(dessine(['colonne', 'resume']), true);
});
