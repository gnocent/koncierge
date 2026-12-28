// The address, the head, the choice and the advice of the Families screen: `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { FamilyFact } from '../src/pages/families/top.ts';
import type { Words } from '../src/pages/topics/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { advice, axisCounts, choose, pillOf, readOf, topline } = await import('../src/pages/families/top.ts');
const { familyParam, readAddress, translate } = await import('../src/pages/families/address.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.replace(/^fboard\./, ''), ...Object.values(vars)].join('|').replace(/\s/g, ' ');
const words: Words = { t: said, tn: (key, n, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };

const fam = (name: string, more: Partial<FamilyFact> = {}): FamilyFact => ({ name, topics: 2, partitions: 6, bytes: 100, rate: 10, read: 10, offline: 0, topic_state: 'ok', teams: 1, ...more });
const late = (name: string, group: string, age_s: number, more: Partial<FamilyFact> = {}) => fam(name, { topic_state: 'late', readers: [{ group, rate: 1, age_s }], ...more });
const head = (families: FamilyFact[], more: object = {}) => topline({ families, groups: 3, grown: 1024, past: false, narrow: false, words, ...more });
const verdict = (...a: Parameters<typeof head>) => { const v = head(...a).verdict; return [v.niveau, v.nom, v.texte]; };
const item = (r: ReturnType<typeof head>, id: string) => r.items.find((i) => i.id === id);

test('the address: its axes, its family, its old forms', () => {
  const q = (s: string) => new URLSearchParams(s);
  assert.deepEqual(readAddress(q('')), { axis: 'size', view: 'draw', lu: null, states: [] });
  assert.deepEqual(readAddress(q('by=lag&as=time&lu=family:web&state=late')), { axis: 'lag', view: 'time', lu: 'web', states: ['late'] });
  assert.equal(readAddress(q('sort=bytes')).view, 'table');
  assert.equal(readAddress(q('lu=topic:a')).lu, null);
  assert.equal(familyParam('web'), 'family:web');
  assert.deepEqual(translate(q('as=map&unit=bytes')), { as: null, unit: null });
  assert.equal(translate(q('as=table&unit=bytes')), null);
  // The growth is the size in time; in the table, the size.
  assert.deepEqual(translate(q('by=growth')), { by: null, as: 'time' });
  assert.deepEqual(translate(q('by=growth&as=table')), { by: null });
});

test('the verdict says who takes the place, and is neutral', () => {
  assert.deepEqual(verdict([fam('web', { bytes: 900, rate: 30 }), fam('b')]), ['mute', 'top.place|web|90 %', 'top.enters.other|2|75 %|2']);
  assert.deepEqual(verdict([fam('web')]), ['mute', 'top.alone|web', 'top.topics.other|2']);
  assert.equal(verdict([fam('web'), fam('b')], { stale: 3600 })[0], 'warn');
  // The bytes are not kept in the past: the partitions say the surface.
  assert.equal(head([fam('web', { bytes: 0, partitions: 30 }), fam('b', { bytes: 0, partitions: 10 })], { past: true }).verdict.nom, 'top.partitions|web|75 %');
});

test('the figures: the gain, the late ones, those without a team', () => {
  const r = head([fam('a', { teams: 0 }), fam('b')]);
  assert.deepEqual(r.items.map((i) => i.id), ['size', 'produced', 'read', 'late', 'orphans']);
  assert.match(item(r, 'size')!.libelle, /^top\.grown\|\+1 /);
  assert.deepEqual([item(r, 'late')!.valeur, item(r, 'late')!.libelle], ['top.none', 'top.late']);
  assert.equal(item(head([fam('a')], { grown: undefined }), 'size')!.libelle, 'top.size');
  assert.equal(item(head([fam('a')], { past: true }), 'size')!.indisponible, true);
});

test('late families: a common cause, a breakdown, or the lag alone', () => {
  const one = [late('a', 'g', 600), late('b', 'g', 600), fam('c', { teams: 0 })];
  assert.equal(item(head(one), 'late')!.libelle, 'top.lateBy|g');
  assert.equal(item(head(one, { narrow: true }), 'orphans'), undefined);
  assert.equal(item(head([late('a', 'g', 600), late('b', 'h', 600), fam('c', { topic_state: 'offline' }), fam('d')]), 'late')!.libelle, 'top.lateOrDown');
  // Under-replicated is amber: not counted.
  assert.equal(item(head([fam('a', { topic_state: 'under_replicated' })]), 'late')!.valeur, 'top.none');
});

test('the counts of the axes', () => {
  const l = [late('a', 'g', 600), fam('b'), fam('c')];
  assert.deepEqual(axisCounts(l, { a: 50, b: 0.5, c: -10 }), { growth: 1, lag: 1 });
});

test('the choice: the address, else down, else the longest behind, else the biggest', () => {
  const l = [fam('big', { bytes: 900 }), late('a', 'g', 600), late('b', 'g', 900)];
  assert.equal(choose(l, 'big', false)!.name, 'big');
  assert.equal(choose(l, 'gone', false)!.name, 'b');
  assert.equal(choose([...l, fam('off', { offline: 1, topic_state: 'offline' })], null, false)!.name, 'off');
  assert.equal(choose([fam('x'), l[0]], null, false)!.name, 'big');
  assert.equal(choose([], null, false), undefined);
});

test('the advice', () => {
  const tell = (families: FamilyFact[], more: { stale?: number; past?: boolean } = {}) => advice({ families, chosen: choose(families, null, false), past: false, words, ...more });
  assert.equal(tell([fam('a')], { past: true }), null);
  assert.equal(tell([fam('a')], { stale: 1 })!.health, true);
  assert.equal(tell([fam('a', { offline: 2 })])!.texte, 'advice.offline.other|2|a');
  assert.equal(tell([late('a', 'g', 600)])!.texte, 'advice.late|a|g|10 min');
  assert.equal(tell([fam('a', { teams: 0 })])!.texte, 'advice.noTeam.one|1');
  assert.equal(tell([fam('a')])!.texte, 'advice.nothing');
});

test('a sum of readings with one not measured is a floor; with none measured, a dash', () => {
  const some = fam('a', { read: 5, read_partial: true, readers: [{ group: 'g', rate: 5 }, { group: 'h' }] });
  const none = fam('b', { read: 0, read_partial: true, readers: [{ group: 'h' }] });
  // A reader beyond the six named ones may be the one that is not measured.
  assert.deepEqual(readOf(fam('d', { read: 5, read_partial: true, readers: [{ group: 'g', rate: 5 }] })), { v: 5, floor: true });
  assert.deepEqual(readOf(some), { v: 5, floor: true });
  assert.deepEqual(readOf(none), { v: null, floor: true });
  assert.deepEqual(readOf(fam('c', { read: 0 })), { v: 0, floor: false });
  assert.match(item(head([some, none]), 'read')!.valeur, /^top\.atLeast\|/);
  assert.equal(item(head([none]), 'read')!.indisponible, true);
});

test('what enters: at least what is measured, a dash with nothing measured; a stopped reader is named as such', () => {
  const produced = (l: FamilyFact[]) => item(head(l), 'produced')!;
  assert.match(produced([fam('a', { rate_partial: true }), fam('b')]).valeur, /^top\.atLeast\|/);
  assert.match(produced([fam('a', { rate: undefined, rate_partial: true }), fam('b')]).valeur, /^top\.atLeast\|/);
  assert.equal(produced([fam('a', { rate: undefined, rate_partial: true })]).indisponible, true);
  const gone = fam('a', { topic_state: 'late', readers: [{ group: 'live', rate: 1, age_s: 0 }, { group: 'gone', age_s: 600, stopped: true }] });
  assert.equal(advice({ families: [gone], chosen: gone, past: false, words })!.texte, 'advice.stopped|a|gone|10 min');
});

test('families whose lag is not measured: no « none late », no advice saying all is well', () => {
  const blind = fam('a', { topic_state: 'unmeasured', read: 0, read_partial: true });
  assert.equal(item(head([blind, fam('b', { read: 0, readers: [] })]), 'read')?.valeur, '–');
  assert.equal(item(head([blind]), 'late')?.indisponible, true);
  assert.equal(item(head([blind, fam('b')]), 'late')?.libelle, 'top.lateBlind.one|1');
  assert.equal(advice({ families: [blind, fam('b')], chosen: fam('b'), past: false, words })?.texte, 'advice.blind.one|1');
});

test('nothing to do is said only when no family is at fault, whichever is chosen or filtered', () => {
  const sound = fam('a');
  const say = (families: FamilyFact[]) => advice({ families, chosen: sound, past: false, words })!.texte;
  assert.equal(say([sound, fam('down', { topic_state: 'offline', offline: 2 })]), 'advice.offline.other|2|down');
  assert.match(say([sound, late('l', 'g', 600)]), /^advice\.late\|l\|g/);
  assert.equal(say([sound, fam('w', { topic_state: 'watch' })]), 'advice.watch|w');
  assert.equal(say([sound, fam('u', { states: { ok: 1, unmeasured: 3 } })]), 'advice.blind.one|1');
});

test('no green while a family is to watch or a topic is not measured', () => {
  const pill = (families: FamilyFact[]) => { const p = pillOf(families, undefined, words); return [p.niveau, p.texte]; };
  assert.deepEqual(pill([fam('a'), fam('b', { topic_state: 'under_replicated' })]), ['warn', 'pill.watch.one|1']);
  assert.deepEqual(pill([fam('a', { states: { ok: 1, unmeasured: 34 } })]), ['mute', 'pill.blind.other|34']);
  assert.deepEqual(pill([fam('a')]), ['ok', 'pill.sound']);
});

test('a family with late topics is at fault whatever its worst state says', () => {
  const f = [fam('a', { topic_state: 'under_replicated', late: 2, readers: [{ group: 'g', rate: 1, age_s: 7200 }] }), fam('b')];
  assert.equal(pillOf(f, undefined, words).niveau, 'bad');
  assert.deepEqual([item(head(f), 'late')!.valeur, item(head(f), 'late')!.libelle, item(head(f), 'late')!.niveau], ['top.families.one|1', 'top.late', 'bad']);
  assert.match(advice({ families: f, chosen: f[1], past: false, words })!.texte, /^advice\.late\|a\|g\|/);
  assert.equal(choose(f, null, false)!.name, 'a');
  assert.equal(axisCounts(f, {}).lag, 1);
});

test('the age of a family is one rule: a reader stopped beside a living one counts when a topic is left to it', () => {
  const left = fam('a', { topic_state: 'abandoned', readers: [{ group: 'g', age_s: 3 }, { group: 'h', age_s: 950_000, stopped: true }] });
  assert.equal(choose([late('b', 'g', 600), left], null, false)!.name, 'a');
});

test('a growth with a family not measured has no figure', async () => {
  const { growthOf } = await import('../src/pages/families/top.ts');
  assert.equal(growthOf([{ grown: 3 }, { grown: 4 }], 2), 7);
  assert.equal(growthOf([{ grown: 3 }, {}], 2), undefined);
  assert.equal(growthOf([{ grown: 3 }], 2), undefined);
  assert.equal(growthOf([], 0), undefined);
});

test('a consumer group that no longer reads a family read by others is told instead of « nothing to do »', () => {
  const left = fam('web', { readers: [{ group: 'live', rate: 5, age_s: 0 }, { group: 'sink', stopped: true, age_s: 9000 }] });
  const names: string[] = [];
  const say = (families: FamilyFact[], chosen: FamilyFact, to?: string[]) => advice({ families, chosen, past: false, words, names: to });
  assert.deepEqual(say([left, fam('b')], fam('b'), names), { texte: 'advice.left|web|sink', family: 'web' });
  assert.deepEqual(names, ['sink']);
  // It stays white in the figures: the family is read, by another one.
  assert.equal(item(head([left, fam('b')]), 'late')!.valeur, 'top.none');
  // A true trouble comes first, and one that has just stopped is not told.
  assert.match(say([left, late('l', 'g', 600)], left)!.texte, /^advice\.late\|l\|g/);
  const just = fam('web', { readers: [{ group: 'sink', stopped: true, age_s: 20 }] });
  assert.equal(say([just], just)!.texte, 'advice.nothing');
});
