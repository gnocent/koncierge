// A counted noun needs its two forms, `key.one` and `key.other`, read by `tn()`: a single text writes « 1 topics » (v0.59). The
// keys already at fault are frozen in i18nPlurals.list.ts, which may only shrink. `npm run test:unit`.
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';
import { test } from 'node:test';
import { calledWithZero, neverZero, uncounted } from './i18nPlurals.list.ts';

const dir = new URL('../src/lib/i18n/', import.meta.url);
const catalogues: [string, Record<string, string>][] = [];
for (const file of readdirSync(dir).sort()) {
  catalogues.push([file.replace(/\.ts$/, ''), (await import(new URL(file, dir).href)).fr]);
}

// The nouns the catalogues count, in the plural. The adjectives are here too: « {n} autres » is as wrong at 1.
const NOUNS = `ACL adresses agents alertes annotations annulations applications arrêts autres blocs brokers caractères champs
  changements clés clusters cœurs colonnes commits comptes connecteurs conseils constats consumer\\sgroups
  contrôles contrôleurs copies couples courbes débits défauts demandes départs dernières derniers disques
  droits échanges échéances échecs éléments en-têtes enregistrements entrées envois épisodes époques équipes
  erreurs essais événements familles fiches filtres goroutines graphiques groupes heures identifiants instances
  itérations jours leaders lecteurs liens lignes lots machines membres messages mesures minutes modèles
  mouvements noms nouveaux nouvelles objets octets offsets ouvertures paquets partitions personnes photos
  plages plugins points positions premières premiers principaux problèmes producteurs quotas racks rappels
  réassignations redémarrages rééquilibrages réglages règles rejeux relevés repères répertoires réplicas
  reprises ressources résultats retraits schémas secondes sections semaines séries sources sous-réseaux
  sous-topologies stores suiveurs sujets systèmes tâches threads throttles topics totaux travaux unités valeurs
  validations versions votants workers`.split(/\s+/);
const COUNTED = new RegExp(`\\{\\w+\\}\\s+(?:${NOUNS.join('|')})(?![\\p{L}-])`, 'u');
const ARTICLE = /^(?:Un|Une)\s/;

// Both directions at once: a key at fault that the list does not name, a name of the list that no key at fault answers to.
function compare(list: Record<string, string[]>, atFault: (key: string, text: string) => boolean, todo: string): string[] {
  const out: string[] = [];
  const left = new Set(Object.entries(list).flatMap(([name, keys]) => keys.map((k) => `${name} ${k}`)));
  for (const [name, catalogue] of catalogues) {
    for (const [key, text] of Object.entries(catalogue)) {
      if (atFault(key, text) && !left.delete(`${name} ${key}`)) out.push(`${name}.ts ${key} « ${text} » : ${todo}`);
    }
  }
  for (const entry of left) out.push(`${entry} : plus en faute, retirer la clé de la liste dans unit/i18nPlurals.list.ts.`);
  return out;
}

test('a counted noun has its .one and .other forms', () => {
  const found = compare(
    uncounted,
    (key, text) => !/\.(one|other)$/.test(key) && COUNTED.test(text),
    'écrire la clé en .one et .other et l’appeler par tn() ; ne pas l’ajouter à la liste figée.',
  );
  assert.equal(found.length, 0, `\n${found.join('\n')}\n`);
});

// French takes `.one` at 0: « Un topic » would be said of no topic at all.
test('a .one that says « Un » without {n} is never called with 0', () => {
  const listed = { ...neverZero };
  for (const [name, keys] of Object.entries(calledWithZero)) listed[name] = [...(listed[name] ?? []), ...keys];
  const found = compare(
    listed,
    (key, text) => key.endsWith('.one') && ARTICLE.test(text) && !text.includes('{n}'),
    'écrire {n} à la place de « Un » ou « Une », ou, si l’appel exclut 0, ajouter la clé à neverZero.',
  );
  assert.equal(found.length, 0, `\n${found.join('\n')}\n`);
});
