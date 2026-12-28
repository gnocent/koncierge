// The column of the cluster chosen on the fleet: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { FleetItem, FleetSummary } from '../src/lib/api/home';
import type { Words } from '../src/pages/fleet/says.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { attention, checksPath, companions, faults, figures, later, others, resorbing, stateCell, unconfigured } = await import('../src/pages/fleet/detail.ts');
const { fr: board } = await import('../src/lib/i18n/fleetBoard.ts');
const { fr: home } = await import('../src/lib/i18n/home.ts');
const { fr: checks } = await import('../src/lib/i18n/checks.ts');
const fr = { ...home, ...checks, ...board };

const t = (key: string, vars: Record<string, string | number> = {}) => {
  const text = (fr as Record<string, string>)[key];
  assert.ok(text !== undefined, key);
  return text.replace(/\{(\w+)\}/g, (_, v) => String(vars[v]));
};
const w: Words = { t, tn: (key, n, vars) => t(`${key}.${n > 1 ? 'other' : 'one'}`, { n, ...vars }), title: (l) => `title ${l.kind}` };

const AT = Date.UTC(2026, 11, 23, 13, 42);
const item = (more: object = {}) =>
  ({ id: 'kafka-a', name: 'kafka-a', state: 'ok', counts: { severe: 0, warn: 0, info: 0, upcoming: 0 }, attention: 0, totals: { topics: 14, partitions: 200, groups: 11, offline: 0, under_replicated: 0, under_min_isr: 0 }, last_contact: AT, ...more }) as unknown as FleetItem;
const ids = (c: FleetItem, s: FleetSummary = {}, more: object = {}) => figures(c, s, { now: AT + 60_000, writable: true, info: 0, ...more }, w);
const value = (rows: ReturnType<typeof figures>, id: string) => rows.find((r) => r.id === id)?.value;

test('a cluster read says its figures, without what is null', () => {
  const rows = ids(item({ logical: { topics: 12, partitions: 177 } }), { replication: 3 });
  assert.deepEqual(rows.map((r) => r.id), ['topics', 'partitions', 'groups', 'brokers', 'version', 'read_at']);
  assert.equal(value(rows, 'topics'), '12');
  assert.equal(value(rows, 'partitions'), '177 × 3');
  assert.equal(value(ids(item(), { replication: 2.9 }), 'partitions'), '200 × 2,9');
  assert.equal(value(rows, 'read_at'), '13:42');
});

test('what is wrong, what is off the usual and what is closed are said', () => {
  const c = item({ name: 'Ventes', found: 'lines', totals: { topics: 1, partitions: 3, groups: 0, offline: 2, under_replicated: 0, under_min_isr: 1 } });
  const rows = ids(c, { leaders_off: 7.4, version: '3.9', storage: { used: 1024 ** 3, total: 4 * 1024 ** 3 } }, { writable: false, info: 3 });
  assert.deepEqual(rows.map((r) => r.id), ['topics', 'partitions', 'groups', 'brokers', 'offline', 'under_min_isr', 'leaders_off', 'disks', 'version', 'id', 'info', 'access', 'found', 'read_at']);
  assert.equal(rows.find((r) => r.id === 'offline')?.tone, 'bad');
  assert.equal(value(rows, 'leaders_off'), '7,4 %');
  assert.equal(value(rows, 'disks'), '25 %');
  assert.equal(rows.find((r) => r.id === 'disks')?.title, '1 Gio sur 4 Gio');
  assert.equal(value(rows, 'info'), '3 points');
});

test('a lost cluster dates its last reading and its last attempt; one never reached has no figure', () => {
  const lost = ids(item({ state: 'unreachable', summary_at: AT - 2 * 86_400_000, attempt_at: AT }));
  assert.match(value(lost, 'read_at')!, /21\/12/);
  assert.equal(lost.find((r) => r.id === 'read_at')?.tone, 'bad');
  assert.equal(value(lost, 'attempt'), '13:42');
  assert.deepEqual(ids(item({ state: 'never', attempt_at: AT, last_contact: undefined })).map((r) => r.id), ['attempt']);
});

test('before its first reading a cluster has no figure, not zeros', () => {
  const first = ids(item({ state: 'reading', totals: { topics: 0, partitions: 0, groups: 0, brokers: 0 }, last_contact: undefined }), {}, { writable: false });
  assert.deepEqual(first.map((r) => r.id), ['access']);
});

test('the longest catch-up, and how many others', () => {
  const r = (group: string, eta_ms: number) => ({ group, eta_ms, lag: 1 });
  assert.equal(resorbing({}, w), null);
  assert.deepEqual(resorbing({ resorbing: [r('a', 60_000), r('b', 4_800_000)] }, w), { group: 'b', text: 'En résorption : absorbé dans 1 h 20', more: '+ 1' });
  assert.equal(resorbing({ resorbing: [r('a', 60_000)], resorbing_more: 0 }, w)?.more, '');
});

test('the points of the clusters shown: counted by the counts, listed without what informs', () => {
  const counts = (severe: number, warn: number) => ({ severe, warn, info: 4, upcoming: 0 });
  const items = [item({ counts: counts(1, 1), attention: 2 }), item({ id: 'b', name: 'b', state: 'never', counts: counts(0, 0), attention: 0 })];
  const a = (cluster: string, kind: string, level: string, more: object = {}) => ({ id: `${cluster}/${kind}`, cluster, kind, level, severity: level, total: 1, ...more });
  const list = [a('kafka-a', 'disk_full', 'severe'), a('b', 'cluster_never', 'warn'), a('b', 'collection_failed', 'warn'), a('kafka-a', 'growing_lag', 'warn'), a('kafka-a', 'no_reader', 'info'), a('gone', 'disk_full', 'warn')];
  const got = attention(items, { items: list, total: list.length } as never, w);
  assert.equal(got.n, 3);
  assert.equal(got.cut, false);
  assert.deepEqual(got.entries.map((e) => e.a.kind), ['disk_full', 'cluster_never', 'growing_lag']);
  assert.equal(got.entries[1].point.text, 'Jamais joint depuis sa déclaration');
  assert.equal(attention(items, { items: list, total: 500 } as never, w).cut, true);
});

test('two or three points of the others, by what the one chosen says', () => {
  const entries = Array.from({ length: 9 }, (_, i) => ({ c: item({ id: i ? 'b' : 'a' }), a: {}, point: {} })) as never[];
  assert.equal(others(entries, 'a', 0).length, 3);
  assert.equal(others(entries, 'a', 1).length, 3);
  assert.equal(others(entries, 'a', 7).length, 2);
});

test('connect, the registry and the configuration are said, and a lost cluster invents none', () => {
  const morning = { failed: false, answer: { at: AT, clusters: [{ id: 'kafka-a', state: 'online', config: { at: AT - 60_000, severe: 1, warn: 2, info: 0, unjudged: 0 } }] } } as never;
  const rows = companions(item(), { connect: { clusters: 1, unread: 0, unreachable: 0, connectors: 4, failed: 0 } }, morning, w);
  assert.deepEqual(rows.map((r) => r.id), ['connect', 'registry', 'config']);
  assert.equal(value(rows, 'connect'), '4 connecteurs');
  assert.equal(value(rows, 'registry'), 'non configuré');
  assert.ok(value(rows, 'config')?.startsWith('1 '));
  assert.deepEqual(rows.filter((r) => !r.quiet).map((r) => r.id), ['config']);
  assert.deepEqual(companions(item({ state: 'unreachable' }), {}, { failed: false, answer: null }, w), []);
  assert.deepEqual(companions(item({ state: 'never' }), {}, { failed: true, answer: null }, w).map((r) => r.id), ['config']);
});

const day = (cfg: object) => ({ failed: false, answer: { at: AT, clusters: [{ id: 'kafka-a', state: 'online', config: { at: AT - 60_000, severe: 0, warn: 0, info: 0, unjudged: 0, ...cfg } }] } }) as never;
const down = { connect: { clusters: 1, unread: 0, unreachable: 1, connectors: 0, failed: 0 }, registry: { state: 'unreachable' } } as unknown as FleetSummary;

test('the grey line of a cluster names what is in default, and what a point already says is left to the point', () => {
  assert.equal(faults(item(), down, day({ severe: 1 }), [], w), 'Configuration, Connect, registre en défaut');
  assert.equal(faults(item(), down, day({ warn: 2 }), [{ kind: 'registry_unreachable', severity: 'warn' }] as never, w), 'Configuration, Connect en défaut');
  assert.equal(faults(item(), { registry: { state: 'not_started' } } as never, day({}), [], w), 'Registre en défaut');
  // Sound, for information only, or not read: no default is said.
  assert.equal(faults(item(), { registry: { state: 'ok' } } as never, day({ info: 3, unjudged: 2 }), [], w), null);
  assert.equal(faults(item(), {}, { failed: true, answer: null }, [], w), null);
});

test('what comes later is said of a cluster that has some, on a card as in a bubble', () => {
  assert.equal(later(item({ counts: { severe: 0, warn: 0, info: 0, upcoming: 2 } }), w), '2 à venir');
  assert.equal(later(item(), w), '');
});

test('the finding of the configuration leads to the checks of the cluster, a sound one leads nowhere', () => {
  assert.equal(checksPath(item(), day({ warn: 1 }), w), '/c/kafka-a/checks');
  assert.equal(checksPath(item(), day({ unjudged: 1 }), w), '/c/kafka-a/checks');
  assert.equal(checksPath(item(), day({}), w), null);
  assert.equal(checksPath(item({ id: 'a b' }), { failed: false, answer: null }, w), null);
});

test('a cluster without Connect or registry says so, only when it is read today', () => {
  const none = {} as FleetSummary;
  assert.equal(unconfigured(item(), none, w), 'Connect, Registre : non configuré');
  assert.equal(unconfigured(item(), { connect: { connectors: 1 } } as FleetSummary, w), 'Registre : non configuré');
  assert.equal(unconfigured(item({ state: 'unreachable' }), none, w), null);
  assert.equal(unconfigured(item(), undefined, w), null);
});

test('the cell of the state counts the grey line', () => {
  assert.equal(stateCell([], null), null);
  assert.equal(stateCell([], 'Connect en défaut'), 'Connect en défaut');
  assert.equal(stateCell(['2 brokers arrêtés'], 'Connect en défaut'), '2 brokers arrêtés + 1');
});

test('the detail says the brokers, the racks and the versions the brokers run, a dash when none was read', () => {
  const c = item({ totals: { topics: 1, partitions: 2, groups: 3, brokers: 4 } });
  const rows = ids(c, {}, { topology: { racks: [{ name: 'a', hosts: [] }, { name: 'b', hosts: [] }] } });
  assert.equal(value(rows, 'brokers'), '4');
  assert.equal(value(rows, 'racks'), '2');
  assert.equal(value(rows, 'version'), '–');
  assert.equal(value(ids(c, { kafka: ['4.0.1', '3.9.1'], version: '3.9-IV0' }), 'version'), '4.0.1, 3.9.1');
  assert.equal(ids(c, { kafka: ['3.9.1'], version: '3.9-IV0' }).find((r) => r.id === 'version')?.title, 'metadata.version 3.9-IV0');
  // The level of the metadata alone is not the version the brokers run.
  assert.equal(value(ids(c, { version: '3.9-IV0' }), 'version'), '–');
});

test('a cluster without a rack says so; one not yet read says nothing of its racks', () => {
  assert.equal(value(ids(item(), {}, { topology: { racks: [{ name: '', hosts: [] }] } }), 'racks'), 'sans rack');
  assert.equal(value(ids(item()), 'racks'), undefined);
});
