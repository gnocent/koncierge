// The verdict and the figures at the head of the Schemas screen, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { SchemaPage, SchemaSubject } from '../src/lib/api/ecosystem.ts';
import type { SchemaDiffOut, SchemaRow, SchemaUsage } from '../src/lib/api/schemas.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { listTop, subjectTop } = await import('../src/pages/schemas/top.ts');
const { fr, en } = await import('../src/lib/i18n/schemaView.ts');
const { besideShut } = await import('../src/pages/schemas/todo.ts');
type t = typeof import('../src/lib/i18n').t;
type tn = typeof import('../src/lib/i18n').tn;

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const DAY = 86_400_000;
const NOW = 100 * DAY + 13 * 3_600_000;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const said = (r: { verdict: { niveau: string; nom: string; texte: string } }) => [r.verdict.niveau, r.verdict.nom, r.verdict.texte].map(plain);
const tiles = (r: { items: { valeur: string; libelle: string; niveau?: string }[] }) => r.items.map((i) => [plain(i.valeur), plain(i.libelle), i.niveau ?? '']);

const summary = { versions: 40, inherited: 15, no_control: 0, changed: 4, unsigned: 1, registered: 0, new: 0, broken: 1, unjudged: 0, topic_absent: 1 };
const page = (more: object = {}, sm: object = {}) => ({ total: 18, listed: 18, offset: 0, items: [], global_level: 'BACKWARD', mode: 'READWRITE', changed_since: NOW - 7 * DAY, summary: { ...summary, ...sm }, ...more }) as SchemaPage;
const list = (p: SchemaPage) => listTop({ page: p, now: NOW, words });

test('the list: what does not read wins, then what changed, then nothing', () => {
  assert.deepEqual(said(list(page())), ['bad', '1 version à reprendre', 'sur 4 changées en 7 j']);
  assert.equal(list(page()).verdict.bulle, '1 sans auteur');
  assert.deepEqual(said(list(page({}, { broken: 0 }))), ['ok', '4 sujets changés', 'en 7 j, tous relisibles']);
  assert.deepEqual(said(list(page({}, { broken: undefined }))), ['mute', '4 sujets changés', 'en 7 j']);
  assert.deepEqual(said(list(page({ changed_since: NOW - DAY }, { broken: 0, changed: 0 }))), ['ok', 'Aucun changement', 'en 24 h']);
  assert.deepEqual(said(list(page({ stale_since: NOW - 47 * 60_000, stale_reason: 'unreachable' }))), ['bad', 'Registre injoignable', 'depuis 12:13, il ne répond pas']);
});

test('the list: four figures, amber for a topic absent and a mode that is not READWRITE, a dash for what is not known', () => {
  assert.deepEqual(tiles(list(page())), [['18', 'sujets, 40 versions', ''], ['BACKWARD', 'niveau global, 15 en héritent', ''], ['1', 'sans topic', 'warn'], ['READWRITE', 'mode du registre', '']]);
  const bare = list(page({ mode: undefined }, { topic_absent: undefined }));
  assert.deepEqual(tiles(bare).slice(2), [['–', 'sans topic', ''], ['–', 'mode du registre', '']]);
  assert.equal(list(page({ mode: 'READONLY' })).items[3].niveau, 'warn');
});

const field = (path: string) => ({ path, type: 'string', nullable: false });
const row = (state: SchemaRow['state'], path: string, why?: string[]): SchemaRow => ({ state, old: field(path), new: field(path), why });
const subject = (effective: string, more: object = {}) => ({ subject: 'orders-value', type: 'AVRO', versions: [4, 5], version: 5, id: 3, level: { global: effective, effective }, ...more }) as SchemaSubject;
const diff = (backward: boolean, forward: boolean, more: object = {}) => ({ subject: 'orders-value', from: 4, to: 5, type: 'AVRO', comparable: true, judged: true, verdict: { backward, forward }, fields: [row('same', 'a'), row('added', 'b', ['backward:field_without_default']), row('removed', 'c', ['forward:field_without_default']), row('changed', 'd')], ...more }) as SchemaDiffOut;
const one = (s: SchemaSubject, d?: SchemaDiffOut, more: object = {}) => subjectTop({ subject: s, diff: d, now: NOW, words, ...more });

test('a subject: red only for the direction its level asks', () => {
  assert.deepEqual(said(one(subject('BACKWARD'), diff(false, true, { general: ['backward:name_differs'] }))), ['bad', 'v5 ne relit pas v4', '1 champ en cause et 1 cause générale']);
  assert.deepEqual(said(one(subject('NONE'), diff(false, true))).slice(0, 2), ['bad', 'v5 ne relit pas v4']);
  assert.deepEqual(said(one(subject('FULL_TRANSITIVE'), diff(true, false))), ['bad', 'v4 ne relit pas v5', '1 champ en cause']);
  assert.deepEqual(said(one(subject('BACKWARD'), diff(true, false))), ['ok', 'v5 relit v4', 'les consumer groups d’abord']);
  assert.deepEqual(said(one(subject('FORWARD'), diff(false, true))), ['ok', 'v4 relit v5', 'les producteurs d’abord']);
  assert.deepEqual(said(one(subject('BACKWARD'), diff(true, true))), ['ok', 'v5 relit v4', 'dans les deux sens']);
});

test('a subject that is not judged, and a schema tried against it', () => {
  assert.deepEqual(said(one(subject('BACKWARD', { type: 'JSON' }), diff(true, true, { type: 'JSON', judged: false, verdict: undefined }))), ['mute', '3 changements, le registre en juge', 'JSON, pas jugé champ par champ']);
  // The tile says « JSON »; its bubble says the whole name.
  const json = one(subject('BACKWARD', { type: 'JSON' })).items[3];
  assert.deepEqual([json.valeur, json.bulle], ['JSON', 'JSON Schema']);
  assert.equal(one(subject('BACKWARD'), diff(true, true, { comparable: false, reason: 'format' })).verdict.nom, 'Pas comparable champ par champ');
  assert.equal(one(subject('BACKWARD', { versions: [1] })).verdict.nom, 'Une seule version');
  const tried = one(subject('BACKWARD'), undefined, { draft: { compatible: false, diff: diff(false, true, { to: 0 }) } });
  assert.deepEqual(said(tried), ['bad', 'Le registre refuserait', 'votre schéma, face à v5']);
  assert.deepEqual(tiles(tried)[3], ['Avro', 'comme v5', '']);
});

test('a subject: the changes, the level, who reads and the format', () => {
  const usage = { topics: [{ name: 'orders', readers: [{ group: 'a' }, { group: 'b' }] }] } as unknown as SchemaUsage;
  assert.deepEqual(tiles(one(subject('BACKWARD'), diff(true, true), { usage })), [['3 changements', '1 entre, 1 sort, 1 change', ''], ['BACKWARD', 'niveau, hérité du global', ''], ['2 consumer groups', 'lisent ce topic', ''], ['Avro', 'id 3', '']]);
  const absent = one(subject('NONE'), undefined, { usage: { topics: [], no_topic: 'topic_absent' } });
  assert.deepEqual(tiles(absent).slice(0, 3), [['–', 'entre les deux versions', ''], ['NONE', 'niveau, hérité du global', 'warn'], ['Sans topic', 'personne ne lit', 'warn']]);
  assert.deepEqual(tiles(one(subject('NONE'), undefined, { usage: { topics: [], no_topic: 'record_name' } }))[2], ['Topic inconnu', 'topic pas connu par le nom', '']);
  assert.equal(one(subject('NONE')).items[2].valeur, '–');
});

test('the two catalogues say the same things with the same places', () => {
  const places = (s: string) => [...s.matchAll(/\{\w+\}/g)].map((m) => m[0]).sort();
  for (const [key, text] of Object.entries(fr)) assert.deepEqual(places((en as Record<string, string>)[key]), places(text), key);
});

test('the list: counts of changes that were not read are not "no change"', () => {
  const v = list(page({}, { changed: undefined, broken: undefined, unsigned: undefined, registered: undefined })).verdict;
  assert.equal(v.niveau, 'mute');
  assert.equal(v.nom, 'Pas encore lu');
});

test('under a registry that takes no write, « Nothing » is not said after it', () => {
  const words = { t: ((k: string) => k) as t, tn: ((k: string) => k) as tn };
  assert.deepEqual(besideShut([{ text: 'sch.todo.nothing' }], true, words), []);
  assert.deepEqual(besideShut([{ text: 'sch.todo.nothing' }], false, words), [{ text: 'sch.todo.nothing' }]);
  assert.deepEqual(besideShut([{ text: 'keep' }], true, words), [{ text: 'keep' }]);
});
