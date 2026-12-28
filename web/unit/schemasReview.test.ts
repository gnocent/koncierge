// Cases where the Schemas screen claimed more than was read: `npm run test:unit`.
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
const { listTop, dateSaid, subjectTop } = await import('../src/pages/schemas/top.ts');
const { listTodo, subjectTodo } = await import('../src/pages/schemas/todo.ts');
const f = await import('../src/pages/schemas/fields.ts');
const b = await import('../src/pages/schemas/board.ts');
const catalogue: Record<string, string> = { ...(await import('../src/lib/i18n/schemas.ts')).fr, ...(await import('../src/lib/i18n/schemaView.ts')).fr };

const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const DAY = 86_400_000, NOW = 100 * DAY;

const summary = { versions: 9, inherited: 1, no_control: 0, changed: 3, new: 0, broken: 0 };
const page = (sm: object = {}, more: object = {}) => ({ total: 3, offset: 0, items: [], read_at: NOW, changed_since: NOW - 7 * DAY, summary: { ...summary, ...sm }, ...more }) as never;
const todo = (p: never) => plain(listTodo({ page: p, brokenHref: '/b', words }).map((x) => x.text).join(''));

test('1: « tous relisibles » and « Rien » only when every changed subject was judged', () => {
  for (const unjudged of [undefined, 2]) {
    const top = listTop({ page: page({ unjudged }), now: NOW, words });
    assert.equal(top.verdict.niveau, 'mute');
    assert.doesNotMatch(plain(top.verdict.texte), /relisibles/);
    assert.doesNotMatch(todo(page({ unjudged })), /Rien/);
  }
  assert.match(plain(listTop({ page: page({ unjudged: 0 }), now: NOW, words }).verdict.texte), /tous relisibles/);
});

test('2: a live version is compared with the live one before it', () => {
  assert.equal(f.compared([3, 4, 5], 5, undefined, undefined, new Set([4])).from, 3);
  assert.equal(f.compared([3, 4, 5], 5, 4, undefined, new Set([4])).from, 3);
});

test('3: the only version of a subject is never folded', () => {
  const rows = Array.from({ length: 60 }, (_, i) => ({ state: 'same' as const, new: { path: `f${i}`, type: 'string', nullable: false } }));
  const s = f.sides(rows, { height: 400, whole: true });
  assert.ok(s.lines.every((l) => l.row));
  assert.ok(s.next! > 0);
  assert.equal(s.map, undefined);
});

test('4: broken subjects that are not loaded are led to; an old one is not the first in red', () => {
  const said = listTodo({ page: page({ broken: 1, unjudged: 0 }), brokenHref: '/b', words });
  assert.ok(said.some((p) => p.href === '/b'));
  assert.equal(b.firstBroken([{ subject: 'a', broken: 'backward', changed_at: NOW - 30 * DAY }], NOW - 7 * DAY), undefined);
});

const row = { state: 'added' as const, new: { path: 'b', type: 'string', nullable: false }, why: ['backward:field_without_default'] };
const diff = { from: 1, to: 2, type: 'AVRO', comparable: true, judged: true, verdict: { backward: false, forward: true }, fields: [row] } as never;
const subject = (more: object = {}) => ({ subject: 'orders-value', type: 'AVRO', versions: [1, 2], version: 2, level: { global: 'BACKWARD', effective: 'BACKWARD' }, ...more }) as never;
const advice = (s: never) => plain(subjectTodo({ subject: s, diff, words }).map((x) => x.text).join(''));

test('5: registering is advised on the last version only, and names the one after it', () => {
  assert.match(advice(subject()), /Enregistrer une v3/);
  assert.doesNotMatch(advice(subject({ versions: [1, 2, 9], version: 9 })), /Enregistrer|Rien/);
  assert.match(advice(subject({ deleted_versions: [3] })), /une v4/);
});

test('6: the default of a field is the one of the newer version', () => {
  const old = { path: 'a', type: 'int', nullable: false, default: '0' };
  assert.equal(f.defaultOf({ state: 'changed', old, new: { path: 'a', type: 'int', nullable: false } }), undefined);
  assert.equal(f.defaultOf({ state: 'removed', old }), '0');
});

test('7: no topic is claimed absent of a subject when the cluster was not read or the name says nothing', () => {
  assert.equal(f.topicless({}), 'sch.noTopic.unread');
  assert.equal(f.topicless({ topics: 0, no_topic: 'record_name' }), 'sch.noTopic.byName');
  const top = subjectTop({ subject: subject({ subject: 'com.Money' }), usage: { topics: [], no_topic: 'record_name' } as never, now: NOW, words });
  assert.doesNotMatch(plain(top.items[2].libelle), /commun/);
});

test('9: the period is counted from the reading, not from the date looked at', () => {
  const top = listTop({ page: page({ unjudged: 0 }), now: NOW - 10 * DAY, words });
  assert.match(plain(top.verdict.texte), /en 7 j/);
});

test('10: the board says how many subjects its families count', () => {
  const items = [{ subject: 'a.x-value' }];
  assert.equal(b.board({ items, total: 2000, since: NOW, axis: 'name', width: 1100, height: 600 }).loaded, 1);
});

test('12: a renamed field is found by its old name too', () => {
  const field = (path: string) => ({ path, type: 'string', nullable: false });
  const rows = [{ state: 'added' as const, new: field('z') }, { state: 'changed' as const, old: field('old_name'), new: field('new_name') }];
  assert.equal(f.chosenRow(rows, 'NONE', 'old_name'), rows[1]);
});

test('kept: a retention not read leaves the delay unknown; a context is not part of the topic', () => {
  assert.equal(f.keptFor([{ retention_ms: 5 }, {}]), undefined);
  assert.equal(f.topicOf(':.paris:orders-value'), 'orders');
});

test('references do not hide the order; a bounded date is not written as exact', () => {
  const s = subjectTodo({ subject: subject(), diff: { ...(diff as object), verdict: { backward: true, forward: true }, order: 'consumers_first' } as never, usage: { topics: [], referenced_by: [{}] } as never, words });
  const said = plain(s.map((x) => x.text).join(''));
  assert.match(said, /consumer/i);
  assert.match(said, /référencent/);
  assert.match(plain(dateSaid({ at: NOW, bounded: true }, words)), /^avant/);
  assert.match(plain(dateSaid({ at: NOW + 120_000, lo: NOW + 60_000, bounded: true }, words)), /entre .* et /);
});
