// What the reader of messages says and does after a reading: one case per finding of a cold review. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { parse } from 'svelte/compiler';
import { test } from 'node:test';
import type { Message, MessagePage } from '../src/lib/api/messages.ts';
import type { ReadRequest } from '../src/lib/messages/reader.svelte.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
const ROUTER = 'data:text/javascript,export const router = { sets: [], set(q) { this.sets.push(q); } };';
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    if (specifier === './http') return { url: 'data:text/javascript,export const get = () => {}; export const send = () => {}; export const enc = encodeURIComponent;', shortCircuit: true };
    if (specifier.endsWith('/router.svelte')) return { url: ROUTER, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { router } = (await import(ROUTER)) as { router: { sets: Record<string, unknown>[] } };
const { goOnRead, readAround } = await import('../src/lib/messages/address.ts');
const { messagesApi } = await import('../src/lib/api/messages.ts');
const { factsOf } = await import('../src/pages/messages/read/facts.ts');
const { topline, advice } = await import('../src/pages/messages/read/top.ts');
const { formOf } = await import('../src/pages/messages/read/rows.ts');
const { firstFilterable } = await import('../src/pages/messages/read/detail.ts');
const { keptColumns } = await import('../src/pages/messages/read/tools.ts');
const { nothingOf } = await import('../src/pages/messages/read/nothing.ts');
const { exportFilters, judgedFiltered, readFiltered, toReadAgain } = await import('../src/pages/messages/read/filters.ts');
const { frameOf } = await import('../src/pages/messages/read/frame.ts');
const { fr } = await import('../src/lib/i18n/messagesRead.ts');
const messages = await import('../src/lib/i18n/messages.ts');

const catalogue = { ...(messages.fr as Record<string, string>), ...(fr as Record<string, string>) };
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const msg = (i: number, more: Partial<Message> = {}): Message => ({
  partition: 0, offset: i, timestamp: 1000 + i, key: { text: 'k', size: 1 }, value: { text: '{}', size: 2, format: 'json' }, shape: 0, ...more,
});
const broken = (i: number) => msg(i, { shape: undefined, invalid_json: { line: 1, column: 9 } });
const page = (items: Message[], more: Partial<MessagePage> = {}): MessagePage => ({ items, from: 0, next: 0, scanned: items.length, stopped: 'limit', ...more });
const top = (p: MessagePage) => {
  const input = { phase: { kind: 'read' as const }, facts: factsOf(p), topic: false, words };
  return { ...topline(input), advice: advice(input) };
};
const request: ReadRequest = { cluster: 'c', name: 't', partition: 3, from: 1000, key: '', value: '', header: '', field: '', decoded: '', limit: 100 };

test('going on never keeps the date that would win over the offset, nor a span counted again', () => {
  goOnRead(request, undefined, { offset: 42 });
  assert.deepEqual([router.sets.at(-1)!.partition, router.sets.at(-1)!.offset, router.sets.at(-1)!.from], [3, 42, null]);
  goOnRead({ ...request, partition: 'all', span: '-PT1H' }, undefined, { cursor: 'abc' });
  assert.deepEqual([router.sets.at(-1)!.partition, router.sets.at(-1)!.cursor, router.sets.at(-1)!.from], ['all', 'abc', 1000]);
});

test('a broken JSON is to look at, and has no form', () => {
  const r = top(page([msg(0), msg(1), broken(2)]));
  assert.deepEqual([r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)], ['warn', '3 messages lus, 1 à regarder', '1 JSON cassé']);
  assert.equal(formOf(broken(2), factsOf(page([broken(2)]))), 'warn');
  // A message with no form is not « of the same form ».
  assert.equal(plain(top(page([msg(0), msg(1, { shape: undefined })])).verdict.texte), 'tous lisibles');
});

test('values that are not JSON are said, and no verdict stays quiet over them', () => {
  const none = top(page([], { scanned: 200, stopped: 'end', not_json: 200 }));
  assert.deepEqual([none.verdict.niveau, plain(none.verdict.texte).includes('200 messages jugés n’étaient pas du JSON')], ['warn', true]);
  assert.equal(none.advice, t('mread.advice.notJson'));
  const some = top(page([msg(0)], { not_json: 3 }));
  assert.equal(some.verdict.niveau, 'warn');
});

test('one message from the end of each partition is said under the verdict', () => {
  const r = top(page([msg(0)], { last: { asked: 100, offsets: 500, partitions: 500, one_per_partition: true } }));
  assert.ok(plain(r.verdict.texte).includes(plain(t('messages.cost.note.one_per_partition'))));
});

test('the share of what was asked is given only when the curve holds the window', () => {
  const day = { from: 1000, step: 100, total: [10, 10, 10, 10], produced: 40 };
  const p = { scanned: 10, stopped: 'scan' as const, scanned_first: 1100, scanned_last: 1200, from: 0, next: 0 };
  assert.equal(nothingOf(p, day, { last: 100 }).share, null);
  assert.equal(nothingOf(p, day, { from: -600_000 }).share, null);
  const forward = nothingOf(p, day, { offset: 7 });
  assert.deepEqual([forward.share, forward.stopAt, forward.unread], [null, 1200, [[0.5, 1]]]);
});

test('reading around a message drops the conditions', () => {
  readAround(2, 9);
  const q = router.sets.at(-1)!;
  assert.deepEqual([q.partition, q.around, q.key, q.value, q.header, q.field, q.decoded, q.where], [2, 9, null, null, null, null, null, null]);
});

test('the context of the registry goes with the export and with the follow', () => {
  assert.equal(exportFilters({ ...request, schemaContext: '.paris' }).schema_context, '.paris');
  assert.ok(messagesApi.tailUrl('c', 't', '', '', '', '', 1, '', '', '', '', '.paris').includes('schema_context=.paris'));
});

test('the column opens on the first field that starts a filter', () => {
  assert.equal(firstFilterable([{ name: 'lines', text: '[2]', kind: 'value', bare: true }, { name: 'mail', text: 'a•', kind: 'masked', off: 'masked', bare: false }, { name: 'id', text: '1', kind: 'value', bare: false }]), 'id');
  assert.equal(firstFilterable([]), '');
});

test('a field that is the same everywhere can be ticked, and is not a column by default', () => {
  const col = (name: string) => ({ name, head: name, number: false, masked: false });
  const all = [col('source'), col('seq')];
  const standard = [col('seq')];
  assert.deepEqual(keptColumns(all, null, standard), standard);
  assert.deepEqual(keptColumns(all, ['gone'], standard), standard);
  assert.deepEqual(keptColumns(all, ['source', 'seq'], standard), all);
});

test('twelve partitions on the tab of a topic: p3 is named between p0 and p6', () => {
  const by = 2;
  for (const width of [940, 1131]) {
    const f = frameOf({ width, height: 600, messages: [], partitions: Array.from({ length: 12 }, (_, i) => i), columns: [], key: 'k', groups: by, measure: (s: string) => s.length * 7 });
    assert.deepEqual(f.names.map((n) => n.partition), [0, 3, 6, 9], String(width));
  }
});

test('a condition written since the reading asks to read again, and is not said of what is shown', () => {
  assert.equal(readFiltered({ key: '', value: undefined }), false);
  assert.equal(readFiltered({ field: 'a=1' }), true);
  assert.equal(toReadAgain({ field: '' }, {}), false);
  assert.equal(toReadAgain({ field: 'a=1' }, {}), true);
  assert.equal(toReadAgain({}, { where: '{}' }), true);
});

const { backFrom, notesOf, readToEnd } = await import('../src/pages/messages/read/notes.ts');
const { readFileSync, readdirSync } = await import('node:fs');

test('no template of the reading shows its own code as text', () => {
  const dir = new URL('../src/pages/messages/read/', import.meta.url);
  for (const file of readdirSync(dir).filter((f) => f.endsWith('.svelte'))) {
    const code: string[] = [];
    const walk = (n: unknown) => {
      if (!n || typeof n !== 'object') return;
      const node = n as { type?: string; data?: string };
      if (node.type === 'Text' && /\$\{|=== |\? `/.test(node.data ?? '')) code.push(node.data!);
      Object.values(node).forEach(walk);
    };
    walk(parse(readFileSync(new URL(file, dir), 'utf8'), { modern: true }).fragment);
    assert.deepEqual(code, [], file);
  }
});

const noted = (p: MessagePage) => notesOf({ bounded: false, filtered: false, page: p, log: [], masking: null, user: 'u', words }).map((n) => n.testid);
const lastPage = (more: Partial<MessagePage> = {}, last: Partial<NonNullable<MessagePage['last']>> = {}) => page([msg(0)], { stopped: 'end', last: { asked: 50, offsets: 100, partitions: 100, ...last }, ...more });

test('holes in the last offsets are said only of a reading that went through', () => {
  assert.deepEqual(noted(lastPage()), ['messages-last-note']);
  for (const cut of [
    lastPage({ stopped: 'stopped' }),
    lastPage({ stopped: 'time' }),
    lastPage({}, { one_per_partition: true }),
    lastPage({}, { unread: 2 }),
    lastPage({ partitions_failed: [{ partition: 7, error: 'x' }] }),
    lastPage({ incomplete: [3] }),
  ])
    assert.deepEqual(noted(cut), []);
});

test('every partition is read to its end only when none is left out, failed or unread', () => {
  const all = { ...request, partition: 'all' as const };
  const end = page([], { stopped: 'end' });
  assert.equal(readToEnd(all, end), 'all');
  assert.equal(readToEnd(request, end), 'one');
  assert.equal(readToEnd({ ...all, parts: '5,8-15' }, end), null);
  assert.equal(readToEnd(all, { ...end, partitions_failed: [{ partition: 7, error: 'x' }] }), null);
  assert.equal(readToEnd(all, { ...end, incomplete: [3] }), null);
  assert.equal(readToEnd(all, { ...end, stopped: 'limit' }), null);
});

test('once a reading is made, its own conditions say whether it was filtered', () => {
  assert.equal(judgedFiltered({ value: '' }, true), false);
  assert.equal(judgedFiltered({ value: 'x' }, false), true);
  assert.equal(judgedFiltered(undefined, true), true);
});

test('a place changed since the reading asks to read again', () => {
  for (const said of [{ partition: 7 }, { parts: '1-2' }, { from: 2000 }, { until: 5000 }, { offset: 9 }, { untilOffset: 9 }, { last: 100 }, { around: 4 }, { span: '-PT1H' }])
    assert.equal(toReadAgain({ ...request, ...said }, request), true, JSON.stringify(said));
  assert.equal(toReadAgain({ ...request }, request), false);
  // A span counted again is the same place, and so is the date it was counted to.
  assert.equal(toReadAgain({ ...request, from: -1, span: '-PT1H' }, { ...request, span: '-PT1H' }), false);
  assert.equal(toReadAgain(request, { ...request, span: '-PT1H' }), false);
});

test('« Précédents » goes back by the cap of the reading made, brought back or not', () => {
  const made = { ...request, from: undefined, offset: 500 };
  assert.equal(backFrom(made, 500, 0), 400);
  assert.equal(backFrom(made, 50, 20), 20);
  assert.equal(backFrom(made, 20, 20), null);
  assert.equal(backFrom({ ...made, last: 100 }, 500, 0), null);
});

test('a higher limit has to be read again, except where the place says how many', () => {
  assert.equal(toReadAgain({ offset: 0, limit: 500 }, { offset: 0, limit: 100 }), true);
  assert.equal(toReadAgain({ last: 100, limit: 500 }, { last: 100, limit: 100 }), false);
});
