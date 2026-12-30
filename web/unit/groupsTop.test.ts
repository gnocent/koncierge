// The verdict, the figures, the advice and the choice by default of the list of consumer groups: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { BoardRow, BoardSummary } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline, defaultChoice } = await import('../src/pages/groups/top.ts');
const { fr, en } = await import('../src/lib/i18n/groupsBoard.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const row = (name: string, more: Partial<BoardRow> = {}): BoardRow => ({ name, state: 'Stable', members: 2, topics: 1, coordinator: 1, ...more });
const late = (name: string, age: number, more: Partial<BoardRow> = {}) => row(name, { behind: { lo: age, age }, ...more });
const sum = (more: Partial<BoardSummary> = {}): BoardSummary => ({ total: 11, late: 0, retention: 0, no_member: { count: 0 }, restless: 0, trouble: 0, stopped: 0, undated: 0, ...more });
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const top = (summary: BoardSummary, rows: BoardRow[] = [], o: { at?: number; narrow?: boolean; volume?: string } = {}) => topline({ summary, rows, volume: o.volume, at: o.at, narrow: !!o.narrow, words });
const tiles = (r: ReturnType<typeof top>) => r.items.map((i) => [i.id, plain(i.valeur), plain(i.libelle), i.niveau]);

test('late groups: how many, what the retention reached, what waits and for whom', () => {
  const r = top(sum({ late: 4, retention: 2, level: 'bad', lag: 36_000_000, most: { name: 'billing', lag: 18_900_000_000 }, read: 49_000, produced: 50_000, no_member: { count: 1, name: 'legacy', waiting: true }, restless: 2 }));
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.verdict.texte], ['bad', '4 consumer groups sur 11 en retard', 'dont 2 menacés par la rétention']);
  assert.deepEqual(tiles(r), [
    ['lag', '36 M non lus', 'dont 18,9 Md pour billing', 'bad'],
    ['read', 'lit 98 %', '49 k msg/s sur 50 k', undefined],
    ['nomember', '1 sans membre', 'legacy', 'bad'],
    ['restless', '2 instables', 'à jour, mais agités', 'warn'],
  ]);
  assert.equal(r.items[0].testid, 'groups-top-lag');
  assert.equal(top(sum({ late: 1, level: 'warn' })).verdict.texte, 'aucun message effacé sans être lu');
  assert.equal(top(sum({ late: 1, level: 'warn' })).verdict.niveau, 'warn');
});

test('some groups not read: the total is a floor', () => {
  const r = topline({ summary: sum({ late: 2, level: 'warn' }), rows: [], at: undefined, narrow: false, partial: true, words });
  assert.equal(r.verdict.nom, '2 consumer groups sur au moins 11 en retard');
  assert.equal(topline({ summary: sum(), rows: [], at: undefined, narrow: false, partial: true, words }).verdict.texte, 'Au moins 11 consumer groups suivent');
  assert.equal(topline({ summary: sum({ total: 0 }), rows: [], at: undefined, narrow: false, partial: true, words }).verdict.nom, '?bdesc.detail.groupsUnread');
});

test('the oldest unread and those in trouble, active and stopped are said under the figures there are', () => {
  const r = top(sum({ late: 1, level: 'bad', lag: 5, most: { name: 'a', lag: 5 }, oldest: { name: 'a', age: 7_200_000, open: true }, trouble: 2, active: 8, stopped: 1 }));
  assert.equal(r.verdict.texte, 'aucun message effacé sans être lu · 2 en difficulté');
  assert.deepEqual([tiles(r)[0][2], tiles(r)[2][2]], ['dont 5 pour a · le plus ancien ≥ 2 h 00', 'tous ont un lecteur · 8 actifs · 1 arrêté']);
});

test('nothing late, nothing to say: ok, and the unknown is a dash, never 0', () => {
  const r = top(sum());
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.verdict.texte], ['ok', 'Aucun consumer group en retard', '11 consumer groups suivent']);
  assert.deepEqual(tiles(r), [
    ['lag', '–', 'non mesuré', undefined],
    ['read', '–', 'débit lu et produit', undefined],
    ['nomember', 'aucun sans membre', 'tous ont un lecteur', undefined],
    ['restless', 'aucun instable', 'aucun ne se repartage', undefined],
  ]);
  assert.ok(r.items[0].indisponible && r.items[1].indisponible);
  assert.equal(r.advice, 'Rien. Aucun consumer group ne demande d’action.');
  assert.equal(tiles(top(sum({ lag: 0 })))[0][2], 'aucun message en attente');
  assert.equal(plain(tiles(top(sum(), [], { narrow: true }))[3][2]), 'aucun ne se repartage');
});

test('the advice names the first to look at: the oldest late one that something can still be done for', () => {
  const rows = [
    late('lost', 9e6, { retention_left: { lost: true } }),
    late('empty', 8e6, { members: 0, lag: 10 }),
    late('billing', 7e6, { late_hosts: [{ host: '10.0.0.7', read: 40, produced: 100 }] }),
  ];
  const s = sum({ late: 3, level: 'bad' });
  assert.equal(plain(top(s, rows).advice), 'Commencer par billing : la machine 10.0.0.7 lit 40 % de ce qui lui arrive.');
  assert.equal(defaultChoice('group', rows), 'group:billing');
  assert.equal(plain(top(s, [late('a', 7_200_000)]).advice), 'Commencer par a : son plus vieux message non lu attend depuis 2 h 00.');
  // Nothing left to do for any of those with a reader: the oldest of the late.
  assert.match(top(s, rows.slice(0, 2)).advice!, /^Commencer par lost /);
  assert.equal(top(s, [late('empty', 8e6, { members: 0 })]).advice, 'Commencer par empty : personne ne le lit.');
  assert.equal(top(s, [late('gone', 8e6, { members: 0, lost: 5 })]).advice, 'Commencer par gone : personne ne le lit, et la rétention efface ses messages.');
  // Assigning its partitions itself, it has no member and reads.
  assert.match(plain(top(s, [late('m', 7_200_000, { members: 0, coordination: 'manual' })]).advice), /attend depuis/);
});

test('no advice at a past date, nor when the filters hide the late ones', () => {
  assert.equal(top(sum({ late: 1 }), [late('a', 9e6)], { at: 1 }).advice, null);
  assert.equal(top(sum({ late: 1 }), [row('calm')]).advice, null);
});

test('the choice by default: a group, nothing on the axes of the addresses or with no row', () => {
  const rows = [row('a'), row('b')];
  assert.equal(defaultChoice('group', rows), 'group:a');
  assert.equal(defaultChoice('topic', rows), 'group:a');
  assert.equal(defaultChoice('host', rows), null);
  assert.equal(defaultChoice('subnet', rows), null);
  assert.equal(defaultChoice('group', []), null);
});

test('both catalogues hold the same keys', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('at a past date no loss counted is not no loss', () => {
  assert.equal(top(sum({ late: 1 }), [late('a', 9e6)], { at: 1 }).verdict.texte, 'pertes inconnues à une date');
});

test('where the line has no room, what is said beside the figures goes to their bubbles', () => {
  const s = sum({ late: 1, level: 'bad', lag: 5, most: { name: 'a', lag: 5 }, oldest: { name: 'a', age: 7_200_000 }, trouble: 2, active: 8 });
  const r = topline({ summary: s, rows: [], at: undefined, narrow: true, bare: true, words });
  assert.equal(r.verdict.texte, 'aucun message effacé sans être lu');
  assert.equal(r.verdict.bulle, '2 en difficulté');
  assert.deepEqual([tiles(r)[0][2], tiles(r)[2][2]], ['dont 5 pour a', 'tous ont un lecteur']);
  assert.deepEqual([plain(r.items[0].bulle), r.items[2].bulle], ['le plus ancien 2 h 00', '8 actifs']);
});

test('a cluster without any group is not all right: there is nothing to judge', () => {
  const r = top(sum({ total: 0 }));
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['mute', 'Aucun consumer group sur ce cluster']);
});

test('at a past date the bubbles of the lag and read figures say the date of the reading', () => {
  const s = sum({ late: 1, lag: 10, read: 5, produced: 10, level: 'warn' });
  const stamped = topline({ summary: s, rows: [], at: 1_700_000_000_000, readAt: 1_700_000_300_000, narrow: false, words });
  const bubble = (id: string) => stamped.items.find((i) => i.id === id)?.bulle;
  assert.match(String(bubble('lag')), /^Relevé de \d\d:\d\d\.$/);
  assert.match(String(bubble('read')), /^Relevé de \d\d:\d\d\.$/);
  assert.equal(bubble('nomember'), undefined);
  assert.equal(top(s).items.find((i) => i.id === 'lag')?.bulle, undefined);
});

test('what is read of what is produced is said in bytes in the bubble of the figure', () => {
  const s = sum({ read: 49, produced: 50 });
  assert.equal(top(s, [], { volume: '≈ 1 Mio/s lus sur ≈ 2 Mio/s produits' }).items[1].bulle, '≈ 1 Mio/s lus sur ≈ 2 Mio/s produits');
  assert.equal(top(s).items[1].bulle, undefined);
});
