// The verdict and the figures at the head of the Members tab, one case after the other: `npm run test:unit`.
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
const { work } = await import('../src/pages/group/members/work.ts');
const { topline } = await import('../src/pages/group/members/top.ts');
const { fr, en } = await import('../src/lib/i18n/groupMembersTab.ts');

const groups = await import('../src/lib/i18n/groups.ts');
const catalogue = { ...groups.fr, ...fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const AT = 2_000_000;
type P = { m?: number; produced?: number | null; read?: number; lag?: number; late?: boolean };
function top(n: number, parts: P[], o: { balance?: string; readings?: object[]; epoch?: number; members?: Record<number, object>; over?: boolean; events?: object[]; narrow?: boolean; wide?: boolean; volume?: Parameters<typeof topline>[0]['volume']; lost?: number; level?: object } = {}) {
  const held = (i: number) => ({ t: parts.flatMap((p, j) => (p.m === i ? [j] : [])) });
  const members = Array.from({ length: n }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.0.${i}`, assigned: held(i), ...(o.epoch !== undefined ? { member_epoch: o.epoch, target: held(i) } : {}), ...o.members?.[i] }));
  const positions = parts.map((p, j) => ({ topic: 't', partition: j, member: p.m === undefined ? undefined : `m${p.m}`, leader: 1 + j, produced: p.produced === null ? undefined : (p.produced ?? 4), rate: p.read ?? (p.produced === null ? undefined : (p.produced ?? 4)), lag: p.lag ?? 0, lost: p.m === undefined ? (o.lost ?? 0) : 0, behind: p.late ? 600_000 : 0, last_advance: (AT - 3600) * 1000 }));
  const detail = { at: AT * 1000, ...(o.readings ? { readings: o.readings } : {}), summary: { name: 'g', ...(o.level ? { level: o.level } : {}), ...(o.over ? { rebalances: { over: true } } : {}) }, group: { name: 'g', state: 'Stable', members, ...(o.epoch !== undefined ? { assignment_epoch: o.epoch } : {}) }, positions, positions_total: parts.length, brokers: parts.map((_, j) => ({ id: 1 + j, rack: 'a' })), roles: {}, balance: { state: o.balance ?? 'balanced', members: [] } } as unknown as GroupDetail;
  const model = groupModel({ detail, grids: {}, at: AT * 1000 });
  const share = memberShare(detail);
  const events = (o.events ?? []) as never;
  return topline({ model, share, group: detail, events, narrow: !!o.narrow, wide: !!o.wide, volume: o.volume, work: work({ model, share, group: detail, events }), words });
}
const said = (r: ReturnType<typeof top>) => [r.verdict.niveau, r.verdict.nom, r.verdict.texte];
const tiles = (r: ReturnType<typeof top>) => r.items.map((i) => [i.id, i.valeur, i.libelle]);

test('no member: what waits, what is erased, what is produced', () => {
  const r = top(0, [{ lag: 100 }, { lag: 50 }], { lost: 10 });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['bad', 'Aucun membre']);
  assert.match(r.verdict.texte, /^depuis \d\d:\d\d$/);
  assert.deepEqual(r.items.map((i) => [i.id, i.valeur]), [['partitions', '2 partitions'], ['unread', '130'], ['erased', '20'], ['produced', '8 msg/s']]);
  assert.equal(r.items[0].testid, 'group-members-partitions');
});

test('KIP-848 that converges: who blocks whom, the partition without reader, since when', () => {
  const r = top(2, [{ m: 0 }, { m: 0 }], { epoch: 7, members: { 0: { member_epoch: 6, to_give_up: { t: [1] } }, 1: { target: { t: [1] } } }, events: [{ type: 'group_members_changed', ts_hi: (AT - 60) * 1000, details: { joined: ['m1'] } }] });
  assert.deepEqual(said(r), ['warn', 'app-0 bloque app-1', '1 membre sur 2 à l’époque 7']);
  assert.deepEqual(r.items.map((i) => i.id), ['waiting', 'since', 'produced', 'brokers']);
  assert.equal(r.items[0].valeur, 'p1 sans lecteur');
  assert.ok(r.verdict.bulle);
});

test('none keeps up', () => {
  const r = top(2, [{ m: 0, late: true, read: 2 }, { m: 1, late: true, read: 2 }]);
  assert.deepEqual(said(r), ['bad', 'Aucun membre ne suit', 'chacun lit 50 % de sa part']);
  assert.deepEqual(tiles(r)[0], ['reads', 'lisent 4 sur 8', 'msg/s, à eux tous']);
  assert.ok(r.items.length <= 4);
  // Each reads its share and all are late: what they read is not at fault.
  const all = top(2, [{ m: 0, late: true, read: 4 }, { m: 1, late: true, read: 4 }]);
  assert.deepEqual([...said(all), all.items[0].niveau], ['bad', 'Tous ont du retard', 'chacun lit 100 % de sa part', undefined]);
});

test('some do not keep up: the sharing is not the cause, the busiest keeps up; « égale » is said on a wide drawing only', () => {
  const parts = [{ m: 0, late: true, read: 2 }, { m: 1, produced: 6 }, { m: 2 }];
  const r = top(3, parts);
  assert.equal(top(3, parts, { wide: true }).items[2].libelle, 'msg/s produits pour chacun, part égale 4,7');
  assert.deepEqual(said(r), ['bad', '1 membre sur 3 ne suit pas', 'le partage n’est pas en cause']);
  assert.deepEqual(tiles(r).slice(0, 3), [['reads', 'lit 2 sur 4', 'msg/s, app-0'], ['busiest', 'app-1 suit', 'le plus chargé : 6 msg/s'], ['load', 'de 4 à 6', 'msg/s produits pour chacun, part 4,7']]);
  assert.equal(top(3, parts, { balance: 'unbalanced' }).verdict.texte, 'et le travail est inégalement partagé');
});

test('a lag has the colour of the pill of the consumer group: amber where it is amber', () => {
  const tones = (r: ReturnType<typeof top>) => [r.verdict.niveau, r.items[0].niveau];
  const one = [{ m: 0, late: true, read: 2 }, { m: 1 }], all = [{ m: 0, late: true, read: 2 }, { m: 1, late: true, read: 2 }];
  for (const parts of [one, all]) {
    assert.deepEqual(tones(top(2, parts, { level: { state: 'warn' } })), ['warn', 'warn']);
    assert.deepEqual(tones(top(2, parts, { level: { state: 'bad' } })), ['bad', 'bad']);
  }
});

test('uneven without lag: a fact, not a fault', () => {
  const r = top(2, [{ m: 0, produced: 90 }, ...Array.from({ length: 9 }, () => ({ m: 1, produced: 1 }))], { balance: 'unbalanced' });
  assert.deepEqual(said(r), ['note', 'app-0 lit 82 % de plus que sa part', 'personne n’est en retard']);
  assert.deepEqual(tiles(r)[0], ['hot', 'p0', 'chaude : 90 msg/s']);
});

test('shared again and again, and well shared', () => {
  const events = [0, 1].map((i) => ({ type: 'group_rebalanced', ts_hi: (AT - 7200 + i * 7200) * 1000, details: { left: ['m1'], counted: true } }));
  const r = top(2, [{ m: 0 }, { m: 1 }], { over: true, events });
  assert.deepEqual(said(r), ['warn', 'Repartagé 2 fois en 2 h', 'mais chacun près de la part égale']);
  assert.deepEqual(tiles(r)[0], ['restless', 'app-1', 'parti et revenu 2 fois']);
  assert.deepEqual(said(top(2, [{ m: 0 }, { m: 1 }])), ['ok', 'Travail bien partagé', 'chacun près de la part égale']);
});

test('a rate that is not measured is a dash with its reason, never 0', () => {
  const load = top(2, [{ m: 0 }, { m: 1, produced: null }]).items.find((i) => i.id === 'load')!;
  assert.deepEqual([load.valeur, load.indisponible, load.bulle], ['–', true, 'le débit n’est pas mesuré']);
});

test('a date long past: who was there is known, how they shared is not', () => {
  const r = top(4, [], { readings: [{ topic: 't', lag: 12 }] });
  assert.deepEqual(said(r), ['mute', 'Partage inconnu', 'détail par partition gardé 3 jours']);
  assert.deepEqual(tiles(r), [['members', '4 membres', 'présents, sur 4 machines']]);
});

test('both languages have the same words', () => {
  assert.deepEqual(Object.keys(en).sort(), Object.keys(fr).sort());
});

test('well shared, a member without a partition: the verdict says it', () => {
  const r = top(2, [{ m: 0 }]);
  assert.deepEqual(said(r), ['ok', 'Travail bien partagé', '1 membre sans partition']);
  assert.match(r.verdict.bulle!, /^1 membre sur 2 n’a aucune partition/);
});

test('a share not measured is grey, never « well shared »', () => {
  const r = top(2, [{ m: 0 }, { m: 1 }], { balance: 'unmeasured' });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['mute', 'Partage non mesuré']);
  assert.equal(top(2, [{ m: 0, late: true, read: 2 }, { m: 1 }], { balance: 'unmeasured' }).verdict.texte, 'partage non mesuré');
});

test('partitions without a reader are amber, before any green', () => {
  const r = top(2, [{ m: 0 }, { m: 1 }, {}, {}]);
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['warn', '2 partitions sans lecteur']);
  assert.equal(r.items[0].niveau, 'warn');
});

test('what the slow members read is said in bytes in its bubble, those members only', () => {
  const volume = (l: { of: { label: string }; read: number | null; produced: number | null }[]) => l.map((x) => `${x.of.label} ${x.read}/${x.produced}`).join(', ');
  const parts = [{ m: 0, late: true, read: 2 }, { m: 1, produced: 6 }, { m: 2 }];
  assert.equal(top(3, parts, { volume }).items[0].bulle, 'app-0 2/4');
  assert.equal(top(2, [{ m: 0, late: true, read: 2 }, { m: 1, late: true, read: 2 }], { volume }).items[0].bulle, 'app-0 2/4, app-1 2/4');
});
