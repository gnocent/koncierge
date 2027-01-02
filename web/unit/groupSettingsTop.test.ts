// The verdict and the figures at the head of the Settings tab, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { AccessFacts } from '../src/pages/group/settings/access.ts';
import type { WatchFacts } from '../src/pages/group/settings/watch.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { toplineAlerts, toplineAccess } = await import('../src/pages/group/settings/top.ts');
const { fr, en } = await import('../src/lib/i18n/groupSettings.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
// As the real one: `n` is replaced by the number given.
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const rules = (n: number, o = {}) => Array.from({ length: n }, () => ({ true: false, silence: null, since: 10_000, ...o }));
const watched = (o: object = {}) => ({ ringing: [], over: [], watching: rules(6), idle: [], unmeasured: [], off: rules(4), created: [], wait: null, lastRead: null, ...o }) as unknown as WatchFacts;
const alerts = (o: object = {}) => toplineAlerts({ facts: watched(o), words });
const said = (r: ReturnType<typeof alerts>) => [r.verdict.niveau, r.verdict.nom, r.verdict.texte];
const tiles = (r: ReturnType<typeof alerts>) => r.items.map((i) => [i.id, i.valeur, i.libelle]);

test('ringing: after the lag began, silenced, after the last read, or alone', () => {
  const r = alerts({ ringing: rules(1), wait: 10_860 });
  assert.deepEqual(said(r), ['bad', '1 alerte sonne', '3 h 01 après le début du retard']);
  assert.deepEqual(tiles(r), [['watching', '6', 'règles veillent, calmes'], ['off', '4', 'règles coupées ici'], ['created', 'aucune', 'règle créée pour lui']]);
  assert.equal(r.items[0].testid, 'group-settings-watching');
  assert.deepEqual(said(alerts({ ringing: rules(2, { silence: {} }), wait: 60 })), ['bad', '2 alertes sonnent', 'sous silence, personne n’est prévenu']);
  assert.match(alerts({ ringing: rules(1), lastRead: 10_000 - 7200 }).verdict.texte, /^2 h.* après la dernière lecture$/);
  assert.equal(alerts({ ringing: rules(1, { since: null }) }).verdict.texte, 'sur ce consumer group');
});

test('past its threshold and not rung, with Koncierge just started or not', () => {
  assert.deepEqual(said(alerts({ over: [{ started: 5 }] })), ['warn', '1 règle dépassée', 'pas encore sonné : Koncierge vient de démarrer']);
  assert.equal(alerts({ over: [{ started: null }] }).verdict.texte, 'pas encore sonné');
});

test('nothing rings: calm, a rule cut here is true, or nothing judged', () => {
  assert.deepEqual(said(alerts()), ['ok', 'Rien ne sonne', 'aucune alerte ouverte sur ce consumer group']);
  const hot = alerts({ off: [...rules(3), ...rules(1, { true: true })], idle: rules(2), unmeasured: rules(1), created: rules(1) });
  assert.equal(hot.verdict.texte, 'mais une règle coupée ici est dépassée');
  assert.deepEqual(tiles(hot), [['watching', '6', 'règles veillent, 2 sans objet'], ['off', '4', 'règles coupées ici, une dépassée'], ['created', '1', 'règle créée pour lui'], ['unmeasured', '1', 'règle pas encore mesurée']]);
  assert.equal(hot.items[1].niveau, 'warn');
  assert.equal(alerts({ off: rules(3, { true: true }) }).items[1].libelle, 'règles coupées ici, 3 dépassées');
  assert.deepEqual(said(alerts({ watching: [], unmeasured: rules(2) })), ['mute', 'Rien ne sonne', 'les règles ne sont pas encore évaluées']);
});

test('a rule not measured takes the green away', () => {
  assert.deepEqual(said(alerts({ unmeasured: rules(2) })), ['mute', 'Rien ne sonne', '2 règles pas encore mesurées']);
  assert.equal(alerts({ off: rules(1, { true: true }), unmeasured: rules(1) }).verdict.niveau, 'mute');
});

const account = (name: string, ...ops: string[]) => ({ principal: `User:${name}`, everyone: name === '*', ops: Object.fromEntries(['Read', 'Describe', 'Delete'].map((o) => [o, { state: ops.includes(o) ? 'allow' : 'none' }])) });
const acc = (o: object = {}) => toplineAccess({ facts: { unread: null, accounts: [account('app-2', 'Read', 'Describe'), account('ops', 'Describe')], truncated: false, supers: { list: ['User:admin', 'User:k'] }, noAcl: false, others: 'deny', ...o } as unknown as AccessFacts, words });

test('access: declared super users say so', () => {
  assert.equal(acc({ supers: { list: ['User:k'], declared: { by: 'alice', at: 1 } } }).items[2].libelle, 'déclaré, passe outre les ACL');
  assert.equal(acc({ supers: { list: ['User:k', 'User:j'], declared: { by: 'alice', at: 1 } } }).items[2].libelle, 'déclarés, passent outre les ACL');
});

test('access: who reads, who sees, who deletes, the super users', () => {
  const r = acc();
  assert.deepEqual(said(r), ['note', '1 compte peut lire', 'app-2, par ACL']);
  assert.deepEqual(tiles(r), [['see', '1', 'peut voir son retard, sans lire'], ['remove', 'aucun', 'ne peut le supprimer par ACL'], ['supers', '2 super.users', 'passent outre les ACL']]);
  assert.deepEqual(said(acc({ accounts: [account('ops', 'Describe')] })), ['warn', 'Aucun compte ne peut lire', 'hors super.users']);
  assert.equal(acc({ accounts: [account('*', 'Read')] }).verdict.nom, 'Tout compte peut lire');
  assert.equal(acc({ accounts: ['a', 'b', 'c', 'd', 'e'].map((n) => account(n, 'Read')) }).verdict.texte, 'a, b, c et 2 autres, par ACL');
  assert.equal(acc({ truncated: true }).items[0].valeur, 'au moins 1');
});

test('access: a list cut with no reader found says nothing of who reads', () => {
  const r = acc({ truncated: true, accounts: [account('ops', 'Describe')] });
  assert.deepEqual(said(r), ['mute', 'Accès non connus', '1 compte lu, la liste est coupée']);
});

test('access not read: a dash and its reason, never 0', () => {
  const r = acc({ unread: { state: 'denied' }, accounts: [], supers: null });
  assert.deepEqual(said(r), ['mute', 'Accès non lus', 'Koncierge n’a pas le droit de les lire']);
  assert.deepEqual(r.items.map((i) => [i.valeur, i.indisponible, !!i.bulle]), Array(3).fill(['–', true, true]));
  assert.equal(acc({ supers: { list: null } }).items[2].valeur, '–');
});

test('no ACL: what allow.everyone.if.no.acl.found says', () => {
  const no = (others: string) => acc({ noAcl: true, accounts: [], others });
  assert.deepEqual([no('allow').verdict.nom, no('allow').items[0].valeur], ['Tout compte peut lire', 'tous']);
  assert.deepEqual([no('deny').verdict.nom, no('deny').items[1].valeur], ['Aucun compte ne peut lire', 'aucun']);
  assert.deepEqual([no('unknown').verdict.niveau, no('unknown').items[0].valeur], ['mute', '–']);
});

test('no ACL: a default that was declared is not said as one read from the brokers', () => {
  const no = (others: string) => acc({ noAcl: true, accounts: [], others, othersDeclared: { by: 'sofia', at: 1 } }).verdict.texte;
  assert.deepEqual([no('allow'), no('deny')], ['aucune ACL, défaut déclaré ouvert par sofia', 'aucune ACL, défaut déclaré fermé par sofia']);
});

test('every key the file asks for exists, in both languages, and no short sentence has a semicolon', () => {
  assert.deepEqual(Object.keys(en).sort(), Object.keys(fr).sort());
  for (const v of [...Object.values(fr), ...Object.values(en)]) assert.ok(!v.includes(';'), v);
});
