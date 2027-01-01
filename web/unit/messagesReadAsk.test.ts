// What an address of the Messages screen asks to read, and what its sentence says. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const STUBS: Record<string, string> = {
  'prefs.svelte': "export const prefs = { lang: 'fr', zone: 'utc' };",
  'router.svelte': 'export const router = {};',
};
// The modules of the application import without an extension, and read the preferences and the address of the browser.
registerHooks({
  resolve: (specifier, context, next) => {
    const stub = Object.keys(STUBS).find((s) => specifier.endsWith(`/${s}`));
    if (stub) return { url: `data:text/javascript,${encodeURIComponent(STUBS[stub])}`, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { addressOf, costOf, piecesOf, requestOf } = await import('../src/pages/messages/read/ask.ts');

const at = (q: string) => addressOf(new URLSearchParams(q), '');
const asks = (q: string) => requestOf(at(q), 'c', 'orders', 10_000_000);
const said = (q: string, k = {}) => Object.fromEntries(piecesOf(at(q), { topic: 'orders', partitions: 24, ...k }).map((p) => [p.id, `${p.title} | ${p.sub}`.replace(/\s/g, ' ')]));

test('an address that says no place reads the last 100 messages of every partition', () => {
  const r = asks('');
  assert.deepEqual([r.partition, r.last, r.from, r.parts], ['all', 100, undefined, undefined]);
  assert.equal(asks('partition=3').last, 100);
  assert.equal(asks('partition=3').partition, 3);
});

test('a subset of the partitions is read as every partition, with its parts', () => {
  const r = asks('partition=15,5,8-12');
  assert.deepEqual([r.partition, r.parts, r.last], ['all', '5,8-12,15', 100]);
  assert.equal(at('partition=8,9').parts, '8-9');
});

test('a place keeps its own reading: an offset, a date, a span counted from now', () => {
  assert.deepEqual([asks('partition=1&offset=40').offset, asks('partition=1&offset=40').last], [40, undefined]);
  assert.deepEqual([asks('from=5000').from, asks('from=5000').last], [5000, undefined]);
  const span = asks('from=-PT15M');
  assert.deepEqual([span.from, span.span, span.last], [10_000_000 - 900_000, '-PT15M', undefined]);
  // An offset without a partition means nothing: the last ones are read.
  assert.deepEqual([asks('offset=40').offset, asks('offset=40').last], [undefined, 100]);
});

test('the sentence says the address', () => {
  const s = said('');
  assert.equal(s.what, 'les 100 derniers messages | ');
  assert.equal(s.topic, 'orders | ');
  assert.equal(s.partitions, 'toutes les partitions | 24 partitions');
  assert.equal(s.where, 'sans condition | tous les messages');
  assert.equal(said('partition=5,8-9').partitions, '5,8-9 | 24 partitions');
  assert.equal(said('partition=3&offset=12').what, '100 messages au plus | depuis offset 12');
  assert.match(said('key=k-266&value=x').where, /, et 1 de plus \|/);
  assert.equal(said('', { topic: '' }).topic, 'un topic | à choisir');
  assert.equal(said('', { fields: 12, estimate: { rate: 50, brokers: 3 } }).partitions, 'toutes les partitions | 24 partitions, sur 3 brokers');
  assert.equal(said('', { estimate: { rate: 50 } }).what, 'les 100 derniers messages | ≈ 2 s de production');
});

test('the cost is never a zero when it is not known', () => {
  assert.deepEqual(costOf('', null), ['rien n’est lu', 'avant «\u00a0Lire\u00a0»']);
  assert.deepEqual(costOf('orders', null), ['—', '']);
  assert.equal(costOf('orders', { duration_ms: 5000 } as never)[0], '—');
});

test('a window of dates says its start and its end', () => {
  const day = (d: number, h: number) => Date.UTC(2026, 11, d, h);
  assert.match(said(`from=${day(23, 14)}&until=${day(23, 15)}`).what, /\| du 23\/12 14:00 au 23\/12 15:00$/);
  assert.match(said(`until=${day(23, 15)}`).what, /\| jusqu’au 23\/12 15:00$/);
  assert.match(said(`from=-PT15M&until=${day(23, 15)}`).what, /\| depuis .*15.*, jusqu’au 23\/12 15:00$/);
});

test('« no condition » is a fixed label, never cut; a condition written may be', () => {
  const cut = (q: string) => piecesOf(at(q), { topic: 'orders', partitions: 24 }).find((p) => p.id === 'where')!.cut;
  assert.equal(cut(''), undefined);
  assert.equal(cut('key=k-266'), 'condition');
});
