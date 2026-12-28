// Unit tests of the quotas of the security: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { columnsOf, levelOf, quotaFigures, foldRungs, quotaRows, quotaRungs, quotaScale, quotaAdvice, quotaStand, quotaVerdict } from '../src/pages/security/quotas/model.ts';
import type { Quota, QuotaEntity, QuotaPage, QuotaSummary } from '../src/lib/api/security.ts';

const u = (name: string): QuotaEntity => ({ type: 'user', name });
const c = (name: string): QuotaEntity => ({ type: 'client-id', name });
const ip = (name: string): QuotaEntity => ({ type: 'ip', name });
const MiB = 1048576;
const quota = (entity: QuotaEntity[], values: Record<string, number>, limits?: Quota['limits']): Quota => ({ entity, values, ...(limits && { limits }) });
const summary = (over: Partial<QuotaSummary> = {}): QuotaSummary => ({ quotas: 1, limits: 1, masked: 0, own: 1, ...over });
const page = (over: Partial<QuotaPage> = {}): QuotaPage => ({ state: 'ok', at: 1, total: 0, offset: 0, items: [], summary: summary(), ...over });

test('the eight levels of Kafka, and the addresses apart', () => {
  const all: QuotaEntity[][] = [[u('a'), c('x')], [u('a'), c('')], [u('a')], [u(''), c('x')], [u(''), c('')], [u('')], [c('x')], [c('')], [ip('1')], [ip('')]];
  assert.deepEqual(all.map(levelOf), ['user_client', 'user_client_default', 'user', 'user_default_client', 'user_default_client_default', 'user_default', 'client', 'client_default', 'ip', 'ip']);
});

test('only the levels present are drawn, numbered in the order of Kafka', () => {
  const rows = quotaRows([quota([ip('')], { connection_creation_rate: 10 }), quota([c('x')], { producer_byte_rate: MiB }), quota([u('')], { producer_byte_rate: MiB }), quota([u('a')], { producer_byte_rate: MiB })]);
  assert.deepEqual(quotaRungs(rows).map((r) => [r.level, r.number]), [['user', 1], ['user_default', 2], ['client', 3], ['ip', undefined]]);
});

test('on a rung: without effect first, then the lowest, then the name', () => {
  const masked = { producer_byte_rate: { value: 9 * MiB, masked: { level: 'user_default', entity: [u('')] }, by_account: true } };
  const rows = quotaRows([quota([c('b')], { producer_byte_rate: MiB }), quota([c('z')], { producer_byte_rate: 9 * MiB }, masked), quota([c('a')], { producer_byte_rate: MiB })]);
  assert.deepEqual(rows.map((r) => r.entity[0].name), ['z', 'a', 'b']);
  assert.equal(rows[0].idle, true);
});

test('a limit is its own, without effect, fallen back on a default, or of the account', () => {
  const [a] = quotaRows([quota([u('a')], { producer_byte_rate: 5 }, {
    producer_byte_rate: { value: 5, by_account: false },
    consumer_byte_rate: { fallback: { value: 7, level: 'user_default', entity: [u('')] }, by_account: false },
    request_percentage: { by_account: false },
  })]);
  assert.deepEqual(a.cells, { producer_byte_rate: { state: 'own', value: 5 }, consumer_byte_rate: { state: 'fallback', value: 7, from: 'user_default' } });
  const [b] = quotaRows([quota([c('x')], { producer_byte_rate: 5 }, {
    producer_byte_rate: { value: 5, masked: { level: 'user_default', entity: [u('')] }, by_account: true },
    consumer_byte_rate: { by_account: true },
  })]);
  assert.deepEqual(b.cells, { producer_byte_rate: { state: 'masked', value: 5, from: 'user_default' }, consumer_byte_rate: { state: 'by_account' } });
});

test('a server that says nothing limit by limit: the values set, and nothing else', () => {
  assert.deepEqual(quotaRows([quota([u('a')], { producer_byte_rate: 5 })])[0].cells, { producer_byte_rate: { state: 'own', value: 5 } });
});

test('the columns: the three of the accounts, the others where they are set', () => {
  const rows = quotaRows([quota([u('a')], { producer_byte_rate: 1 }), quota([ip('1')], { connection_creation_rate: 1 })]);
  assert.deepEqual(columnsOf(rows), ['producer_byte_rate', 'consumer_byte_rate', 'request_percentage', 'connection_creation_rate']);
  assert.ok(columnsOf(quotaRows([quota([u('a')], { controller_mutation_rate: 1 })])).includes('controller_mutation_rate'));
});

test('the scales: both directions of bytes on the same one, everything inside', () => {
  const rows = quotaRows([quota([u('a')], { producer_byte_rate: 0.5 * MiB, consumer_byte_rate: 400 * MiB, request_percentage: 250 })]);
  const w = quotaScale('producer_byte_rate', rows);
  const r = quotaScale('consumer_byte_rate', rows);
  assert.equal(w.at(10 * MiB), r.at(10 * MiB));
  assert.equal(r.at(400 * MiB), 1);
  assert.ok(w.at(0.5 * MiB) > 0 && w.at(1) === 0);
  assert.deepEqual(w.ticks, [0.1, 1, 10, 100].map((n) => n * MiB));
  assert.equal(quotaScale('request_percentage', rows).at(250), 1);
  assert.equal(quotaScale('request_percentage', []).at(50), 0.5);
  assert.deepEqual(quotaScale('connection_creation_rate', []).ticks, [1, 10, 100]);
});

test('the sentence reassures only on quotas read, with a limit, none masked', () => {
  assert.deepEqual(quotaVerdict(page()), { level: 'ok', code: 'calm' });
  assert.deepEqual(quotaVerdict(page({ summary: summary({ masked: 2 }) })), { level: 'warn', code: 'masked', n: 2 });
  assert.deepEqual(quotaVerdict(page({ summary: summary({ quotas: 0, limits: 0 }) })), { level: 'mute', code: 'none' });
  for (const p of [page({ state: 'denied' }), page({ state: 'pending' }), page({ summary: undefined })]) assert.deepEqual(quotaVerdict(p), { level: 'mute', code: 'unread' });
  assert.equal(quotaVerdict(page(), true).code, 'unread');
});

test('the figures: accounts not read give no number at the default', () => {
  const lowest = { value: 5, entity: [u('a')], key: 'producer_byte_rate' };
  assert.deepEqual(quotaFigures(page({ summary: summary({ lowest }) })), [{ id: 'quotas', n: 1, limits: 1 }, { id: 'own', n: 1 }, { id: 'at_default' }, { id: 'lowest', ...lowest }]);
  assert.deepEqual(quotaFigures(page({ summary: summary({ at_default: { limited: false, count: 3, names: ['b'] } }) }))[2], { id: 'at_default', n: 3, limited: false, names: ['b'] });
  assert.deepEqual(quotaFigures(page({ summary: undefined })), []);
});

test('a crowded rule names its first rows and says how many are left, the chosen one kept', () => {
  const rows = quotaRows(Array.from({ length: 40 }, (_, i) => ({ entity: [{ type: 'user' as const, name: `u${String(i).padStart(2, '0')}` }], values: { producer_byte_rate: 1000 + i } })));
  const [rung] = foldRungs(quotaRungs(rows), 24, 'user=u39');
  assert.equal(rung.rows.length, 25);
  assert.equal(rung.more, 15);
  assert.ok(rung.rows.some((r) => r.entity[0].name === 'u39'));
});

test('quotas not read never fall back on the sentence of the ACLs', () => {
  assert.deepEqual(quotaStand(null), { level: 'mute', code: 'unread' });
  assert.deepEqual(quotaStand({ state: 'denied', at: 1, total: 0, offset: 0, items: [] }), { level: 'mute', code: 'unread' });
});

test('« nothing to do » only under a calm sentence, the masked limit sought in all the quotas', () => {
  const masked = { entity: [{ type: 'user', name: 'a' }], values: { producer_byte_rate: 1 }, limits: { producer_byte_rate: { value: 1, masked: { level: 'user_client', entity: [] }, by_account: false } } } as never;
  const warn = { level: 'warn', code: 'masked', n: 1 } as const;
  assert.equal(quotaAdvice(warn, [masked])?.code, 'masked');
  assert.equal(quotaAdvice(warn, null), null);
  assert.equal(quotaAdvice(warn, []), null);
  assert.equal(quotaAdvice({ level: 'mute', code: 'unread' }, []), null);
  assert.deepEqual(quotaAdvice({ level: 'ok', code: 'calm' }, null), { code: 'calm' });
  assert.deepEqual(quotaAdvice({ level: 'mute', code: 'none' }, []), { code: 'none' });
});
