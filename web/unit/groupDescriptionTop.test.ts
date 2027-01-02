// The verdict and the figures at the head of the Description tab, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { memberShare } = await import('../src/lib/memberShare.ts');
const { topline } = await import('../src/pages/group/description/top.ts');
const { fr, en } = await import('../src/lib/i18n/groupDescription.ts');
const groups = await import('../src/lib/i18n/groups.ts');
const catalogue = { ...groups.fr, ...fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
// Like the real one, `tn` puts the number it receives in `n`.
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const AT = 2_000_000;
type P = { m?: number; topic?: string; past?: number; rate?: number };
interface O { members?: number; summary?: object; extra?: object; group?: object; access?: object | null; accessDeclared?: boolean; at?: number; narrow?: boolean }
function top(parts: P[], o: O = {}) {
  const n = o.members ?? 2;
  const members = Array.from({ length: n }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.0.${i}`, assigned: {} }));
  const positions = parts.map((p, j) => ({ topic: p.topic ?? 't', partition: j, member: p.m === undefined ? undefined : `m${p.m}`, leader: 1, produced: 4, rate: p.rate ?? 4, lag: 0, behind: 0, beyond_end: p.past, last_advance: (AT - 3600) * 1000 }));
  const detail = { at: AT * 1000, summary: { name: 'g', type: 'classic', protocol: 'roundrobin', ...o.summary }, group: { name: 'g', state: 'Stable', members, ...o.group }, positions, positions_total: parts.length, brokers: [{ id: 1, rack: 'a' }], roles: {}, balance: { state: 'balanced', members: [] }, ...o.extra } as unknown as GroupDetail;
  const model = groupModel({ detail, grids: {}, at: AT * 1000 });
  return topline({ model, share: memberShare(detail), group: detail, access: o.access as never, accessDeclared: o.accessDeclared, at: o.at, narrow: !!o.narrow, words });
}
const said = (r: ReturnType<typeof top>) => [r.verdict.niveau, r.verdict.nom, r.verdict.texte];
const item = (r: ReturnType<typeof top>, id: string) => r.items.find((i) => i.id === id)!;
const read = (id: string, ...rights: string[]) => ({ principal: id, rights: rights.map((operation) => ({ operation, effect: 'allow', acls: [] })) });
const two: P[] = [{ m: 0 }, { m: 1 }];

test('no member: the partitions no one reads, in red', () => {
  assert.deepEqual(said(top([{}, {}], { members: 0 })), ['bad', 'Aucun membre', '2 partitions, personne ne les lit']);
  assert.equal(top([{}], { members: 0 }).verdict.texte, '1 partition, personne ne la lit');
});

test('partitions that wait for their reader, amber; named up to three', () => {
  assert.deepEqual(said(top([{ m: 0 }, {}])), ['warn', 'p1 attend son lecteur', '2 membres sur 2 machines']);
  assert.equal(top([{ m: 0 }, {}, {}]).verdict.nom, 'p1 et p2 attendent leur lecteur');
  assert.equal(top([{ m: 0 }, {}, {}, {}, {}]).verdict.nom, '4 partitions attendent leur lecteur');
});

test('a topic nothing reads any more, red', () => {
  assert.deepEqual(said(top([{ m: 0, topic: 'a', past: 5, rate: 0 }, { m: 1, topic: 'b' }])), ['bad', '1 topic sur 2 n’est pas lu', '2 membres sur 2 machines']);
  assert.equal(top([{ m: 0, past: 5, rate: 0 }, { m: 1, past: 5, rate: 0 }]).verdict.nom, 'Aucun topic n’est lu');
});

test('members without a partition while there are enough, amber', () => {
  assert.deepEqual(said(top([{ m: 0 }, { m: 0 }, { m: 0 }], { members: 3 })), ['warn', '2 membres sur 3 sans partition', 'un seul membre lit les 3 partitions']);
  assert.equal(top([{ m: 0 }], { members: 3 }).verdict.niveau, 'note');
});

test('else neutral: how many, stable, what is read; narrow says it shorter', () => {
  assert.deepEqual(said(top(two)), ['note', '2 membres sur 2 machines', 'stable, 1 topic lu, 2 partitions']);
  assert.equal(top(two, { group: { state: 'Empty' } }).verdict.texte, '1 topic lu, 2 partitions');
  assert.equal(top(two, { narrow: true }).verdict.nom, '2 membres, 2 machines');
});

test('protocol: with its strategy, or the epoch of KIP-848', () => {
  assert.deepEqual([item(top(two), 'protocol').valeur, item(top(two), 'protocol').libelle], ['classic, roundrobin', 'protocole et stratégie']);
  const next = item(top(two, { summary: { type: 'consumer', protocol: 'uniform' }, group: { assignment_epoch: 42 } }), 'protocol');
  assert.deepEqual([next.valeur, next.libelle, next.testid], ['consumer, uniform', 'KIP-848, à l’époque 42', 'group-identity-epoch']);
  assert.equal(item(top(two, { narrow: true }), 'protocol').valeur, 'roundrobin');
});

test('session: one, different from a member to another, long, or not told', () => {
  const of = (timeouts: object) => item(top(two, { extra: { timeouts } }), 'session');
  const same = of({ m0: { session_ms: 45_000, rebalance_ms: 300_000 }, m1: { session_ms: 45_000, rebalance_ms: 300_000 } });
  assert.deepEqual([same.valeur, same.libelle, same.bulle], ['45 s de session', 'rééquilibrage ≤ 5 min', undefined]);
  assert.equal(of({ m0: { session_ms: 10_000 }, m1: { session_ms: 45_000 } }).valeur, '10 à 45 s de session');
  assert.match(of({ m0: { session_ms: 600_000, session_high: true } }).bulle!, /session long/);
  assert.equal(item(top(two), 'session'), undefined);
});

test('validation: every, what would be read again, or unknown with its reason', () => {
  const of = (summary: object, o: O = {}) => item(top(two, { ...o, summary }), 'reprocess');
  const known = of({ reprocess: { every_ms: 5000, messages: 149, at: 0 } });
  assert.deepEqual([known.valeur, known.libelle, known.testid], ['valide toutes les 5 s', '149 relus après un arrêt brutal', 'group-reprocess']);
  assert.equal(of({ reprocess: { every_ms: 5000, messages: 0, at: 0 } }).libelle, 'aucun relu après un arrêt brutal');
  const unknown = of({ reprocess_reason: 'unseen' });
  assert.deepEqual([unknown.valeur, unknown.indisponible], ['–', true]);
  assert.match(unknown.bulle!, /Moins de deux validations/);
  const idle = of({ reprocess_reason: 'idle' });
  assert.match(idle.valeur, /^depuis \d\d:\d\d$/);
  // Two members and nothing unread: a quiet topic is no fault.
  assert.equal(idle.niveau, undefined);
});

test('team: its name, or none', () => {
  assert.equal(item(top(two), 'team').valeur, 'Aucune ↗');
  assert.equal(item(top(two, { summary: { team: 'data' } }), 'team').valeur, 'data ↗');
});

test('accounts: read or not; who can read', () => {
  const of = (access: object | null) => item(top(two, { access }), 'access');
  assert.deepEqual([of(null).valeur, of(null).indisponible], ['–', true]);
  const some = of({ principals: [read('a', 'Read'), read('b', 'Describe')] });
  assert.deepEqual([some.valeur, some.libelle], ['2 comptes ↗', '1 sur 2 peut lire']);
  assert.equal(of({ principals: [read('a', 'Read')] }).libelle, 'peut lire');
  assert.equal(of({ principals: [read('a', 'Describe')] }).libelle, 'aucun ne peut lire');
  assert.equal(of({ principals: [], no_acl: true, fallback: 'allow' }).libelle, 'tous peuvent lire');
  const declared = item(top(two, { access: { principals: [], no_acl: true, fallback: 'deny' }, accessDeclared: true }), 'access');
  assert.equal(declared.libelle, 'aucun ne peut lire, déclaré');
  assert.ok(declared.bulle);
});

test('a past date: neither validation nor accounts', () => {
  const r = top(two, { at: AT * 1000, access: { principals: [] } });
  for (const id of ['reprocess', 'access']) assert.deepEqual([item(r, id).valeur, item(r, id).libelle], ['–', 'connu en direct seulement']);
});

test('coordinator lost and no member known: grey', () => {
  const r = top([{}, {}], { members: 0, extra: { coord_lost: { since: 0, cause: 'x' } } });
  assert.deepEqual(said(r), ['mute', 'Membres inconnus', 'le coordinateur est perdu']);
});

test('the two languages have the same variables, and no « ; » in a phrase', () => {
  const vars = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
  for (const [key, value] of Object.entries(fr)) {
    assert.deepEqual(vars((en as Record<string, string>)[key]), vars(value), key);
    assert.ok(!value.includes(';'), key);
  }
});

test('a manual consumer group: the undeclared reader, its last committed position, no session', () => {
  const r = top([{}, {}], { members: 0, summary: { coordination: 'manual', active: 'active', type: 'classic', protocol: '' }, group: { state: 'Empty' } });
  assert.equal(r.verdict.niveau, 'note');
  assert.equal(r.verdict.nom, '?gd.undeclared');
  assert.equal(item(r, 'protocol').valeur, 'classic, manuel');
  assert.equal(item(r, 'reprocess').libelle, 'dernière position validée');
  assert.equal(r.items.some((i) => i.id === 'session'), false);
  assert.equal(top([{}], { members: 0, summary: { coordination: 'manual', active: 'unknown' } }).verdict.niveau, 'mute');
});
