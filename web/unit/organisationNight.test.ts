// The fleet, the rights and the accounts where something is not read, or is another's: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ClusterRights } from '../src/lib/api';
import type { FleetItem } from '../src/lib/api/home';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('prefs.svelte')) return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { fr: fleet } = await import('../src/lib/i18n/fleetBoard.ts');
const { fr: rights } = await import('../src/lib/i18n/rightsBoard.ts');

const words = (dict: Record<string, string>) => {
  const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), dict[key] ?? `?${key}`);
  return { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
};
const item = (id: string, more: Partial<FleetItem> = {}) =>
  ({ id, name: `kafka-${id}`, state: 'ok', level: { state: 'ok' }, counts: { severe: 0, warn: 0, info: 0, upcoming: 0 }, summary: { produce: 100, read: 50 }, ...more }) as unknown as FleetItem;
const failing = item('a', { failing_since: 40 * 60_000, memo_at: 0 } as Partial<FleetItem>);

test('a kept state whose reading fails is not told as well', async () => {
  const { topline } = await import('../src/pages/fleet/top.ts');
  const r = topline([failing, item('b')], () => undefined, words(fleet) as never);
  assert.equal(r.verdict.niveau, 'mute');
  assert.equal(r.verdict.texte, '1 dont la lecture échoue');
  assert.equal(r.etat, null);
  assert.match(String(r.items[0].valeur), /^≥/);
});

test('the table says the age of a state whose reading fails, and points that are not read', async () => {
  const { tableState } = await import('../src/pages/fleet/detail.ts');
  const w = words(fleet) as never;
  assert.equal(tableState(failing, [], null, w), 'État de 00:00, la lecture échoue');
  const unread = item('c', { level: { state: 'mute' } } as Partial<FleetItem>);
  assert.equal(tableState(unread, [], 'registre en panne', w), 'Points pas lus + 1');
});

test('the quota of the cluster default is not told as the account’s own', async () => {
  const { quotaValue } = await import('../src/pages/security/accounts/quota.ts');
  const of = (entity: { type: 'user' | 'client-id'; name: string }[], byDefault = false) => quotaValue('10 Mio/s', { entity, default: byDefault }, 'svc', () => 'client batch', 'défaut du cluster');
  assert.equal(of([{ type: 'user', name: 'svc' }]), '10 Mio/s');
  assert.equal(of([{ type: 'user', name: '' }], true), '10 Mio/s, défaut du cluster');
  assert.equal(of([{ type: 'client-id', name: 'batch' }]), '10 Mio/s, client batch');
});

test('Kafka rights lacking are counted beside a refused REST access', async () => {
  const { topline, todoOf } = await import('../src/pages/rights/shape.ts');
  const c = {
    read_at: 1,
    account: 'koncierge',
    counts: { closed: 2, degraded: 0, complete: 0, shut: 0, unknown: 0 },
    functions: [{ id: 'replay', state: 'closed', needs: [] }, { id: 'connect', state: 'closed', needs: [] }],
    rights: [{ operation: 'Write', resource: 'Topic', state: 'missing', functions: ['replay'] }],
  } as unknown as ClusterRights;
  const tr = words(rights) as never;
  assert.equal(topline({ c, clusters: [c], narrow: false, time: String, words: tr }).verdict.texte, 'faute de 1 droit Kafka, et accès REST refusé');
  assert.match(todoOf(c, false, tr, String, (id) => id), /Write.*identifiants REST.*connect/);
});

test('a failed re-reading leaves the rights and says it', async () => {
  const { failedReading } = await import('../src/pages/security/reread.ts');
  const kept = { state: 'ok' } as never;
  assert.deepEqual(failedReading(kept, 'timeout'), { access: kept, stale: true });
  assert.equal(failedReading(null, 'timeout').stale, false);
});

test('the line of everyone is the one the server judged', async () => {
  const { tableAccounts } = await import('../src/pages/security/acl/model.ts');
  const of = (principal: string, kept: number) => ({ principal, acls: 2, acls_kept: kept }) as never;
  const r = { everyone: of('User:*', 0), accounts: [of('User:app', 1)] };
  assert.deepEqual(tableAccounts(r, false).map((a) => a.principal), ['User:*', 'User:app']);
  assert.deepEqual(tableAccounts(r, true).map((a) => a.principal), ['User:app']);
});
