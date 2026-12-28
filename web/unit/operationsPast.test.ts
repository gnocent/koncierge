// The lines and the head of History: the four origins, the filters and what a restart or an operation cannot say: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { OperationList } from '../src/lib/api/operations.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { rowsOf, exportRows, filterRows, detailState, calledOff, rowTone } = await import('../src/pages/operations/past/rows.ts');
const { topline, pillOf } = await import('../src/pages/operations/past/top.ts');
const { fr } = await import('../src/lib/i18n/operationsBoard.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = {
  t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }),
  opName: (o: { id: number }) => `Opération ${o.id}`, opShort: () => 'rack par1-a', jobName: (j: { id: number }) => `Travail ${j.id}`,
} as never;
const H = 3_600_000;
const NOW = Date.UTC(2026, 11, 23, 12, 0);
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const op = (id: number, more = {}) => ({ id, state: 'ended', ended_by: 'person', start: NOW - 9 * H, started: NOW - 9 * H, ended: NOW - 8 * H, end: NOW, author: 'ana', scope: { brokers: [1, 2] }, units: { checked: 2 }, reported: true, ...more });
const job = (id: number, counts: Record<string, number>) => ({ id, state: 'done', created: NOW - 5 * H, ended: NOW - 4 * H, actor: 'léo', brokers: [3], counts });
const restart = (broker: number, down: number, state = 'checked') => ({ broker, down, back: down + 60_000, state });
const list = (more: Partial<OperationList> = {}) => ({
  operations: [op(1), op(2, { state: 'programmed', ended: undefined }), op(3, { ended_by: 'cancelled' })],
  jobs: [job(4, { done: 6, failed: 2 })],
  seen: [{ from: NOW - 2 * H, to: NOW - 2 * H + 60_000, restarts: [restart(7, NOW - 2 * H, 'no_before')] }, { from: NOW - 6 * H, to: NOW - 6 * H + 60_000, restarts: [restart(7, NOW - 6 * H)] }],
  outside: [{ from: NOW - 3 * H, to: NOW - 3 * H, count: 9, partitions: 4 }],
  ...more,
}) as unknown as OperationList;

test('the four origins under one shape, newest first, a programmed operation left out', () => {
  const rows = rowsOf(list(), words);
  assert.deepEqual(rows.map((r) => r.id), [`seen:${NOW - 2 * H}`, `outside:${NOW - 3 * H}`, 'job:4', `seen:${NOW - 6 * H}`, 'op:1', 'op:3']);
  const job4 = rows[2];
  assert.equal(job4.done, 6);
  assert.equal(job4.total, 8);
  assert.equal(job4.state.words, '2 en échec');
  assert.equal(rows[1].what, '4 partitions déplacées');
  assert.equal(rows[0].by, undefined);
});

test('a restart without a reading from before and an operation without a report say so', () => {
  const rows = rowsOf(list({ operations: [op(1, { reported: false }), op(5, { units: { checked: 1, worse: 1 } })] as never }), words);
  assert.equal(rows.find((r) => r.id === `seen:${NOW - 2 * H}`)!.state.words, 'pas déclaré, sans relevé d’avant');
  assert.equal(rows.find((r) => r.id === 'op:1')!.state.words, 'finie, sans bilan');
  assert.equal(rows.find((r) => r.id === 'op:5')!.state.words, '1 à revoir');
});

test('origin and q filter the lines', () => {
  const rows = rowsOf(list(), words);
  assert.deepEqual(filterRows(rows, ['job', 'outside'], '').map((r) => r.origin), ['outside', 'job']);
  assert.deepEqual(filterRows(rows, [], 'LEO').map((r) => r.id), ['job:4']);
  assert.equal(filterRows(rows, [], 'broker 7').length, 2);
  assert.equal(filterRows(rows, ['declared'], 'broker 7').length, 0);
});

test('head: the undeclared restarts first, the broker restarted twice in the advice', () => {
  const l = list();
  const top = topline(l, rowsOf(l, words), NOW, words)!;
  assert.equal(plain(top.verdict.nom), '2 redémarrages jamais déclarés');
  assert.match(top.todo, /broker 7 : il a redémarré 2 fois/);
  assert.deepEqual(top.items.map((i) => [i.id, plain(i.valeur)]), [['declared', '2 déclarées'], ['jobs', '1 lancées ici'], ['failed', '1 en échec'], ['outside', '4 partitions']]);
  assert.equal(top.items[0].libelle, 'dont 1 annulée');
});

test('head: nothing to review, unreadable history, nothing at all', () => {
  const calm = list({ operations: [op(1)] as never, jobs: [], seen: [], outside: [], outside_missing: true });
  const top = topline(calm, rowsOf(calm, words), NOW, words)!;
  assert.equal(top.verdict.nom, 'Rien à revoir');
  assert.equal(top.verdict.niveau, 'mute');
  assert.equal(top.items.at(-1)!.valeur, '–');
  const none = list({ operations: [], jobs: [], seen: [], outside: [] });
  assert.equal(topline(none, rowsOf(none, words), NOW, words), null);
});

test('the export of the table writes the four origins under one shape', () => {
  const row = { what: 'w', short: 's', state: { words: 'e' }, failed: 0, cancelled: false, brokers: [] };
  const out = exportRows((['declared', 'job', 'seen', 'outside'] as const).map((origin, i) => ({ ...row, id: origin, origin, from: i })));
  assert.deepEqual(out.map((r) => [r.origin, r.start, r.state]), [['declared', 0, 'e'], ['job', 1, 'e'], ['seen', 2, 'e'], ['outside', 3, 'e']]);
});

test('head: an operation with units to review is not « nothing to review »', () => {
  const l = list({ operations: [op(1, { units: { checked: 2, worse: 2 } })] as never, jobs: [], seen: [], outside: [] });
  const top = topline(l, rowsOf(l, words), NOW, words)!;
  assert.equal(top.verdict.niveau, 'warn');
  assert.equal(plain(top.verdict.nom), '1 opération à revoir');
  assert.match(top.todo, /Opération 1 : 2 à revoir/);
});

test('head: an unreadable journal, cut jobs or a missing report do not conclude', () => {
  for (const more of [{ seen_journal_missing: true }, { jobs_more: true }, { operations: [op(1, { reported: false })] as never }]) {
    const l = list({ operations: [op(1)] as never, jobs: [], seen: [], outside: [], ...more });
    const top = topline(l, rowsOf(l, words), NOW, words)!;
    assert.equal(top.verdict.niveau, 'mute');
    assert.doesNotMatch(top.verdict.nom + top.todo, /Rien/);
  }
});

test('head: after a failed reading the time of the reading is said and no gesture advised', () => {
  const calm = list({ operations: [op(1)] as never, jobs: [], seen: [], outside: [] });
  const top = topline(calm, rowsOf(calm, words), NOW, words, NOW - H)!;
  assert.equal(plain(top.verdict.nom), 'Lecture de 11:00');
  assert.equal(top.todo, 'Réessayer la lecture avant de conclure.');
  const l = list();
  const seen = topline(l, rowsOf(l, words), NOW, words, NOW - H)!;
  assert.match(plain(seen.verdict.texte), /lecture de 11:00/);
  assert.equal(seen.todo, 'Réessayer la lecture avant de conclure.');
});

test('the detail of another operation is never that of the row', () => {
  const of = (id: number) => ({ operation: { id } }) as never;
  assert.equal(detailState(of(5), 3, false), 'reading');
  assert.equal(detailState(of(5), 3, true), 'failed');
  assert.equal(detailState(undefined, 3, false), 'reading');
  assert.equal(detailState(of(3), 3, true), 'read');
});

test('the pill of History is never green over what was not read, nor at a past date', () => {
  assert.equal(pillOf({ own: 'mute', now: 'ok', unread: true, past: false }), 'mute');
  assert.equal(pillOf({ own: 'warn', now: 'ok', unread: true, past: false }), 'mute');
  assert.equal(pillOf({ own: 'mute', now: 'bad', unread: true, past: false }), 'bad');
  assert.equal(pillOf({ own: 'ok', now: undefined, unread: false, past: true }), 'mute');
  assert.equal(pillOf({ own: 'ok', now: 'ok', unread: false, past: false }), 'ok');
  assert.equal(pillOf({ own: 'warn', now: undefined, unread: false, past: false }), 'warn');
});

test('an operation cancelled before it began says so, by whom and when, and never a duration', () => {
  assert.deepEqual(calledOff({ start: NOW - H, ended: NOW - 2 * H, closer: 'bob' }), [{ key: 'state' }, { key: 'cancelledBy', text: 'bob' }, { key: 'cancelledAt', at: NOW - 2 * H }, { key: 'planned', at: NOW - H }]);
  assert.deepEqual(calledOff({ start: NOW - H }).map((f) => f.key), ['state', 'planned']);
  for (const k of ['state', 'cancelledBy', 'cancelledAt', 'planned']) assert.ok(catalogue[`opb.d.${k}`], k);
});

test('head: the undeclared restarts are counted one by one, and the text says the line that holds them', () => {
  const six = { from: NOW - 2 * H, to: NOW - 2 * H + 60_000, restarts: [1, 2, 3, 4, 5, 6].map((b) => restart(b, NOW - 2 * H)) };
  const l = list({ operations: [], jobs: [], outside: [], seen: [six] });
  const top = topline(l, rowsOf(l, words), NOW, words)!;
  assert.equal(plain(top.verdict.nom), '6 redémarrages jamais déclarés');
  assert.equal(plain(top.verdict.texte), '6 brokers, 10:00');
  // Those left out of the list are counted by the server.
  const cut = list({ operations: [], jobs: [], outside: [], seen: [six], seen_more: 3 });
  assert.equal(plain(topline(cut, rowsOf(cut, words), NOW, words)!.verdict.nom), '9 redémarrages jamais déclarés');
  const two = list();
  assert.match(plain(topline(two, rowsOf(two, words), NOW, words)!.verdict.texte), /^le dernier : /);
});

test('a restart only seen is amber on its row, as in its drawing: one level', () => {
  const rows = rowsOf(list(), words);
  const seen = rows.find((r) => r.origin === 'seen')!;
  assert.equal(seen.state.level, 'warn');
  assert.equal(rowTone(seen), 'warn');
});

test('head: a partition moved in two bars counts once, as the server counted it', () => {
  const l = list({ outside: [{ from: NOW - 3 * H, to: NOW - 3 * H, count: 5, partitions: 3 }, { from: NOW - 1 * H, to: NOW - 1 * H, count: 3, partitions: 2 }], outside_partitions: 4 });
  const top = topline(l, rowsOf(l, words), NOW, words)!;
  assert.equal(plain(top.items.find((i) => i.id === 'outside')!.valeur), '4 partitions');
});
