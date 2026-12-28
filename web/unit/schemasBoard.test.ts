// Which drawing the list of subjects takes, where each subject stands, and what there is to do: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { SchemaItem, SchemaPage, SchemaSubject } from '../src/lib/api/ecosystem.ts';
import type { SchemaDiffOut, SchemaRow } from '../src/lib/api/schemas.ts';
import type { Axis, Board } from '../src/pages/schemas/board.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { board } = await import('../src/pages/schemas/board.ts');
const { listTodo, subjectTodo } = await import('../src/pages/schemas/todo.ts');
const { typeWord } = await import('../src/pages/schemas/fields.ts');
const { fr } = await import('../src/lib/i18n/schemaView.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const W = 1131, H = 614;
/** `n` subjects, the first `hot` changed on the period; families of `per`. */
const subjects = (n: number, hot: number, per = 2): SchemaItem[] => Array.from({ length: n }, (_, i) => ({ subject: `f${Math.floor(i / per)}.s${i}`, versions: (i % 30) + 1, changed_at: i < hot ? 1000 + i : 10 }));
const draw = (items: SchemaItem[], axis: Axis = 'changed') => board({ items, total: items.length, since: 500, axis, width: W, height: H });

/** Nothing leaves the drawing, and no box covers another. */
function sound(b: Board) {
  const boxes = [...b.cards, ...b.sheets, ...b.tiles, ...(b.more ? [b.more] : []), ...b.zones];
  for (const a of boxes) {
    assert.ok(a.x >= 0 && a.x + a.w <= W + 0.5 && a.y >= 0 && a.y + a.h <= H + 0.5, `out: ${JSON.stringify([a.x, a.y, a.w, a.h])}`);
    for (const c of boxes) if (a !== c) assert.ok(a.x + a.w <= c.x + 0.5 || c.x + c.w <= a.x + 0.5 || a.y + a.h <= c.y + 0.5 || c.y + c.h <= a.y + 0.5, 'overlap');
  }
  for (const z of b.zones) for (const q of z.squares) assert.ok(q.size >= 3 && q.x + q.size <= z.x + z.w && q.y + q.size <= z.y + z.h, 'square out of its zone');
}
const drawn = (b: Board) => b.zones.reduce((a, z) => a + z.squares.length, 0);

test('by last change: sheets, cards, two blocks of tiles, then a crowd', () => {
  assert.deepEqual(draw([]).tiles, []);
  const sheets = draw(subjects(8, 0));
  assert.deepEqual([sheets.kind, sheets.sheets.length], ['sheets', 8]);
  sound(sheets);
  for (const hot of [1, 4]) {
    const b = draw(subjects(8, hot));
    assert.deepEqual([b.kind, b.cards.length, b.tiles.length], ['cards', hot, 8 - hot]);
    assert.equal(b.cards[0].item.changed_at, 999 + hot, 'the latest first');
    sound(b);
  }
  const five = draw(subjects(20, 5));
  assert.deepEqual([five.kind, five.tiles.length, five.titles.map((x) => [x.kind, x.n])], ['tiles', 20, [['changed', 5], ['unchanged', 15]]]);
  assert.ok(five.tiles.every((c) => c.h >= 46));
  sound(five);
  for (const n of [600, 1000]) {
    const b = draw(subjects(n, 40));
    assert.deepEqual([b.kind, b.tiles.length, b.more?.n, drawn(b)], ['crowd', 11, 29, n]);
    sound(b);
  }
  const quiet = draw(subjects(600, 0));
  assert.deepEqual([quiet.tiles.length, quiet.more, drawn(quiet), quiet.titles[0].kind], [0, undefined, 600, 'none_changed']);
  sound(quiet);
  assert.equal(board({ items: subjects(1000, 0), total: 1200, since: 500, axis: 'changed', width: W, height: H }).beyond, 200);
});

test('by family: tiles under their family, else one square a subject, every one drawn', () => {
  const few = draw(subjects(20, 4, 5), 'name');
  assert.deepEqual([few.kind, few.tiles.length, few.titles.map((x) => x.name)], ['tiles', 20, ['f0', 'f1', 'f2', 'f3']]);
  sound(few);
  // One family a subject, and names that no drawing holds side by side.
  for (const per of [1, 2, 100]) {
    const b = draw(subjects(1000, 4, per), 'name');
    assert.deepEqual([b.kind, drawn(b)], ['crowd', 1000]);
    sound(b);
  }
});

test('by versions: the fullest first, the others counted', () => {
  const b = draw(subjects(600, 0), 'versions');
  assert.equal(b.tiles[0].item.versions, 30);
  assert.equal(b.tiles.length + b.more!.n, 600);
  sound(b);
  assert.equal(draw(subjects(5, 0), 'versions').more, undefined);
});

const field = (path: string, type = 'string', kind = 'string') => ({ path, type, kind, nullable: false });
const rows: SchemaRow[] = [
  { state: 'added', new: field('risk_score', 'double', 'double'), why: ['backward:field_without_default'] },
  { state: 'changed', old: field('currency', 'Currency', 'enum'), new: field('currency', 'Currency', 'enum'), why: ['backward:symbol_unknown'], changes: [{ path: 'currency', kind: 'symbols_removed', old: 'USD' }] },
  { state: 'changed', old: field('items', 'array<string>', 'array'), new: field('items'), why: ['forward:type_not_readable'] },
];
const diff = (more: object = {}) => ({ from: 4, to: 5, type: 'AVRO', comparable: true, judged: true, order: 'none', verdict: { backward: false, forward: false }, fields: rows, ...more }) as SchemaDiffOut;
const page = (sm: object = {}, more: object = {}) => ({ summary: { no_control: 0, changed: 2, broken: 0, unjudged: 0, ...sm }, ...more }) as SchemaPage;
const say = (parts: { text: string }[]) => parts.map((p) => p.text).join('');
const strong = (parts: { text: string; strong?: boolean }[]) => parts.filter((p) => p.strong).map((p) => p.text);
const subject = (effective: string) => ({ subject: 'orders-value', versions: [4, 5], version: 5, level: { effective } }) as SchemaSubject;

test('what to do in the list: the red subject, then the subjects without control, then nothing', () => {
  const red = listTodo({ page: page(), red: { subject: 'pay-value', level: 'BACKWARD', diff: diff() }, words });
  assert.equal(say(red), 'Dans pay-value, donner un défaut à risk_score et remettre USD.');
  assert.deepEqual(strong(red), ['pay-value', 'risk_score', 'USD']);
  assert.equal(say(listTodo({ page: page(), red: { subject: 'pay-value', level: 'BACKWARD' }, words })), 'Ouvrir pay-value et reprendre sa dernière version.');
  assert.equal(say(listTodo({ page: page({ no_control: 3 }), words })), 'Donner un niveau aux 3 sujets en NONE : le registre y accepte tout.');
  assert.equal(say(listTodo({ page: page(), words })), 'Rien.');
  assert.equal(say(listTodo({ page: page({ changed: 0 }), words })), 'Rien. Aucun schéma n’a changé.');
  assert.equal(say(listTodo({ page: page({}, { stale_since: 1, addresses: ['https://reg.example:8081'] }), words })), 'Vérifier que reg.example répond sur le port 8081.');
});

test('what to do on a subject: the fix, else the order of passage', () => {
  assert.equal(say(subjectTodo({ subject: subject('BACKWARD'), diff: diff(), words })), 'Enregistrer une v6 : donner un défaut à risk_score et remettre USD.');
  assert.equal(say(subjectTodo({ subject: subject('FORWARD'), diff: diff(), words })), 'Enregistrer une v6 : laisser items en array.');
  assert.equal(say(subjectTodo({ subject: subject('FULL'), diff: diff(), words })), 'Enregistrer une v6 : donner un défaut à risk_score, remettre USD et 1 autre correction.');
  assert.equal(say(subjectTodo({ subject: subject('BACKWARD'), draft: { compatible: false, messages: [], level: 'FORWARD', diff: diff() }, words })), 'Laisser items en array.');
  const fine = diff({ order: 'consumers_first', verdict: { backward: true, forward: false }, fields: [] });
  assert.equal(say(subjectTodo({ subject: subject('BACKWARD'), diff: fine, words })), 'Mettre à jour les consumer groups, puis les producteurs.');
  assert.equal(say(subjectTodo({ subject: subject('BACKWARD'), diff: fine, usage: { topics: [], no_topic: 'topic_absent' } as never, words })), 'Rien d’urgent. Le topic orders est absent de ce cluster.');
  assert.equal(say(subjectTodo({ subject: subject('BACKWARD'), diff: fine, usage: { topics: [], referenced_by: [{ subject: 'a', version: 1 }] } as never, words })), 'Mettre à jour les consumer groups, puis les producteurs. D’autres sujets référencent celui-ci.');
  assert.equal(say(subjectTodo({ subject: subject('FORWARD'), diff: diff({ type: 'JSON', judged: false, verdict: undefined, order: undefined }), words })), 'Mettre à jour les producteurs, puis les consumer groups. D’après le niveau, pas vérifié.');
});

test('a type in a word', () => {
  const of = (type: string, kind: string, nullable = false) => typeWord({ path: 'a', type, kind, nullable }, words);
  assert.deepEqual(
    [of('null | string', 'string', true), of('array<string>', 'array'), of('com.shop.Address', 'record'), of('long (timestamp-millis)', 'timestamp-millis'), of('null | int | string', 'union', true)],
    ['string ou vide', 'array', 'Address', 'timestamp', 'int | string ou vide'],
  );
});

test('a silent registry: every subject as a tile, latest first, under the time of the reading', () => {
  const b = board({ items: subjects(8, 2), total: 8, since: 500, axis: 'changed', width: W, height: 420, stale: true });
  assert.equal(b.kind, 'tiles');
  assert.deepEqual([b.titles.map((x) => x.kind), b.tiles.length, b.cards.length, b.sheets.length], [['stale'], 8, 0, 0]);
  assert.equal(b.tiles[0].item.subject, 'f0.s1');
});
