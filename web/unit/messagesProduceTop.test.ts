// The verdict, the figures and the causes of the writing of messages: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline, closedTop, causesOf, valuesOf, rereadIn, leftToRead, readWhole } = await import('../src/pages/messages/produce/top.ts');
const { fr } = await import('../src/lib/i18n/messagesProduce.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

type Input = Parameters<typeof topline>[0];
const input = (more: Partial<Input> = {}): Input => ({
  step: 'draft', touched: true, refusals: [0], schema: { subject: 's-value', version: 3 }, fields: 8, checked: true, stopped: '',
  aimed: [10], total: 12, place: () => ({ broker: 11, rack: 'b' }), readers: 2, bytes: 143, encoded: true, max: 1_048_576, words, ...more,
});

test('one message conforming: its partition, its readers, its bytes', () => {
  const { verdict, items } = topline(input());
  assert.deepEqual([verdict.niveau, verdict.nom], ['ok', 'Message conforme']);
  assert.deepEqual(items.map((i) => i.valeur), ['p10', '2', '143 o']);
  assert.equal(items[0].libelle, 'broker 11, rack b');
});

test('refused, then one of three, then nothing typed', () => {
  assert.equal(topline(input({ refusals: [3] })).verdict.nom, '3 champs refusés');
  const three = topline(input({ refusals: [0, 3, 0], aimed: [1, 10, 2] }));
  assert.equal(three.verdict.nom, '1 message refusé sur 3');
  assert.equal(three.items[0].valeur, 'p1, p10 et p2');
  const blank = topline(input({ touched: false, checked: false, aimed: [null], readers: null }));
  assert.equal(blank.verdict.nom, 'Message à écrire');
  assert.deepEqual(blank.items.map((i) => i.valeur), ['–', '–', '8 champs']);
});

test('each refused field under its line, the gesture apart', () => {
  const fields = [{ path: 'currency', code: 'value' as const, expected: '"EUR", "GBP"', detail: '' }, { path: 'lines[1].sku', code: 'missing' as const, detail: '' }];
  const got = causesOf([{ code: 'encode_failed', part: 'value', fields }, { code: 'too_large' }], ['currency'], 1, (n) => n.code, words);
  assert.deepEqual(Object.keys(got.causes[0]), ['currency', '']);
  assert.match(got.causes[0].currency, /EUR, GBP/);
  assert.match(got.causes[0][''], /^lines\[1\]\.sku : /);
  assert.deepEqual(got.rest, ['too_large']);
  assert.deepEqual(valuesOf('int'), []);
});

test('after a write the positions are read at 5, 15, 30 and 60 s, until all have read or nobody looks', () => {
  assert.deepEqual([0, 1, 2, 3, 4].map((n) => rereadIn(n, false, true)), [5000, 10000, 15000, 30000, null]);
  assert.equal(rereadIn(0, true, true), null);
  assert.equal(rereadIn(1, false, false), null);
});

test('a page that is hidden keeps the reading left to make, until all have read or the last one is made', () => {
  assert.deepEqual([0, 3, 4].map((n) => leftToRead(n, false)), [1, 4, null]);
  assert.equal(leftToRead(1, true), null);
});

test('read only past every message written', () => {
  const log = { partitions: [{ partition: 1, groups: [{ group: 'a', offset: 8 }] }] } as Parameters<typeof readWhole>[0];
  assert.equal(readWhole(log, 'a', [{ partition: 1, offset: 7 }]), true);
  assert.equal(readWhole(log, 'a', [{ partition: 1, offset: 7 }, { partition: 1, offset: 8 }]), false);
  assert.equal(readWhole(log, 'b', [{ partition: 1, offset: 0 }]), false);
});

test('consumer groups that did not answer are never none, and an empty message is named', () => {
  const some = topline(input({ readersMissing: true })).items[1];
  assert.deepEqual([some.valeur, some.libelle], ['≥ 2', 'des consumer groups n’ont pas répondu']);
  assert.equal(topline(input({ readersMissing: true, readers: 0 })).items[1].valeur, '–');
  assert.equal(topline(input({ refusals: [0, 0], aimed: [1, 1], checked: false, empty: 2 })).verdict.texte, 'Message 2 vide');
  const got = causesOf([{ code: 'encode_failed', part: 'value', index: 1, fields: [{ path: 'id', code: 'missing' as const, detail: '' }] }], (i) => (i === 1 ? null : ['id']), 2, (n) => n.code, words);
  assert.deepEqual(Object.keys(got.causes[1]), ['value']);
});

test('a silent registry judges nothing: the verdict is grey', () => {
  const { verdict } = topline(input({ mute: 'why' }));
  assert.deepEqual([verdict.niveau, verdict.nom, verdict.texte], ['mute', 'Registre de schémas muet', 'why']);
});

test('past the partitions asked, the consumer groups counted are a floor', () => {
  const closed = (readers: number) => closedTop({ why: 'role', partitions: 150, readers, readersMissing: false, readersCapped: 100, rate: 1, words }).items[1];
  assert.deepEqual([closed(2).valeur, closed(2).libelle], ['≥ 2', 'comptés sur les 100 premières partitions']);
  assert.equal(closed(0).valeur, '–');
  assert.equal(topline(input({ readersCapped: 100 })).items[1].valeur, '≥ 2');
});

test('producing closed: red verdict by reason, and a figure that is not read is a dash, never 0', () => {
  const shut = closedTop({ why: 'setting', partitions: 12, readers: 2, readersMissing: false, rate: 40, words });
  assert.deepEqual([shut.verdict.niveau, shut.verdict.nom, shut.verdict.texte], ['bad', 'Production fermée', 'sur ce cluster, pour tous les rôles']);
  assert.deepEqual(shut.items.map((i) => i.valeur), ['12', '2', '40 msg/s']);
  const unread = closedTop({ why: 'role', partitions: null, readers: null, readersMissing: false, rate: undefined, words });
  assert.equal(unread.verdict.texte, 'pour votre rôle sur ce cluster');
  assert.deepEqual(unread.items.map((i) => [i.valeur, i.libelle]), [['–', 'partitions non lues'], ['–', 'lecteurs non mesurés'], ['–', 'débit non mesuré']]);
  assert.equal(closedTop({ why: 'role', partitions: 1, readers: 0, readersMissing: true, rate: 0, words }).items[1].valeur, '–');
});
