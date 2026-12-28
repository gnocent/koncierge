// The head of the Notes screen and what it opens: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { BoardNote, NoteObject, NotesBoard, NotesSummary } from '../src/lib/api/flow.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline, advice, choose } = await import('../src/pages/notes/top.ts');
const { gridObjects } = await import('../src/pages/notes/grid.ts');
const { fr, en } = await import('../src/lib/i18n/notesBoard.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };

const sum = (more: Partial<NotesSummary> = {}): NotesSummary => ({ objects: 10, told: 4, alerts: 2, alerts_untold: 0, critical_untold: 0, stale: 0, notes: 3, general: 0, changed_14d: 1, ...more });
const obj = (name: string, more: Partial<NoteObject> = {}): NoteObject => ({ kind: 'topic', name, ...more });
const note = (id: number, more: Partial<BoardNote> = {}) => ({ id, updated: id, ...more }) as BoardNote;
const board = (s: Partial<NotesSummary> = {}, objects: NoteObject[] = [], more: Partial<NotesBoard> = {}): NotesBoard => ({ objects, notes: [], summary: sum(s), levels_known: true, ...more });
const head = (b: NotesBoard) => topline({ board: b, narrow: false, filtered: false, words });
const say = (b: NotesBoard, more = {}) => advice({ board: b, writes: true, past: false, mute: false, words, ...more });

test('both catalogues have the same keys', () => {
  assert.deepEqual(Object.keys(en), Object.keys(fr));
});

test('alerts and critical objects with nothing written', () => {
  const b = board({ alerts_untold: 1, critical_untold: 2, stale: 1, general: 1 }, [obj('c', { level: 'critical' }), obj('a', { level: 'alert' })], { gone_days: 180 });
  const r = head(b);
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.verdict.texte], ['bad', '1 en alerte sans fiche', 'sur 2 en alerte']);
  assert.deepEqual(r.items.map((i) => i.valeur), ['2 critiques', '1 fiche à revoir', '3 fiches', '1 générale', '1 modifiée']);
  assert.equal(r.items[1].bulle, 'Une suppression est connue pendant 180 jours.');
  assert.equal(r.items[2].libelle, 'parlent de 4 objets sur 10');
  assert.equal(r.etat.niveau, 'bad');
  assert.match(say(b)!, /fiche de a : il est en alerte/);
  assert.match(say(b, { writes: false })!, /Demander à un opérateur la fiche de a/);
  assert.equal(say(b, { past: true }), null);
  assert.match(say(b, { mute: true })!, /^Attendre/);
  assert.match(say(b, { opened: note(1, { stale: { kind: 'gone', object: 'topic', name: 'old' } }) })!, /old n’existe plus/);
});

test('all written, and levels not judged', () => {
  const r = head(board({}, [obj('c', { level: 'critical', told: 'ok' })]));
  assert.deepEqual([r.verdict.nom, r.verdict.texte, r.etat.texte], ['Ce qui compte est écrit', '1 objet critique, documenté', 'Tout est écrit']);
  const blind = board({}, [obj('x')], { levels_known: undefined });
  assert.deepEqual([head(blind).verdict.niveau, head(blind).etat.niveau, say(blind)], ['mute', 'mute', null]);
});

test('what opens', () => {
  const objects = [obj('hole', { level: 'alert' }), obj('crit', { level: 'critical', told: 'ok', notes: [1, 2, 3] })];
  const b = board({}, objects, { notes: [note(1), note(2), note(3, { stale: { kind: 'moved', object: 'topic', name: 'crit' } }), note(9)], gone: [{ kind: 'topic', name: 'old', at: 1, notes: [3] }] });
  assert.deepEqual(choose(null, null, b), { lu: { kind: 'topic', name: 'crit' }, note: 2 });
  assert.deepEqual(choose({ kind: 'gone', name: 'old' }, null, b), { lu: { kind: 'gone', name: 'old' }, note: 3 });
  assert.deepEqual(choose(null, 1, b), { lu: { kind: 'topic', name: 'crit' }, note: 1 });
  assert.deepEqual(choose(null, 9, b), { lu: null, note: 9 });
  assert.deepEqual(choose({ kind: 'topic', name: 'absent' }, null, b).lu, { kind: 'topic', name: 'crit' });
  assert.deepEqual(choose(null, null, board({}, [obj('calm', { told: 'ok' }), objects[0]])).lu, { kind: 'topic', name: 'hole' });
  assert.deepEqual(choose(null, null, board()), { lu: null, note: null });
});

test('nothing written at all is never said to be well', () => {
  const r = head(board({ notes: 0 }, [obj('x')]));
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.etat.niveau], ['mute', 'Aucune fiche', 'mute']);
});

test('a silent cluster is never said well, and nothing is advised on its figures', () => {
  const b = board({}, [obj('c', { level: 'critical', told: 'ok' })]);
  const r = topline({ board: b, narrow: false, filtered: false, mute: true, words });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.etat.niveau, r.etat.texte], ['mute', 'Cluster muet', 'mute', 'État inconnu']);
  // What was last read as wrong stays said.
  assert.equal(topline({ board: board({ alerts_untold: 1 }), narrow: false, filtered: false, mute: true, words }).verdict.niveau, 'bad');
  assert.match(say(b, { mute: true })!, /^Attendre/);
});

test('deletions not read: said grey, with or without a note to read again', () => {
  const none = board({}, [], { gone_unknown: true });
  const r = head(none);
  assert.deepEqual([r.verdict.niveau, r.etat.niveau, say(none)], ['mute', 'mute', null]);
  assert.deepEqual([r.items[0].id, r.items[0].valeur, r.items[0].niveau, r.items[0].bulle], ['stale', 'Non lu', 'mute', 'Lecture incomplète : les suppressions ne sont pas dites.']);
  const some = head(board({ stale: 2 }, [], { gone_unknown: true }));
  assert.deepEqual([some.items[0].valeur, some.items[0].niveau], ['≥ 2 fiches à revoir', 'warn']);
});

test('a topic and a consumer group of one name, both deleted, are one deleted object with the notes of both', () => {
  const b = board({}, [], { gone: [{ kind: 'topic', name: 'x', at: 1, notes: [1] }, { kind: 'group', name: 'x', at: 2, notes: [2] }], notes: [note(1), note(2)] });
  assert.deepEqual(gridObjects(b).map((o) => [o.name, o.notes]), [['x', [1, 2]]]);
  assert.equal(choose({ kind: 'gone', name: 'x' }, 2, b).note, 2);
});

test('one object spoken of is said in the singular', () => {
  assert.equal(head(board({ told: 1 })).items.find((i) => i.libelle.includes('sur 10'))!.libelle, 'parlent de 1 objet sur 10');
});

test('the freshness of the notes is said in the bubble of the figure', () => {
  const figure = head(board({ notes: 4, changed_14d: 1 })).items.find((i) => i.id === 'modified')!;
  assert.match(figure.bulle!, /25 % des fiches .*14 jours \(1\/4\)/);
});
