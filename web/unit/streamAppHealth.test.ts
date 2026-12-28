// The five checks of the page of a Streams application: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StreamApp } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { health } = await import('../src/pages/stream/health.ts');
const { detail } = await import('../src/pages/stream/detail.ts');
const { fr } = await import('../src/lib/i18n/streamApp.ts');
const draw = await import('../src/lib/i18n/streamsDraw.ts');
const eco = await import('../src/lib/i18n/ecosystem.ts');

const catalogue = { ...eco.fr, ...draw.fr, ...fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const NOW = 2_000_000_000_000;
const rep = (n: number) => `app-KSTREAM-AGGREGATE-000000000${n}-repartition`;
const store = (name: string) => ({ name, changelog: `app-${name}-changelog` });
const app = (o: Partial<StreamApp> = {}) => ({
  at: NOW, now_ms: NOW, live: true, name: 'app', findings: [], checks: [], anomalies: [],
  stores: [store('a-store'), store('b-store')], repartitions: [{ topic: rep(4) }, { topic: rep(9) }],
  kept_state: { total: 1, copies_min: 3, copies_max: 3, stores: [{ ...store('a-store'), copies: 3 }, { ...store('b-store'), copies: 3 }] },
  instances: { known: true, items: [{ id: 'a', host: 'h1' }, { id: 'b', host: 'h2' }], before: { state: 'stable', count: 2 } }, ...o,
} as unknown as StreamApp);
const of = (o: Partial<StreamApp> = {}) => health(app(o), words);
const plain = (s: string) => s.replace(/\s/g, ' ');
const read = (o: Partial<StreamApp> = {}) => of(o).checks.map((c) => [c.id, c.level, c.say.map(plain).join(' / '), c.items.map((i) => (i.ok ? 'v' : 'x')).join('')]);

test('all judged and well: five checks, a sign per element', () => {
  assert.deepEqual(read(), [
    ['copies', 'ok', '2 sur 2 en 3 copies', 'vv'], ['compaction', 'ok', '2 sur 2', 'vv'], ['purge', 'ok', '2 sur 2', 'vv'],
    ['reader', 'ok', '2 sur 2', 'vv'], ['instances', 'ok', '2 sur 2', 'vv'],
  ]);
});

test('what is wrong is named, element by element', () => {
  const r = read({
    checks: [{ check: 'one_copy', topic: 'app-b-store-changelog', copies: 3 }, { check: 'not_compacted', topic: 'app-a-store-changelog' }, { check: 'repart_stuck', topic: rep(9), value: 2 ** 30 }],
    anomalies: [{ topic: rep(4), group: 'audit', lag: 1 }],
    findings: [{ code: 'instances_left', level: 'warn', count: 1, before: 3, since: NOW - 3_600_000 }],
  } as never);
  assert.deepEqual(r.map((c) => [c[0], c[1], c[3]]), [['copies', 'bad', 'vx'], ['compaction', 'warn', 'xv'], ['purge', 'warn', 'vx'], ['reader', 'warn', 'xv'], ['instances', 'warn', 'xvv']]);
  assert.equal(r[0][2], 'b-store / n’a qu’une copie, pas trois');
  assert.equal(r[1][2], 'a-store / garde ses vieilles valeurs');
  assert.equal(r[2][2], 'repartition 0009 : + 1 Gio / rien purgé en 24 h');
  assert.equal(r[3][2], 'audit / lit aussi repartition 0004');
  assert.match(String(r[4][2]), /^1 de moins \/ depuis /);
});

test('checks not judged: hatched, and the single reader is judged all the same', () => {
  const r = of({ checks: null, anomalies: [{ topic: rep(4), group: 'audit', lag: 1 }], instances: { known: true, items: [], before: { state: 'absent', count: 0 } } } as never);
  assert.deepEqual(r.checks.map((c) => [c.id, c.level]), [['copies', null], ['compaction', null], ['purge', null], ['reader', 'warn'], ['instances', 'bad']]);
  assert.equal(r.why, 'pas jugés : reconnue par ses noms seulement');
  assert.equal(of({ checks: null, live: false } as never).why, 'pas relevé à cette date');
  assert.equal(of({ checks: null, computing: true }).why, 'en calcul');
});

test('no repartition topic: a single tile says none', () => {
  assert.deepEqual(read({ repartitions: [] }).map((c) => c[0]), ['copies', 'compaction', 'repartition', 'instances']);
  assert.equal(read({ repartitions: [] })[2][2], 'aucun : rien à purger, / rien à se partager');
});

test('members refused: not judged, never no instance', () => {
  const r = read({ instances: { known: false, why: 'describe_denied', items: null, before: { state: 'unknown', count: 0 } } } as never);
  assert.equal(r[4][1], null);
  assert.notEqual(r[4][2], 'aucune ne tourne');
});

test('the bubble and the column say since when nothing is purged, who decides and on how many brokers', () => {
  const o = {
    checks: [
      { check: 'one_copy', topic: 'app-b-store-changelog', brokers: [1, 2, 3] }, { check: 'not_compacted', topic: 'app-a-store-changelog' },
      { check: 'repart_stuck', topic: rep(9), value: 2 ** 30, since: NOW - 90_000_000 },
    ],
    sources: [], subtopologies: [],
  } as never;
  const says = of(o).checks.flatMap((c) => c.items.map((i) => plain(i.say ?? ''))).filter(Boolean);
  assert.equal(says.length, 3);
  assert.match(says[0], /^b-store .*3 brokers$/);
  assert.equal(says[1], 'a-store : jamais compacté : à décider avec l’équipe');
  assert.match(says[2], /^repartition 0009 : début immobile depuis /);
  const rows = (kind: 'rep' | 'store', key: string) => detail(app(o), { kind, key }, words)!.rows.map((r) => plain(`${r.label} ${r.value}`)).join(' | ');
  assert.match(rows('rep', rep(9)), /Purge début immobile depuis .* \| Fin \+ 1 Gio/);
  assert.match(rows('store', 'a-store'), /Compaction jamais compacté : à décider avec l’équipe/);
  assert.match(rows('store', 'b-store'), /Réparti sur 3 brokers/);
});

test('a store whose copies are not known is never green, and is told', () => {
  const kept = { total: 1, complete: false, copies_min: 3, copies_max: 3, stores: [{ ...store('a-store'), copies: 3 }] };
  const c = of({ kept_state: kept } as never).checks[0];
  assert.deepEqual(c.items.map((i) => !!i.unknown), [false, true]);
  assert.deepEqual(c.say.map(plain), ['1 sur 2', '1 état pas mesuré']);
  assert.equal(c.level, null);
  const none = of({ kept_state: undefined } as never).checks[0];
  assert.deepEqual([none.level, none.items.every((i) => i.unknown), none.say.length > 0], [null, true, true]);
  // One copy found beside it: the fault is said, the unknown one stays unknown.
  const bad = of({ kept_state: kept, checks: [{ check: 'one_copy', topic: 'app-a-store-changelog', copies: 3 }] } as never).checks[0];
  assert.deepEqual([bad.level, bad.items.map((i) => !!i.unknown)], ['bad', [false, true]]);
});
